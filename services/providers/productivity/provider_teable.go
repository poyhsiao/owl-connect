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

const teableBaseURL = "https://app.teable.cn/api"

type teableExecutor struct {
	client  *http.Client
	baseURL string
}

func NewTeableExecutor() *teableExecutor {
	return &teableExecutor{client: http.DefaultClient, baseURL: teableBaseURL}
}

func (e *teableExecutor) Execute(ctx context.Context, req contract.ExecuteRequest) (any, error) {
	secret, err := providers.ProviderAPIKey(req.Credentials, "Teable", true)
	if err != nil {
		return nil, err
	}
	if secret == "" {
		return nil, contract.Errorf(contract.ErrCredentialInvalid, "The Teable Connection needs an apiKey.")
	}
	input := req.Input
	if input == nil {
		input = map[string]any{}
	}
	var method, path string
	query := url.Values{}
	var body any
	switch req.ActionID {
	case "teable.get_current_user":
		path = "/auth/user"
	case "teable.list_spaces":
		path = "/space"
	case "teable.list_bases":
		id, err := providers.ProviderInputString(input, "spaceId")
		if err != nil {
			return nil, err
		}
		path = "/space/" + providers.JSEncode(id) + "/base"
	case "teable.list_tables":
		id, err := providers.ProviderInputString(input, "baseId")
		if err != nil {
			return nil, err
		}
		path = "/base/" + providers.JSEncode(id) + "/table"
	case "teable.list_records":
		id, err := providers.ProviderInputString(input, "tableId")
		if err != nil {
			return nil, err
		}
		path = "/table/" + providers.JSEncode(id) + "/record"
		teableRecordQuery(query, input, true)
	case "teable.get_record":
		tableID, err := providers.ProviderInputString(input, "tableId")
		if err != nil {
			return nil, err
		}
		recordID, err := providers.ProviderInputString(input, "recordId")
		if err != nil {
			return nil, err
		}
		path = "/table/" + providers.JSEncode(tableID) + "/record/" + providers.JSEncode(recordID)
		teableRecordQuery(query, input, false)
	case "teable.create_records":
		tableID, err := providers.ProviderInputString(input, "tableId")
		if err != nil {
			return nil, err
		}
		records, ok := input["records"].([]any)
		if !ok {
			return nil, contract.Errorf(contract.ErrInvalidInput, "records must be an array of objects.")
		}
		for _, record := range records {
			if _, ok := record.(map[string]any); !ok {
				return nil, contract.Errorf(contract.ErrInvalidInput, "records must be an array of objects.")
			}
		}
		method, path = http.MethodPost, "/table/"+providers.JSEncode(tableID)+"/record"
		body = providers.ProviderCompactMap(map[string]any{
			"records": records, "fieldKeyType": input["fieldKeyType"], "typecast": input["typecast"],
		})
	case "teable.update_record":
		tableID, err := providers.ProviderInputString(input, "tableId")
		if err != nil {
			return nil, err
		}
		recordID, err := providers.ProviderInputString(input, "recordId")
		if err != nil {
			return nil, err
		}
		fields, ok := input["fields"].(map[string]any)
		if !ok {
			return nil, contract.Errorf(contract.ErrInvalidInput, "fields must be an object.")
		}
		method, path = http.MethodPatch, "/table/"+providers.JSEncode(tableID)+"/record/"+providers.JSEncode(recordID)
		body = providers.ProviderCompactMap(map[string]any{
			"record":       map[string]any{"fields": fields},
			"fieldKeyType": input["fieldKeyType"], "typecast": input["typecast"],
		})
	case "teable.delete_record":
		tableID, err := providers.ProviderInputString(input, "tableId")
		if err != nil {
			return nil, err
		}
		recordID, err := providers.ProviderInputString(input, "recordId")
		if err != nil {
			return nil, err
		}
		method, path = http.MethodDelete, "/table/"+providers.JSEncode(tableID)+"/record/"+providers.JSEncode(recordID)
	default:
		return nil, contract.Errorf(contract.ErrActionNotFound, "Action %s is not supported.", req.ActionID)
	}
	if method == "" {
		method = http.MethodGet
	}
	target := strings.TrimRight(e.baseURL, "/") + path
	if len(query) > 0 {
		target += "?" + query.Encode()
	}
	headers := map[string]string{"accept": "application/json", "authorization": "Bearer " + secret}
	var rawBody string
	if body != nil {
		encoded, err := json.Marshal(body)
		if err != nil {
			return nil, contract.Errorf(contract.ErrInvalidInput, "Teable request body is invalid.")
		}
		rawBody = string(encoded)
		headers["content-type"] = "application/json"
	}
	raw, status, err := providers.DoProviderCall(ctx, e.client, providers.ProviderCall{
		Method: method, URL: target, Headers: headers, RawBody: rawBody,
	})
	if err != nil {
		return nil, providers.ProviderRedactError(err, secret)
	}
	payload, err := providers.ProviderJSONValue(raw)
	if err != nil {
		return nil, providers.ProviderRedactError(err, secret)
	}
	if status < 200 || status >= 300 {
		return nil, providers.ProviderRedactError(teableStatusError(status, payload), secret)
	}
	out, err := teableNormalize(req.ActionID, payload, input)
	if err != nil {
		return nil, providers.ProviderRedactError(err, secret)
	}
	return out, nil
}

