package productivity

import (
	"context"
	"encoding/json"
	"net/http"
	"net/url"
	"strconv"
	"strings"

	"app/services/contract"
	"app/services/providers"
)

const koboToolboxDefaultBaseURL = "https://kf.kobotoolbox.org"

type koboToolboxCredential struct {
	APIKey   string         `json:"apiKey"`
	BaseURL  string         `json:"baseUrl"`
	Values   map[string]any `json:"values"`
	Metadata map[string]any `json:"metadata"`
}

// koboToolboxExecutor implements the KoboToolbox v2 asset, submission and export actions.
type koboToolboxExecutor struct {
	client  *http.Client
	baseURL string
}

func NewKoboToolboxExecutor() *koboToolboxExecutor {
	return &koboToolboxExecutor{client: http.DefaultClient}
}

func (e *koboToolboxExecutor) Execute(ctx context.Context, req contract.ExecuteRequest) (any, error) {
	credential, err := koboToolboxParseCredential(req.Credentials, e.baseURL == "")
	if err != nil {
		return nil, err
	}
	baseURL := e.baseURL
	if baseURL == "" {
		baseURL = credential.BaseURL
	}
	baseURL = strings.TrimRight(baseURL, "/")

	var method, path string
	query := url.Values{}
	var body any
	switch req.ActionID {
	case "kobotoolbox.list_assets":
		method, path = http.MethodGet, "/api/v2/assets/"
		if q := providers.ProviderOptionalString(req.Input, "query"); q != "" {
			query.Set("q", q)
		}
		if ordering := providers.ProviderOptionalString(req.Input, "ordering"); ordering != "" {
			query.Set("ordering", ordering)
		}
		if err := koboToolboxLimitStart(req.Input, query); err != nil {
			return nil, err
		}
	case "kobotoolbox.get_asset":
		uid, err := providers.ProviderInputString(req.Input, "assetUid")
		if err != nil {
			return nil, err
		}
		method, path = http.MethodGet, "/api/v2/assets/"+providers.JSEncode(uid)+"/"
	case "kobotoolbox.create_project":
		name, err := providers.ProviderInputString(req.Input, "name")
		if err != nil {
			return nil, err
		}
		method, path = http.MethodPost, "/api/v2/assets/"
		settings := map[string]any{}
		for inputKey, outputKey := range map[string]string{
			"description": "description", "sector": "sector", "country": "country",
		} {
			if text := providers.ProviderOptionalString(req.Input, inputKey); text != "" {
				settings[outputKey] = text
			}
		}
		if share, ok, err := koboToolboxOptionalBool(req.Input, "shareMetadata"); err != nil {
			return nil, err
		} else if ok {
			settings["share-metadata"] = share
		}
		payload := map[string]any{"name": name, "asset_type": "survey"}
		if len(settings) > 0 {
			payload["settings"] = settings
		}
		body = payload
	case "kobotoolbox.clone_project":
		source, err := providers.ProviderInputString(req.Input, "sourceAssetUid")
		if err != nil {
			return nil, err
		}
		name, err := providers.ProviderInputString(req.Input, "name")
		if err != nil {
			return nil, err
		}
		method, path = http.MethodPost, "/api/v2/assets/"
		body = map[string]any{"name": name, "clone_from": source, "asset_type": "survey"}
	case "kobotoolbox.deploy_project":
		uid, err := providers.ProviderInputString(req.Input, "assetUid")
		if err != nil {
			return nil, err
		}
		method, path = http.MethodPost, "/api/v2/assets/"+providers.JSEncode(uid)+"/deployment/"
		body = map[string]any{"active": true}
	case "kobotoolbox.list_submissions":
		uid, err := providers.ProviderInputString(req.Input, "assetUid")
		if err != nil {
			return nil, err
		}
		method, path = http.MethodGet, "/api/v2/assets/"+providers.JSEncode(uid)+"/data/"
		if value, ok := req.Input["query"]; ok {
			query.Set("query", koboToolboxJSONString(value))
		}
		if value, ok := req.Input["sort"]; ok {
			query.Set("sort", koboToolboxJSONString(value))
		}
		if fields, ok := req.Input["fields"].([]any); ok {
			query.Set("fields", koboToolboxJSONString(fields))
		}
		if err := koboToolboxLimitStart(req.Input, query); err != nil {
			return nil, err
		}
	case "kobotoolbox.get_submission", "kobotoolbox.delete_submission", "kobotoolbox.set_submission_validation":
		uid, err := providers.ProviderInputString(req.Input, "assetUid")
		if err != nil {
			return nil, err
		}
		id, err := providers.ProviderInputString(req.Input, "submissionId")
		if err != nil {
			return nil, err
		}
		path = "/api/v2/assets/" + providers.JSEncode(uid) + "/data/" + providers.JSEncode(id) + "/"
		switch req.ActionID {
		case "kobotoolbox.get_submission":
			method = http.MethodGet
		case "kobotoolbox.delete_submission":
			method = http.MethodDelete
		default:
			method = http.MethodPatch
			path += "validation_status/"
			status, err := providers.ProviderInputString(req.Input, "status")
			if err != nil {
				return nil, err
			}
			switch status {
			case "validation_status_approved", "validation_status_not_approved", "validation_status_on_hold":
			default:
				return nil, contract.Errorf(contract.ErrInvalidInput, "status is invalid.")
			}
			body = map[string]any{"validation_status.uid": status}
		}
	case "kobotoolbox.start_export":
		uid, err := providers.ProviderInputString(req.Input, "assetUid")
		if err != nil {
			return nil, err
		}
		format, err := providers.ProviderInputString(req.Input, "format")
		if err != nil {
			return nil, err
		}
		switch format {
		case "csv", "geojson", "spss_labels", "xls":
		default:
			return nil, contract.Errorf(contract.ErrInvalidInput, "format is invalid.")
		}
		method, path = http.MethodPost, "/api/v2/assets/"+providers.JSEncode(uid)+"/exports/"
		fields := []any{}
		if items, ok := req.Input["fields"].([]any); ok {
			fields = items
		}
		submissionIDs := []any{}
		if items, ok := req.Input["submissionIds"].([]any); ok {
			submissionIDs = items
		}
		payload := map[string]any{
			"fields":                   fields,
			"fields_from_all_versions": false,
			"group_sep":                "/",
			"hierarchy_in_labels":      false,
			"include_media_url":        false,
			"lang":                     "_xml",
			"multiple_select":          "both",
			"submissions_id":           submissionIDs,
			"query":                    map[string]any{},
			"type":                     format,
			"flatten":                  false,
			"xls_types_as_text":        false,
		}
		for inputKey, outputKey := range map[string]string{
			"groupSeparator": "group_sep", "language": "lang", "multipleSelect": "multiple_select",
		} {
			if text := providers.ProviderOptionalString(req.Input, inputKey); text != "" {
				payload[outputKey] = text
			}
		}
		for inputKey, outputKey := range map[string]string{
			"fieldsFromAllVersions": "fields_from_all_versions",
			"hierarchyInLabels":     "hierarchy_in_labels",
			"includeMediaUrls":      "include_media_url",
			"flatten":               "flatten",
			"xlsTypesAsText":        "xls_types_as_text",
		} {
			if value, ok, err := koboToolboxOptionalBool(req.Input, inputKey); err != nil {
				return nil, err
			} else if ok {
				payload[outputKey] = value
			}
		}
		if q, ok := req.Input["query"].(map[string]any); ok {
			payload["query"] = q
		}
		body = payload
	case "kobotoolbox.get_export":
		handle, err := providers.ProviderInputString(req.Input, "exportHandle")
		if err != nil {
			return nil, err
		}
		assetUID, exportID, err := koboToolboxParseHandle(handle)
		if err != nil {
			return nil, err
		}
		method, path = http.MethodGet, "/api/v2/assets/"+providers.JSEncode(assetUID)+"/exports/"+providers.JSEncode(exportID)+"/"
	default:
		return nil, contract.Errorf(contract.ErrActionNotFound, "Action %s is not supported.", req.ActionID)
	}

	target := baseURL + path
	if encoded := query.Encode(); encoded != "" {
		target += "?" + encoded
	}
	headers := map[string]string{"Authorization": "Token " + credential.APIKey, "Accept": "application/json"}
	if body != nil {
		headers["Content-Type"] = "application/json"
	}
	raw, status, err := providers.DoProviderCall(ctx, e.client, providers.ProviderCall{
		Method: method, URL: target, Body: body, Headers: headers,
	})
	if err != nil {
		return nil, providers.ProviderRedactError(err, credential.APIKey)
	}
	payload, err := providers.ProviderJSONValue(raw)
	if err != nil {
		return nil, koboToolboxStatusError(raw, status, credential.APIKey)
	}
	if status < 200 || status >= 300 {
		return nil, koboToolboxStatusError(raw, status, credential.APIKey)
	}

	switch req.ActionID {
	case "kobotoolbox.list_assets", "kobotoolbox.list_submissions":
		key := "submissions"
		if req.ActionID == "kobotoolbox.list_assets" {
			key = "assets"
		}
		object, ok := payload.(map[string]any)
		if !ok {
			return nil, providers.ProviderStatusError(http.StatusBadGateway, "KoboToolbox response is missing "+key+".")
		}
		results, ok := object["results"].([]any)
		if !ok {
			return nil, providers.ProviderStatusError(http.StatusBadGateway, "KoboToolbox response is missing "+key+".")
		}
		for _, item := range results {
			if _, ok := item.(map[string]any); !ok {
				return nil, providers.ProviderStatusError(http.StatusBadGateway, "KoboToolbox "+key+" item is invalid.")
			}
		}
		count := float64(len(results))
		if value, ok := object["count"].(float64); ok {
			count = value
		}
		return map[string]any{
			key:           results,
			"count":       count,
			"nextUrl":     providers.ProviderNullableString(object["next"]),
			"previousUrl": providers.ProviderNullableString(object["previous"]),
		}, nil
	case "kobotoolbox.delete_submission":
		return map[string]any{"deleted": true}, nil
	case "kobotoolbox.start_export":
		object, ok := payload.(map[string]any)
		if !ok {
			return nil, providers.ProviderStatusError(http.StatusBadGateway, "KoboToolbox export response must be an object.")
		}
		uid, _ := object["uid"].(string)
		if uid == "" {
			return nil, providers.ProviderStatusError(http.StatusBadGateway, "KoboToolbox export response is missing uid.")
		}
		handle, err := json.Marshal(map[string]string{"assetUid": req.Input["assetUid"].(string), "exportId": uid})
		if err != nil {
			return nil, err
		}
		return map[string]any{"export": object, "exportHandle": string(handle)}, nil
	default:
		if _, ok := payload.(map[string]any); !ok {
			return nil, providers.ProviderStatusError(http.StatusBadGateway, "KoboToolbox response must be an object.")
		}
		key := "asset"
		switch req.ActionID {
		case "kobotoolbox.deploy_project":
			key = "deployment"
		case "kobotoolbox.get_submission":
			key = "submission"
		case "kobotoolbox.set_submission_validation":
			key = "validation"
		case "kobotoolbox.get_export":
			key = "export"
		}
		return map[string]any{key: payload}, nil
	}
}

