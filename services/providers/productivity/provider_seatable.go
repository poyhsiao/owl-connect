package productivity

import (
	"context"
	"encoding/json"
	"net"
	"net/http"
	"net/url"
	"strconv"
	"strings"

	"app/services/contract"
	"app/services/providers"
)

type seatableCredential struct {
	APIKey string         `json:"apiKey"`
	Values map[string]any `json:"values"`
}

type seatableExecutor struct {
	client *http.Client
}

type seatableAccess struct {
	AccessToken string
	BaseUUID    string
	BaseAPIURL  string
}

func NewSeaTableExecutor() *seatableExecutor {
	return &seatableExecutor{client: http.DefaultClient}
}

func (e *seatableExecutor) Execute(ctx context.Context, req contract.ExecuteRequest) (any, error) {
	switch req.ActionID {
	case "seatable.get_metadata", "seatable.list_rows", "seatable.get_row", "seatable.append_rows", "seatable.update_rows", "seatable.delete_rows":
	default:
		return nil, contract.Errorf(contract.ErrActionNotFound, "Action %s is not supported.", req.ActionID)
	}
	apiKey, err := providers.ParseAPIKeyCredential(req.Credentials, "SeaTable")
	if err != nil {
		return nil, err
	}
	var credential seatableCredential
	if err := json.Unmarshal([]byte(req.Credentials), &credential); err != nil {
		return nil, contract.Errorf(contract.ErrCredentialInvalid, "The SeaTable Connection credential must be JSON with an apiKey.")
	}
	serverURL, err := seatableValidateServerURL(providers.ProviderStringOrEmpty(credential.Values["serverUrl"]))
	if err != nil {
		return nil, err
	}
	access, err := e.baseAccess(ctx, serverURL, apiKey)
	if err != nil {
		return nil, providers.ProviderRedactError(err, apiKey)
	}
	redact := func(err error) error {
		return providers.ProviderRedactAll(err, apiKey, access.AccessToken)
	}
	input := req.Input
	if input == nil {
		input = map[string]any{}
	}
	var path, method string
	query := url.Values{}
	var body map[string]any
	switch req.ActionID {
	case "seatable.get_metadata":
		path = "metadata/"
	case "seatable.list_rows":
		path = "rows/"
		tableName, err := providers.ProviderInputString(input, "tableName")
		if err != nil {
			return nil, err
		}
		query.Set("table_name", tableName)
		if value := providers.ProviderOptionalString(input, "viewName"); value != "" {
			query.Set("view_name", value)
		}
		for _, key := range []string{"start", "limit"} {
			if value, ok, err := providers.ProviderOptionalInt(input, key); err != nil {
				return nil, err
			} else if ok {
				query.Set(key, strconv.Itoa(value))
			}
		}
		if value, ok, err := providers.OptionalBool(input, "convertKeys"); err != nil {
			return nil, err
		} else if ok {
			query.Set("convert_keys", seatableBoolString(value))
		}
	case "seatable.get_row":
		tableName, err := providers.ProviderInputString(input, "tableName")
		if err != nil {
			return nil, err
		}
		rowID, err := providers.ProviderInputString(input, "rowId")
		if err != nil {
			return nil, err
		}
		path = "rows/" + providers.JSEncode(rowID) + "/"
		query.Set("table_name", tableName)
		if value, ok, err := providers.OptionalBool(input, "convertKeys"); err != nil {
			return nil, err
		} else if ok {
			query.Set("convert_keys", seatableBoolString(value))
		}
	case "seatable.append_rows":
		method = http.MethodPost
		path = "rows/"
		tableName, err := providers.ProviderInputString(input, "tableName")
		if err != nil {
			return nil, err
		}
		rows, ok := input["rows"].([]any)
		if !ok {
			return nil, contract.Errorf(contract.ErrInvalidInput, "rows must be an array of objects.")
		}
		for _, item := range rows {
			if _, ok := item.(map[string]any); !ok {
				return nil, contract.Errorf(contract.ErrInvalidInput, "rows must be an array of objects.")
			}
		}
		body = map[string]any{"table_name": tableName, "rows": rows}
		if value, ok, err := providers.OptionalBool(input, "applyDefault"); err != nil {
			return nil, err
		} else if ok {
			body["apply_default"] = value
		}
	case "seatable.update_rows":
		method = http.MethodPut
		path = "rows/"
		tableName, err := providers.ProviderInputString(input, "tableName")
		if err != nil {
			return nil, err
		}
		updates, ok := input["updates"].([]any)
		if !ok {
			return nil, contract.Errorf(contract.ErrInvalidInput, "updates must be an array.")
		}
		normalized := make([]any, 0, len(updates))
		for _, item := range updates {
			update, ok := item.(map[string]any)
			if !ok {
				return nil, contract.Errorf(contract.ErrInvalidInput, "updates must be an array of objects.")
			}
			rowID, err := providers.ProviderInputString(update, "rowId")
			if err != nil {
				return nil, err
			}
			row, ok := update["row"].(map[string]any)
			if !ok {
				return nil, contract.Errorf(contract.ErrInvalidInput, "updates[].row must be an object.")
			}
			normalized = append(normalized, map[string]any{"row_id": rowID, "row": row})
		}
		body = map[string]any{"table_name": tableName, "updates": normalized}
	case "seatable.delete_rows":
		method = http.MethodDelete
		path = "rows/"
		tableName, err := providers.ProviderInputString(input, "tableName")
		if err != nil {
			return nil, err
		}
		rowIDs, ok, err := providers.ProviderStringList(input, "rowIds")
		if err != nil || !ok {
			return nil, contract.Errorf(contract.ErrInvalidInput, "rowIds must be an array of non-empty strings.")
		}
		body = map[string]any{"table_name": tableName, "row_ids": rowIDs}
	default:
		return nil, contract.Errorf(contract.ErrActionNotFound, "Action %s is not supported.", req.ActionID)
	}

	target := access.BaseAPIURL + "api/v2/dtables/" + providers.JSEncode(access.BaseUUID) + "/" + path
	if len(query) > 0 {
		target += "?" + query.Encode()
	}
	if method == "" {
		method = http.MethodGet
	}
	raw, status, err := providers.DoProviderCall(ctx, e.client, providers.ProviderCall{
		Method: method, URL: target,
		Headers: map[string]string{"Authorization": "Bearer " + access.AccessToken, "accept": "application/json"},
		Body:    body,
	})
	if err != nil {
		return nil, redact(err)
	}
	if status < 200 || status >= 300 {
		return nil, redact(seatableUpstreamError(raw, status, "SeaTable"))
	}
	payload, err := providers.ProviderJSONObject(raw, "SeaTable")
	if err != nil {
		return nil, redact(err)
	}
	switch req.ActionID {
	case "seatable.get_metadata":
		return map[string]any{"metadata": payload}, nil
	case "seatable.list_rows":
		rows, _ := payload["rows"].([]any)
		return map[string]any{"rows": rows}, nil
	case "seatable.get_row":
		row, _ := payload["row"].(map[string]any)
		return map[string]any{"row": row}, nil
	case "seatable.append_rows":
		count, ok := providers.ProviderInteger(payload["inserted_row_count"])
		if !ok {
			return nil, redact(contract.Errorf(contract.ErrProviderRequest, "SeaTable response is missing inserted_row_count."))
		}
		rowIDs, _ := payload["row_ids"].([]any)
		var firstRow any
		if value, ok := payload["first_row"].(map[string]any); ok {
			firstRow = value
		}
		return map[string]any{"insertedRowCount": count, "rowIds": rowIDs, "firstRow": firstRow, "raw": payload}, nil
	default:
		success, ok := payload["success"].(bool)
		if !ok {
			return nil, redact(contract.Errorf(contract.ErrProviderRequest, "SeaTable response is missing success."))
		}
		return map[string]any{"success": success, "raw": payload}, nil
	}
}

