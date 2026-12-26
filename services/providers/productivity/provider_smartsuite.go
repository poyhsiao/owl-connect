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

const smartsuiteAPIBaseURL = "https://app.smartsuite.com/api/v1"

type smartsuiteCredential struct {
	APIKey      string `json:"apiKey"`
	WorkspaceID string `json:"workspaceId"`
}

type smartsuiteExecutor struct {
	client  *http.Client
	baseURL string
}

func NewSmartsuiteExecutor() *smartsuiteExecutor {
	return &smartsuiteExecutor{client: http.DefaultClient, baseURL: smartsuiteAPIBaseURL}
}

func (e *smartsuiteExecutor) Execute(ctx context.Context, req contract.ExecuteRequest) (any, error) {
	var credential smartsuiteCredential
	if err := json.Unmarshal([]byte(req.Credentials), &credential); err != nil {
		return nil, contract.Errorf(contract.ErrCredentialInvalid, "The SmartSuite Connection credential must be JSON with an apiKey and workspaceId.")
	}
	apiKey := strings.TrimSpace(credential.APIKey)
	if apiKey == "" {
		return nil, contract.Errorf(contract.ErrCredentialInvalid, "The SmartSuite Connection credential needs an apiKey.")
	}
	workspaceID := strings.TrimSpace(credential.WorkspaceID)
	if workspaceID == "" {
		return nil, contract.Errorf(contract.ErrCredentialInvalid, "SmartSuite requires workspaceId")
	}
	input := req.Input
	if input == nil {
		input = map[string]any{}
	}

	method := http.MethodGet
	var path string
	query := url.Values{}
	var body any
	var wrap func(any) (any, error)
	switch strings.TrimPrefix(req.ActionID, "smartsuite.") {
	case "list_solutions":
		path = "/solutions/"
		wrap = func(payload any) (any, error) {
			items, ok := payload.([]any)
			if !ok {
				return nil, contract.Errorf(contract.ErrProviderRequest, "SmartSuite solutions response was not an array.")
			}
			return map[string]any{"solutions": items}, nil
		}
	case "list_tables":
		path = "/applications/"
		if solutionID := providers.ProviderOptionalString(input, "solutionId"); solutionID != "" {
			query.Set("solution", solutionID)
		}
		wrap = func(payload any) (any, error) {
			items, ok := payload.([]any)
			if !ok {
				return nil, contract.Errorf(contract.ErrProviderRequest, "SmartSuite tables response was not an array.")
			}
			return map[string]any{"tables": items}, nil
		}
	case "list_records":
		tableID, err := providers.ProviderInputString(input, "tableId")
		if err != nil {
			return nil, contract.Errorf(contract.ErrInvalidInput, "SmartSuite requires tableId")
		}
		method, path = http.MethodPost, "/applications/"+providers.JSEncode(tableID)+"/records/list/"
		smartsuiteSetQuery(query, input, "offset", "limit", "includeDeleted")
		if _, ok := input["includeDeleted"]; ok {
			query.Set("all", strconv.FormatBool(smartsuiteBool(input["includeDeleted"])))
			query.Del("includeDeleted")
		}
		body = smartsuiteCompact(map[string]any{
			"hydrated": smartsuiteNullableBool(input["hydrated"]),
			"sort":     input["sort"],
			"filter":   input["filter"],
		})
		wrap = func(payload any) (any, error) {
			record, ok := payload.(map[string]any)
			if !ok {
				return nil, contract.Errorf(contract.ErrProviderRequest, "SmartSuite record list response did not include items.")
			}
			items, ok := record["items"].([]any)
			if !ok {
				return nil, contract.Errorf(contract.ErrProviderRequest, "SmartSuite record list response did not include items.")
			}
			return map[string]any{
				"total":   record["total"],
				"offset":  record["offset"],
				"limit":   record["limit"],
				"records": items,
			}, nil
		}
	case "get_record", "update_record", "delete_record":
		tableID, err := providers.ProviderInputString(input, "tableId")
		if err != nil {
			return nil, contract.Errorf(contract.ErrInvalidInput, "SmartSuite requires tableId")
		}
		recordID, err := providers.ProviderInputString(input, "recordId")
		if err != nil {
			return nil, contract.Errorf(contract.ErrInvalidInput, "SmartSuite requires recordId")
		}
		path = "/applications/" + providers.JSEncode(tableID) + "/records/" + providers.JSEncode(recordID) + "/"
		switch strings.TrimPrefix(req.ActionID, "smartsuite.") {
		case "get_record":
			if _, ok := input["hydrated"]; ok {
				query.Set("hydrated", strconv.FormatBool(smartsuiteBool(input["hydrated"])))
			}
			wrap = smartsuiteRecordWrap("record")
		case "update_record":
			method = http.MethodPatch
			fields, ok := input["fields"].(map[string]any)
			if !ok {
				return nil, contract.Errorf(contract.ErrInvalidInput, "SmartSuite requires fields object")
			}
			body = fields
			wrap = smartsuiteRecordWrap("record")
		default:
			method = http.MethodDelete
			wrap = func(any) (any, error) { return map[string]any{"deleted": true}, nil }
		}
	case "create_record":
		tableID, err := providers.ProviderInputString(input, "tableId")
		if err != nil {
			return nil, contract.Errorf(contract.ErrInvalidInput, "SmartSuite requires tableId")
		}
		method, path = http.MethodPost, "/applications/"+providers.JSEncode(tableID)+"/records/"
		fields, ok := input["fields"].(map[string]any)
		if !ok {
			return nil, contract.Errorf(contract.ErrInvalidInput, "SmartSuite requires fields object")
		}
		body = fields
		wrap = smartsuiteRecordWrap("record")
	default:
		return nil, contract.Errorf(contract.ErrActionNotFound, "Action %s is not supported.", req.ActionID)
	}

	target := strings.TrimRight(e.baseURL, "/") + path
	if len(query) > 0 {
		target += "?" + query.Encode()
	}
	headers := map[string]string{
		"Authorization": "Token " + apiKey,
		"account-id":    workspaceID,
	}
	if body != nil {
		headers["content-type"] = "application/json"
	}
	raw, status, err := providers.DoProviderCall(ctx, e.client, providers.ProviderCall{
		Method:  method,
		URL:     target,
		Body:    body,
		Headers: headers,
	})
	if err != nil {
		return nil, providers.ProviderRedactError(err, apiKey)
	}
	payload, parseErr := providers.ProviderJSONValue(raw)
	if status < 200 || status >= 300 {
		return nil, providers.ProviderUpstreamError(raw, status, apiKey, "SmartSuite")
	}
	if parseErr != nil {
		return nil, providers.ProviderRedactError(parseErr, apiKey)
	}
	return wrap(payload)
}

func smartsuiteRecordWrap(key string) func(any) (any, error) {
	return func(payload any) (any, error) {
		record, ok := payload.(map[string]any)
		if !ok {
			return nil, contract.Errorf(contract.ErrProviderRequest, "SmartSuite %s response was not an object.", key)
		}
		return map[string]any{key: record}, nil
	}
}

func smartsuiteSetQuery(query url.Values, input map[string]any, names ...string) {
	for _, name := range names {
		switch typed := input[name].(type) {
		case string:
			if strings.TrimSpace(typed) != "" {
				query.Set(name, typed)
			}
		case bool:
			query.Set(name, strconv.FormatBool(typed))
		case int, float64:
			query.Set(name, providers.ProviderStringValue(typed))
		}
	}
}

func smartsuiteBool(value any) bool {
	flag, _ := value.(bool)
	return flag
}

func smartsuiteNullableBool(value any) any {
	if _, ok := value.(bool); ok {
		return value
	}
	return nil
}

func smartsuiteCompact(fields map[string]any) map[string]any {
	out := make(map[string]any, len(fields))
	for key, value := range fields {
		if value != nil {
			out[key] = value
		}
	}
	return out
}