func koboToolboxParseCredential(credentials string, requireHTTPS bool) (koboToolboxCredential, error) {
	var credential koboToolboxCredential
	if err := json.Unmarshal([]byte(credentials), &credential); err != nil {
		return credential, contract.Errorf(contract.ErrCredentialInvalid, "The KoboToolbox Connection credential must be JSON with an apiKey.")
	}
	if strings.TrimSpace(credential.APIKey) == "" {
		return credential, contract.Errorf(contract.ErrCredentialInvalid, "The KoboToolbox Connection credential needs an apiKey.")
	}
	if credential.BaseURL == "" {
		credential.BaseURL, _ = credential.Values["baseUrl"].(string)
	}
	if credential.BaseURL == "" {
		credential.BaseURL, _ = credential.Metadata["baseUrl"].(string)
	}
	if credential.BaseURL == "" {
		credential.BaseURL, _ = credential.Metadata["apiBaseUrl"].(string)
	}
	if strings.TrimSpace(credential.BaseURL) == "" {
		return credential, contract.Errorf(contract.ErrCredentialInvalid, "The KoboToolbox Connection needs a baseUrl.")
	}
	parsed, err := url.Parse(strings.TrimSpace(credential.BaseURL))
	validScheme := parsed != nil && (parsed.Scheme == "https" || (!requireHTTPS && parsed.Scheme == "http"))
	if err != nil || !validScheme || parsed.Host == "" || (parsed.Path != "" && parsed.Path != "/") {
		return credential, contract.Errorf(contract.ErrCredentialInvalid, "baseUrl must be an https KoboToolbox server root URL without a path.")
	}
	credential.BaseURL = strings.TrimRight(parsed.String(), "/")

	return credential, nil
}

