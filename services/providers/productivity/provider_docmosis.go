package productivity

import (
	"context"
	"encoding/json"
	"net/http"
	"net/url"
	"strings"

	"app/services/contract"
	"app/services/providers"
)

const docmosisDefaultBaseURL = "https://eu.dws4.docmosis.com/api"

type docmosisExecutor struct {
	client             *http.Client
	baseURL            string
	allowCustomBaseURL bool
}

func NewDocmosisExecutor() *docmosisExecutor {
	return &docmosisExecutor{}
}

type docmosisCredential struct {
	APIKey     string `json:"apiKey"`
	APIBaseURL string `json:"apiBaseUrl"`
}

func (e *docmosisExecutor) Execute(ctx context.Context, req contract.ExecuteRequest) (any, error) {
	var credential docmosisCredential
	if err := json.Unmarshal([]byte(req.Credentials), &credential); err != nil {
		return nil, contract.Errorf(contract.ErrCredentialInvalid, "The Docmosis Connection credential must be JSON with apiKey and apiBaseUrl.")
	}
	credential.APIKey = strings.TrimSpace(credential.APIKey)
	if credential.APIKey == "" {
		return nil, contract.Errorf(contract.ErrCredentialInvalid, "The Docmosis Connection credential needs an apiKey.")
	}
	base, err := e.resolveBaseURL(credential.APIBaseURL)
	if err != nil {
		return nil, err
	}
	client := e.client
	if client == nil {
		client = http.DefaultClient
	}
	input := req.Input

	post := func(path string, body map[string]any) (any, error) {
		payload, err := providers.ProviderCallJSON(ctx, client, providers.ProviderCall{
			Method:  http.MethodPost,
			URL:     base + path,
			Body:    body,
			Headers: map[string]string{"content-type": "application/json"},
		}, "Docmosis", credential.APIKey)
		if err != nil {
			return nil, providers.ProviderRedactError(err, credential.APIKey)
		}
		return payload, nil
	}

	switch req.ActionID {
	case "docmosis.get_environment_summary":
		payload, err := post("/environment/summary", map[string]any{"accessKey": credential.APIKey})
		if err != nil {
			return nil, err
		}
		record, _ := payload.(map[string]any)
		return map[string]any{
			"succeeded": docmosisSucceeded(record),
			"shortMsg":  providers.ProviderNullableString(record["shortMsg"]),
			"longMsg":   providers.ProviderNullableString(record["longMsg"]),
			"summary":   docmosisSummary(record),
		}, nil
	case "docmosis.check_environment_ready":
		raw, status, err := providers.DoProviderCall(ctx, client, providers.ProviderCall{
			Method:  http.MethodPost,
			URL:     base + "/environment/ready",
			Body:    map[string]any{"accessKey": credential.APIKey},
			Headers: map[string]string{"content-type": "application/json"},
		})
		if err != nil {
			return nil, providers.ProviderRedactError(err, credential.APIKey)
		}
		payload, _ := providers.ProviderJSONObject(raw, "Docmosis")
		if status >= 400 && (status != 400 || docmosisAuthError(payload)) {
			return nil, providers.ProviderRedactError(providers.ProviderError("Docmosis", "", status, payload), credential.APIKey)
		}
		return map[string]any{
			"ready":     status == 200,
			"succeeded": status == 200 && docmosisSucceeded(payload) != false,
			"shortMsg":  providers.ProviderNullableString(payload["shortMsg"]),
			"longMsg":   providers.ProviderNullableString(payload["longMsg"]),
		}, nil
	case "docmosis.list_templates":
		body := map[string]any{"accessKey": credential.APIKey}
		if value, ok, err := providers.ProviderOptionalBool(input, "includeDetail"); err != nil {
			return nil, err
		} else if ok {
			body["includeDetail"] = value
		}
		for from, to := range map[string]string{"folder": "folder", "pageToken": "pageToken"} {
			if value := providers.ProviderOptionalString(input, from); value != "" {
				body[to] = value
			}
		}
		if value, ok, err := providers.ProviderOptionalBool(input, "includeSubFolders"); err != nil {
			return nil, err
		} else if ok {
			body["includeSubFolders"] = value
		}
		if value, ok, err := providers.ProviderOptionalBool(input, "paging"); err != nil {
			return nil, err
		} else if ok {
			body["paging"] = value
		}
		if value, ok, err := providers.ProviderOptionalInt(input, "pageSize"); err != nil {
			return nil, err
		} else if ok {
			body["pageSize"] = value
		}
		payload, err := post("/listTemplates", body)
		if err != nil {
			return nil, err
		}
		record, _ := payload.(map[string]any)
		items, _ := record["templateList"].([]any)
		return map[string]any{
			"templateListStale": providers.ProviderNullableBool(record["templateListStale"]),
			"nextPageToken":     providers.ProviderNullableString(record["nextPageToken"]),
			"pageSize":          providers.ProviderNullableNumber(record["pageSize"]),
			"templates":         items,
		}, nil
	case "docmosis.get_template_details":
		name, err := providers.ProviderInputString(input, "templateName")
		if err != nil {
			return nil, err
		}
		payload, err := post("/getTemplateDetails", map[string]any{"accessKey": credential.APIKey, "templateName": name})
		if err != nil {
			return nil, err
		}
		record, _ := payload.(map[string]any)
		return map[string]any{
			"succeeded": docmosisSucceeded(record),
			"shortMsg":  providers.ProviderNullableString(record["shortMsg"]),
			"longMsg":   providers.ProviderNullableString(record["longMsg"]),
			"template":  record["templateDetails"],
		}, nil
	case "docmosis.get_template_structure":
		name, err := providers.ProviderInputString(input, "templateName")
		if err != nil {
			return nil, err
		}
		payload, err := post("/getTemplateStructure", map[string]any{"accessKey": credential.APIKey, "templateName": name})
		if err != nil {
			return nil, err
		}
		record, _ := payload.(map[string]any)
		items, _ := record["templateStructure"].([]any)
		return map[string]any{
			"templateHasErrors":    providers.ProviderNullableBool(record["templateHasErrors"]),
			"templateErrorMessage": providers.ProviderNullableString(record["templateErrorMessage"]),
			"templateStructure":    items,
		}, nil
	case "docmosis.render_document":
		body, err := docmosisRenderBody(input, credential.APIKey)
		if err != nil {
			return nil, err
		}
		var header http.Header
		raw, status, err := providers.DoProviderCall(ctx, client, providers.ProviderCall{
			Method:         http.MethodPost,
			URL:            base + "/render",
			Body:           body,
			Headers:        map[string]string{"content-type": "application/json", "accept": "application/json"},
			ResponseHeader: &header,
		})
		if err != nil {
			return nil, providers.ProviderRedactError(err, credential.APIKey)
		}
		contentType := header.Get("content-type")
		if !strings.Contains(contentType, "application/json") {
			if status >= 400 {
				return nil, providers.ProviderError("Docmosis", credential.APIKey, status, string(raw))
			}
			return map[string]any{"succeeded": true, "resultFileBase64": "", "headers": map[string]any{}}, nil
		}
		payload, _ := providers.ProviderJSONObject(raw, "Docmosis")
		if status >= 400 || docmosisSucceeded(payload) == false {
			return nil, providers.ProviderRedactError(providers.ProviderError("Docmosis", "", status, payload), credential.APIKey)
		}
		queue, _ := payload["queue"].(map[string]any)
		return map[string]any{
			"succeeded":        docmosisSucceeded(payload),
			"shortMsg":         providers.ProviderNullableString(payload["shortMsg"]),
			"longMsg":          providers.ProviderNullableString(payload["longMsg"]),
			"requestId":        providers.ProviderNullableString(payload["requestId"]),
			"resultFileBase64": providers.ProviderNullableString(payload["resultFile"]),
			"queue":            docmosisQueue(queue),
			"headers":          map[string]any{"requestId": header.Get("x-docmosis-requestid")},
			"webHookResults":   docmosisWebHooks(payload),
		}, nil
	default:
		return nil, contract.Errorf(contract.ErrActionNotFound, "Action %s is not supported.", req.ActionID)
	}
}