func teableRecordQuery(query url.Values, input map[string]any, includeList bool) {
	if items, ok := input["projection"].([]any); ok {
		for _, item := range items {
			if text := providers.ProviderQueryString(item); text != "" {
				query.Add("projection", text)
			}
		}
	}
	for _, key := range []string{"cellFormat", "fieldKeyType"} {
		if value := providers.ProviderOptionalString(input, key); value != "" {
			query.Set(key, value)
		}
	}
	if !includeList {
		return
	}
	if value := providers.ProviderOptionalString(input, "viewId"); value != "" {
		query.Set("viewId", value)
	}
	if value, ok := input["ignoreViewQuery"].(bool); ok {
		query.Set("ignoreViewQuery", strings.ToLower(strings.TrimSpace(providers.ProviderStringValue(value))))
	}
	for _, key := range []string{"filter", "orderBy"} {
		if value, ok := input[key]; ok && value != nil {
			encoded, err := json.Marshal(value)
			if err == nil {
				query.Set(key, string(encoded))
			}
		}
	}
	for _, key := range []string{"take", "skip"} {
		if value, ok, err := providers.ProviderOptionalInt(input, key); err == nil && ok {
			query.Set(key, providers.ProviderStringValue(value))
		}
	}
}

func teableStatusError(status int, payload any) error {
	message := providers.ProviderRESTPayloadMessage(payload)
	if message == "" {
		if text, ok := payload.(string); ok {
			message = text
		}
	}
	if message == "" {
		message = "Teable request failed with HTTP " + http.StatusText(status)
	}
	if status == http.StatusTooManyRequests {
		return &contract.RuntimeError{Code: "rate_limited", Status: status, Message: message}
	}
	if status == http.StatusUnauthorized || status == http.StatusForbidden {
		return contract.Errorf(contract.ErrCredentialInvalid, "%s", message)
	}
	if status >= 400 && status < 500 {
		return contract.Errorf(contract.ErrInvalidInput, "%s", message)
	}
	return providers.ProviderStatusError(status, message)
}

func teableNormalize(action string, payload any, input map[string]any) (any, error) {
	object := func(value any, label string) (map[string]any, error) {
		record, ok := value.(map[string]any)
		if !ok {
			return nil, contract.Errorf(contract.ErrProviderRequest, "Teable %s must be an object.", label)
		}
		return record, nil
	}
	array := func(value any, label string) ([]any, error) {
		items, ok := value.([]any)
		if !ok {
			return nil, contract.Errorf(contract.ErrProviderRequest, "Teable %s must be an array.", label)
		}
		for _, item := range items {
			if _, ok := item.(map[string]any); !ok {
				return nil, contract.Errorf(contract.ErrProviderRequest, "Teable %s item must be an object.", label)
			}
		}
		return items, nil
	}
	switch action {
	case "teable.get_current_user":
		user, err := object(payload, "user")
		if err != nil {
			return nil, err
		}
		return providers.ProviderCompactMap(map[string]any{
			"id": user["id"], "name": user["name"], "avatar": user["avatar"], "email": user["email"],
		}), nil
	case "teable.list_spaces":
		items, err := array(payload, "space list")
		return map[string]any{"spaces": items}, err
	case "teable.list_bases":
		items, err := array(payload, "base list")
		return map[string]any{"bases": items}, err
	case "teable.list_tables":
		items, err := array(payload, "table list")
		return map[string]any{"tables": items}, err
	case "teable.list_records":
		root, err := object(payload, "record list")
		if err != nil {
			return nil, err
		}
		records, err := array(root["records"], "records")
		if err != nil {
			return nil, err
		}
		return providers.ProviderCompactMap(map[string]any{"records": records, "extra": root["extra"]}), nil
	case "teable.get_record":
		record, err := object(payload, "record")
		return map[string]any{"record": record}, err
	case "teable.create_records":
		root, err := object(payload, "create records response")
		if err != nil {
			return nil, err
		}
		records, err := array(root["records"], "created records")
		return map[string]any{"records": records}, err
	case "teable.update_record":
		record, err := object(payload, "updated record")
		return map[string]any{"record": record}, err
	case "teable.delete_record":
		return map[string]any{"deleted": true, "recordId": providers.ProviderOptionalString(input, "recordId")}, nil
	}
	return payload, nil
}