func koboToolboxOptionalBool(input map[string]any, name string) (bool, bool, error) {
	switch typed := input[name].(type) {
	case nil:
		return false, false, nil
	case bool:
		return typed, true, nil
	default:
		return false, false, contract.Errorf(contract.ErrInvalidInput, "%s must be a boolean.", name)
	}
}

func koboToolboxLimitStart(input map[string]any, query url.Values) error {
	if limit, ok, err := providers.ProviderOptionalInt(input, "limit"); err != nil {
		return err
	} else if ok {
		if limit < 1 || limit > 1000 {
			return contract.Errorf(contract.ErrInvalidInput, "limit must be between 1 and 1000.")
		}
		query.Set("limit", strconv.Itoa(limit))
	}
	if start, ok, err := providers.ProviderOptionalInt(input, "start"); err != nil {
		return err
	} else if ok {
		if start < 0 {
			return contract.Errorf(contract.ErrInvalidInput, "start must be non-negative.")
		}
		query.Set("start", strconv.Itoa(start))
	}

	return nil
}

func koboToolboxJSONString(value any) string {
	raw, err := json.Marshal(value)
	if err != nil {
		return ""
	}

	return string(raw)
}

func koboToolboxParseHandle(handle string) (string, string, error) {
	var parsed struct {
		AssetUID string `json:"assetUid"`
		ExportID string `json:"exportId"`
	}
	if err := json.Unmarshal([]byte(handle), &parsed); err != nil || parsed.AssetUID == "" || parsed.ExportID == "" {
		return "", "", contract.Errorf(contract.ErrInvalidInput, "exportHandle must be returned by start_export.")
	}

	return parsed.AssetUID, parsed.ExportID, nil
}