func (e *docmosisExecutor) resolveBaseURL(value string) (string, error) {
	if strings.TrimSpace(value) == "" {
		if e.allowCustomBaseURL {
			if e.baseURL != "" {
				return strings.TrimRight(e.baseURL, "/"), nil
			}
			return docmosisDefaultBaseURL, nil
		}
		return "", contract.Errorf(contract.ErrCredentialInvalid, "The Docmosis Connection credential needs apiBaseUrl.")
	}
	parsed, err := url.Parse(strings.TrimSpace(value))
	if err != nil || parsed.Scheme != "https" || parsed.User != nil ||
		!strings.HasSuffix(strings.ToLower(parsed.Hostname()), ".dws4.docmosis.com") {
		return "", contract.Errorf(contract.ErrCredentialInvalid, "The Docmosis Connection apiBaseUrl must be a *.dws4.docmosis.com HTTPS URL.")
	}
	path := strings.TrimRight(parsed.Path, "/")
	if path != "" && path != "/api" {
		return "", contract.Errorf(contract.ErrCredentialInvalid, "The Docmosis Connection apiBaseUrl must end at /api.")
	}

	return parsed.Scheme + "://" + parsed.Host + "/api", nil
}

func docmosisRenderBody(input map[string]any, apiKey string) (map[string]any, error) {
	templateName, err := providers.ProviderInputString(input, "templateName")
	if err != nil {
		return nil, err
	}
	outputName, err := providers.ProviderInputString(input, "outputName")
	if err != nil {
		return nil, err
	}
	storeTo := providers.ProviderOptionalString(input, "storeTo")
	returnBase64, ok, err := providers.ProviderOptionalBool(input, "returnResultFileBase64")
	if err != nil {
		return nil, err
	}
	if !ok {
		returnBase64 = false
	}
	if !returnBase64 && (storeTo == "" || docmosisHasStream(storeTo)) {
		return nil, contract.Errorf(contract.ErrInvalidInput, "render_document requires storeTo without stream or returnResultFileBase64=true.")
	}
	if returnBase64 && storeTo != "" && !docmosisHasStream(storeTo) {
		storeTo += ";stream"
	}
	body := map[string]any{
		"accessKey": apiKey, "templateName": templateName, "outputName": outputName,
	}
	for from, to := range map[string]string{
		"outputFormat": "outputFormat", "storeTo": "storeTo", "tags": "tags",
		"requestId": "requestId", "sourceId": "sourceId",
		"mailSubject": "mailSubject", "mailBodyHtml": "mailBodyHtml", "mailBodyText": "mailBodyText",
	} {
		if value := providers.ProviderOptionalString(input, from); value != "" {
			body[to] = value
		}
	}
	if storeTo != "" {
		body["storeTo"] = storeTo
	}
	if input["data"] != nil {
		body["data"] = input["data"]
	}
	if devMode, ok, err := providers.ProviderOptionalBool(input, "devMode"); err != nil {
		return nil, err
	} else if ok {
		body["devMode"] = devMode
	}
	if returnBase64 {
		body["streamResultInResponse"] = true
	}

	return body, nil
}

