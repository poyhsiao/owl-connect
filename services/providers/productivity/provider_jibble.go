package productivity

import (
	"context"
	"net/http"
	"net/url"
	"strconv"
	"strings"

	"app/services/contract"
	"app/services/providers"
)

const jibbleDefaultBaseURL = "https://workspace.prod.jibble.io/v1"

var jibbleQueryNames = map[string]string{
	"select": "$select", "expand": "$expand", "filter": "$filter", "count": "$count",
	"skip": "$skip", "top": "$top", "orderBy": "$orderby",
}

// JibbleExecutor implements the Jibble OData API actions.
type JibbleExecutor struct {
	Client  *http.Client
	BaseURL string
}

func NewJibbleExecutor() *JibbleExecutor {
	return &JibbleExecutor{Client: http.DefaultClient, BaseURL: jibbleDefaultBaseURL}
}

func (e *JibbleExecutor) baseURL() string {
	if strings.TrimSpace(e.BaseURL) == "" {
		return jibbleDefaultBaseURL
	}
	return strings.TrimRight(e.BaseURL, "/")
}

func (e *JibbleExecutor) Execute(ctx context.Context, req contract.ExecuteRequest) (any, error) {
	auth, apiKey, err := providers.ResolveAPIKeySecret(req.Credentials, "Jibble", providers.APIKeyHeader("Authorization", "Bearer "))
	if err != nil {
		return nil, err
	}

	action := strings.TrimPrefix(req.ActionID, "jibble.")
	var path, method string
	var query, body map[string]any
	switch action {
	case "get_organizations":
		path, method = "/Organizations", http.MethodGet
	case "list_members":
		path, method, query = "/People", http.MethodGet, req.Input
	case "list_locations":
		path, method, query = "/Locations", http.MethodGet, req.Input
	case "create_location":
		path, method, body = "/Locations", http.MethodPost, req.Input
		if err := jibbleValidateLocation(req.Input, true); err != nil {
			return nil, err
		}
	case "update_location", "delete_location":
		id, err := jibbleLocationID(req.Input)
		if err != nil {
			return nil, err
		}
		path = "/Locations(" + id + ")"
		if action == "update_location" {
			method, body = http.MethodPatch, jibbleWithout(req.Input, "locationId")
			if err := jibbleValidateLocation(req.Input, false); err != nil {
				return nil, err
			}
		} else {
			method = http.MethodDelete
		}
	default:
		return nil, contract.Errorf(contract.ErrActionNotFound, "Action %s is not supported.", req.ActionID)
	}

	payload, status, err := e.request(ctx, auth.HeaderValue, path, method, query, body)
	if err != nil {
		return nil, providers.ProviderRedactError(err, apiKey)
	}
	if status < 200 || status >= 300 {
		return nil, providers.ProviderRedactError(providers.ProviderStatusError(status, jibbleErrorMessage(payload)), apiKey)
	}
	switch action {
	case "get_organizations", "list_members", "list_locations":
		return jibbleCollection(payload)
	case "create_location":
		record, ok := payload.(map[string]any)
		if !ok {
			return nil, contract.Errorf(contract.ErrProviderRequest, "Jibble location response is not an object.")
		}
		return map[string]any{"location": record}, nil
	default:
		return map[string]any{"ok": true}, nil
	}
}

func (e *JibbleExecutor) request(ctx context.Context, authorization, path, method string, query, body map[string]any) (any, int, error) {
	client := e.Client
	if client == nil {
		client = http.DefaultClient
	}
	values := url.Values{}
	for key, value := range query {
		if value == nil || key == "nextLink" {
			continue
		}
		name := jibbleQueryNames[key]
		if name == "" {
			name = key
		}
		values.Set(name, jibbleQueryValue(value))
	}
	target := e.baseURL() + path
	if len(values) > 0 {
		target += "?" + values.Encode()
	}
	call := providers.ProviderCall{
		Method:  method,
		URL:     target,
		Headers: map[string]string{"Authorization": authorization, "content-type": "application/json"},
	}
	if body != nil {
		call.Body = jibbleCompact(body)
	}
	raw, status, err := providers.DoProviderCall(ctx, client, call)
	if err != nil {
		return nil, 0, err
	}
	payload, err := providers.ProviderJSONValue(raw)
	if err != nil {
		return nil, status, err
	}
	return payload, status, nil
}

func jibbleQueryValue(value any) string {
	switch typed := value.(type) {
	case string:
		return typed
	case []any:
		parts := make([]string, 0, len(typed))
		for _, item := range typed {
			if text, ok := item.(string); ok {
				parts = append(parts, text)
			}
		}
		return strings.Join(parts, ",")
	case int:
		return strconv.Itoa(typed)
	default:
		return providers.ProviderStringValue(value)
	}
}

func jibbleCompact(input map[string]any) map[string]any {
	out := make(map[string]any, len(input))
	for _, key := range []string{"name", "address", "status", "geoFence", "coordinates"} {
		if value, ok := input[key]; ok && value != nil {
			out[key] = value
		}
	}
	return out
}

func jibbleWithout(input map[string]any, exclude string) map[string]any {
	out := make(map[string]any, len(input))
	for k, v := range input {
		if k != exclude {
			out[k] = v
		}
	}
	return out
}

func jibbleLocationID(input map[string]any) (string, error) {
	id, err := providers.ProviderInputString(input, "locationId")
	if err != nil {
		return "", err
	}
	if strings.ContainsAny(id, "/\\()") || strings.Contains(id, "..") {
		return "", contract.Errorf(contract.ErrInvalidInput, "locationId contains invalid path characters.")
	}
	return url.PathEscape(id), nil
}

func jibbleValidateLocation(input map[string]any, requireName bool) error {
	if requireName {
		if _, err := providers.ProviderInputString(input, "name"); err != nil {
			return err
		}
	} else if name, ok := input["name"]; ok && name != nil {
		if _, err := providers.ProviderInputString(input, "name"); err != nil {
			return err
		}
	}
	if status, ok := input["status"].(string); ok && status != "" && status != "Active" && status != "Archived" {
		return contract.Errorf(contract.ErrInvalidInput, "status must be Active or Archived.")
	}
	return nil
}

func jibbleCollection(payload any) (any, error) {
	record, ok := payload.(map[string]any)
	if !ok {
		return nil, contract.Errorf(contract.ErrProviderRequest, "Jibble collection response is not an object.")
	}
	items, ok := record["value"].([]any)
	if !ok {
		return nil, contract.Errorf(contract.ErrProviderRequest, "Jibble collection response has no value array.")
	}
	return map[string]any{"items": items, "count": record["@odata.count"], "nextLink": record["@odata.nextLink"]}, nil
}

func jibbleErrorMessage(payload any) string {
	record, ok := payload.(map[string]any)
	if !ok {
		return ""
	}
	for _, key := range []string{"message", "error"} {
		if text, ok := record[key].(string); ok && strings.TrimSpace(text) != "" {
			return text
		}
	}
	return ""
}