func koboToolboxStatusError(raw []byte, status int, secret string) error {
	message := ""
	if value, err := providers.ProviderJSONValue(raw); err == nil {
		if object, ok := value.(map[string]any); ok {
			if detail := object["detail"]; detail != nil {
				message = koboToolboxErrorText(detail)
			} else if errText, ok := object["error"].(string); ok {
				message = errText
			}
		} else {
			message = koboToolboxErrorText(value)
		}
	}
	if message == "" {
		message = "KoboToolbox request failed with HTTP " + strconv.Itoa(status)
	}

	return providers.ProviderStatusError(status, providers.ProviderRedactKey(message, secret))
}

func koboToolboxErrorText(value any) string {
	switch typed := value.(type) {
	case string:
		return strings.TrimSpace(typed)
	case []any:
		parts := make([]string, 0, len(typed))
		for _, item := range typed {
			if text := koboToolboxErrorText(item); text != "" {
				parts = append(parts, text)
			}
		}
		return strings.Join(parts, ", ")
	case map[string]any:
		parts := make([]string, 0, len(typed))
		for key, item := range typed {
			if text := koboToolboxErrorText(item); text != "" {
				parts = append(parts, key+": "+text)
			}
		}
		return strings.Join(parts, "; ")
	}

	return ""
}