func docmosisHasStream(storeTo string) bool {
	for _, part := range strings.Split(storeTo, ";") {
		if strings.EqualFold(strings.TrimSpace(part), "stream") {
			return true
		}
	}

	return false
}

func docmosisSucceeded(payload map[string]any) any {
	if value, ok := payload["succeeded"].(bool); ok {
		return value
	}

	return nil
}

func docmosisAuthError(payload map[string]any) bool {
	text := strings.ToLower(providers.ProviderOptionalString(payload, "shortMsg") + " " + providers.ProviderOptionalString(payload, "longMsg"))
	for _, needle := range []string{"access key", "apikey", "api key", "authoriz", "authentic"} {
		if strings.Contains(text, needle) {
			return true
		}
	}

	return false
}

func docmosisSummary(payload map[string]any) map[string]any {
	root, _ := payload["accountEnvironmentSummary"].(map[string]any)
	details, _ := root["accountEnvDetails"].(map[string]any)
	quota, _ := root["pageQuota"].(map[string]any)
	plan, _ := root["plan"].(map[string]any)
	audit, _ := details["auditInfo"].(map[string]any)
	return map[string]any{
		"environmentName":   providers.ProviderNullableString(details["name"]),
		"ready":             providers.ProviderNullableBool(root["ready"]),
		"planName":          providers.ProviderNullableString(plan["name"]),
		"isActivated":       providers.ProviderNullableBool(details["isActivated"]),
		"isDeleted":         providers.ProviderNullableBool(details["isDeleted"]),
		"isDisabled":        providers.ProviderNullableBool(details["isDisabled"]),
		"lastUpdatedByUser": providers.ProviderNullableString(audit["lastUpdatedByUser"]),
		"lastUpdatedTime":   providers.ProviderNullableNumber(audit["lastUpdatedTime"]),
		"pageQuota":         docmosisQuota(quota),
		"raw":               root,
	}
}

func docmosisQuota(quota map[string]any) map[string]any {
	if quota == nil {
		quota = map[string]any{}
	}
	return map[string]any{
		"quota":         providers.ProviderNullableNumber(quota["quota"]),
		"used":          providers.ProviderNullableNumber(quota["used"]),
		"pctUsed":       providers.ProviderNullableNumber(quota["pctUsed"]),
		"pctUsedStr":    providers.ProviderNullableString(quota["pctUsedStr"]),
		"isHardLimited": providers.ProviderNullableBool(quota["isHardLimited"]),
	}
}

func docmosisQueue(queue map[string]any) map[string]any {
	if queue == nil {
		queue = map[string]any{}
	}
	return map[string]any{
		"rejected":     providers.ProviderNullableBool(queue["rejected"]),
		"availablePct": providers.ProviderNullableNumber(queue["availablePct"]),
		"delaySeconds": providers.ProviderNullableNumber(queue["delaySeconds"]),
	}
}

func docmosisWebHooks(payload map[string]any) []any {
	hooks, _ := payload["webHooks"].(map[string]any)
	results, _ := hooks["webHookResults"].([]any)
	if results == nil {
		return []any{}
	}

	return results
}