func (e *seatableExecutor) baseAccess(ctx context.Context, serverURL, apiKey string) (seatableAccess, error) {
	raw, status, err := providers.DoProviderCall(ctx, e.client, providers.ProviderCall{
		Method:  http.MethodGet,
		URL:     serverURL + "api/v2.1/dtable/app-access-token/",
		Headers: map[string]string{"Authorization": "Bearer " + apiKey, "accept": "application/json"},
	})
	if err != nil {
		return seatableAccess{}, err
	}
	if status < 200 || status >= 300 {
		return seatableAccess{}, seatableUpstreamError(raw, status, "SeaTable Base-Token")
	}
	payload, err := providers.ProviderJSONObject(raw, "SeaTable")
	if err != nil {
		return seatableAccess{}, err
	}
	accessToken, err := providers.ProviderInputString(payload, "access_token")
	if err != nil {
		return seatableAccess{}, contract.Errorf(contract.ErrProviderRequest, "SeaTable response is missing access_token.")
	}
	baseUUID, err := providers.ProviderInputString(payload, "dtable_uuid")
	if err != nil {
		return seatableAccess{}, contract.Errorf(contract.ErrProviderRequest, "SeaTable response is missing dtable_uuid.")
	}
	apiURL, err := seatableValidateServerURL(providers.ProviderStringOrEmpty(payload["dtable_server"]))
	if err != nil {
		return seatableAccess{}, contract.Errorf(contract.ErrProviderRequest, "SeaTable response is missing a valid dtable_server.")
	}
	return seatableAccess{AccessToken: accessToken, BaseUUID: baseUUID, BaseAPIURL: apiURL}, nil
}

func seatableValidateServerURL(value string) (string, error) {
	parsed, err := url.Parse(strings.TrimSpace(value))
	if err != nil || parsed.Scheme != "https" || parsed.Host == "" || parsed.User != nil {
		return "", contract.Errorf(contract.ErrCredentialInvalid, "The SeaTable Connection credential needs a valid HTTPS serverUrl.")
	}
	host := strings.ToLower(strings.TrimSuffix(parsed.Hostname(), "."))
	if host == "localhost" || strings.HasSuffix(host, ".localhost") || strings.HasSuffix(host, ".local") ||
		host == "metadata.google.internal" || host == "169.254.169.254" {
		return "", contract.Errorf(contract.ErrCredentialInvalid, "SeaTable serverUrl must not target local or cloud-metadata hosts.")
	}
	if ip := net.ParseIP(host); ip != nil {
		if ip.IsLoopback() || ip.IsLinkLocalUnicast() || ip.IsUnspecified() || ip.IsMulticast() {
			return "", contract.Errorf(contract.ErrCredentialInvalid, "SeaTable serverUrl must not target local or reserved IP addresses.")
		}
		if !providers.AllowPrivateNetwork() && !ip.IsGlobalUnicast() {
			return "", contract.Errorf(contract.ErrCredentialInvalid, "SeaTable serverUrl must not target private IP addresses.")
		}
	}
	parsed.RawQuery, parsed.Fragment = "", ""
	parsed.Path = strings.TrimRight(parsed.Path, "/") + "/"
	return parsed.String(), nil
}

func seatableBoolString(value bool) string {
	if value {
		return "true"
	}
	return "false"
}

func seatableUpstreamError(raw []byte, status int, label string) error {
	message := providers.ProviderExtractErrorMessage(raw)
	if message == "" {
		var payload map[string]any
		if json.Unmarshal(raw, &payload) == nil {
			message = providers.ProviderStringOrEmpty(payload["error_message"])
		}
	}
	if message == "" {
		message = label + " request failed"
	}
	return providers.ProviderStatusError(status, message)
}
