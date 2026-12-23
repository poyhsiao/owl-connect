package devtools

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/url"
	"strings"

	"app/services/contract"
	"app/services/providers"
)

const celigoDefaultBaseURL = "https://api.integrator.io"

var celigoAllowedHosts = map[string]bool{"api.integrator.io": true, "api.eu.integrator.io": true}

// celigoExecutor implements the Celigo integrator.io resource reads.
type celigoExecutor struct {
	client  *http.Client
	baseURL string
}

func NewCeligoExecutor() *celigoExecutor {
	return &celigoExecutor{client: http.DefaultClient, baseURL: celigoDefaultBaseURL}
}

func (e *celigoExecutor) Execute(ctx context.Context, req contract.ExecuteRequest) (any, error) {
	switch req.ActionID {
	case "celigo.get_token_info", "celigo.list_exports", "celigo.get_export",
		"celigo.list_imports", "celigo.get_import", "celigo.list_flows",
		"celigo.get_flow", "celigo.get_connection":
	default:
		return nil, contract.Errorf(contract.ErrActionNotFound, "Action %s is not supported.", req.ActionID)
	}

	auth, secret, err := providers.ResolveAPIKeySecret(req.Credentials, "Celigo", providers.APIKeyHeader("Authorization", "Bearer "))
	if err != nil {
		return nil, err
	}
	var credential struct {
		APIBaseURL string `json:"apiBaseUrl"`
	}
	_ = json.Unmarshal([]byte(req.Credentials), &credential)
	baseURL := e.baseURL
	if credential.APIBaseURL != "" {
		baseURL, err = celigoResolveBaseURL(credential.APIBaseURL)
		if err != nil {
			return nil, err
		}
	}

	path := ""
	notFoundAsInvalidInput := false
	switch req.ActionID {
	case "celigo.get_token_info":
		path = "/v1/tokenInfo"
	case "celigo.list_exports":
		path = "/v1/exports"
	case "celigo.get_export":
		id, err := providers.ProviderInputString(req.Input, "exportId")
		if err != nil {
			return nil, err
		}
		path, notFoundAsInvalidInput = "/v1/exports/"+url.PathEscape(id), true
	case "celigo.list_imports":
		path = "/v1/imports"
	case "celigo.get_import":
		id, err := providers.ProviderInputString(req.Input, "importId")
		if err != nil {
			return nil, err
		}
		path, notFoundAsInvalidInput = "/v1/imports/"+url.PathEscape(id), true
	case "celigo.list_flows":
		path = "/v1/flows"
	case "celigo.get_flow":
		id, err := providers.ProviderInputString(req.Input, "flowId")
		if err != nil {
			return nil, err
		}
		path, notFoundAsInvalidInput = "/v1/flows/"+url.PathEscape(id), true
	case "celigo.get_connection":
		id, err := providers.ProviderInputString(req.Input, "connectionId")
		if err != nil {
			return nil, err
		}
		path, notFoundAsInvalidInput = "/v1/connections/"+url.PathEscape(id), true
	}

	payload, err := e.requestJSON(ctx, baseURL, path, auth, secret, notFoundAsInvalidInput)
	if err != nil {
		return nil, err
	}

	switch req.ActionID {
	case "celigo.get_token_info":
		info, err := celigoTokenInfo(payload)
		if err != nil {
			return nil, err
		}

		return map[string]any{"tokenInfo": info}, nil
	case "celigo.list_exports":
		return celigoListResource(payload, "exports")
	case "celigo.list_imports":
		return celigoListResource(payload, "imports")
	case "celigo.list_flows":
		return celigoListResource(payload, "flows")
	case "celigo.get_export":
		return celigoGetResource(payload, "export")
	case "celigo.get_import":
		return celigoGetResource(payload, "import")
	case "celigo.get_flow":
		return celigoGetResource(payload, "flow")
	default:
		return celigoGetResource(payload, "connection")
	}
}

func (e *celigoExecutor) requestJSON(ctx context.Context, baseURL, path string, auth providers.APIKeyAuth, secret string, notFoundAsInvalidInput bool) (any, error) {
	raw, status, err := providers.DoProviderCall(ctx, e.client, providers.ProviderCall{
		Method:  http.MethodGet,
		URL:     strings.TrimSuffix(baseURL, "/") + path,
		Headers: map[string]string{auth.HeaderName: auth.HeaderValue},
	})
	if err != nil {
		return nil, providers.ProviderRedactError(err, secret)
	}

	var payload any
	invalidJSON := false
	empty := len(raw) == 0
	if !empty {
		if json.Unmarshal(raw, &payload) != nil {
			invalidJSON = true
		}
	}

	if status < 200 || status >= 300 {
		message := ""
		if !invalidJSON && !empty {
			message = celigoErrorMessage(payload)
		}
		return nil, providers.ProviderRedactError(celigoMapError(status, message, notFoundAsInvalidInput), secret)
	}
	if invalidJSON {
		return nil, contract.Errorf(contract.ErrProviderRequest, "Celigo returned invalid JSON.")
	}
	if empty {
		return nil, contract.Errorf(contract.ErrProviderRequest, "Celigo returned an empty response.")
	}

	return payload, nil
}

func celigoResolveBaseURL(value string) (string, error) {
	text := strings.TrimSpace(value)
	if text == "" {
		return celigoDefaultBaseURL, nil
	}
	parsed, err := url.Parse(text)
	if err != nil {
		return "", contract.Errorf(contract.ErrInvalidInput, "apiBaseUrl must be a valid URL.")
	}
	if parsed.Scheme != "https" {
		return "", contract.Errorf(contract.ErrInvalidInput, "apiBaseUrl must use https.")
	}
	if !celigoAllowedHosts[parsed.Host] {
		return "", contract.Errorf(contract.ErrInvalidInput, "apiBaseUrl must be an approved Celigo API host.")
	}
	normalizedPath := strings.TrimRight(parsed.Path, "/")
	if normalizedPath != "" && normalizedPath != "/v1" {
		return "", contract.Errorf(contract.ErrInvalidInput, "apiBaseUrl must point to the API root or /v1.")
	}
	if parsed.RawQuery != "" || parsed.Fragment != "" {
		return "", contract.Errorf(contract.ErrInvalidInput, "apiBaseUrl must not include query parameters or fragments.")
	}

	return parsed.Scheme + "://" + parsed.Host, nil
}

func celigoMapError(status int, message string, notFoundAsInvalidInput bool) error {
	if status == http.StatusTooManyRequests {
		if message == "" {
			message = "Celigo rate limit exceeded"
		}

		return &contract.RuntimeError{Code: "rate_limited", Status: http.StatusTooManyRequests, Message: message}
	}
	if status == http.StatusNotFound && notFoundAsInvalidInput {
		if message == "" {
			message = "Celigo resource not found"
		}

		return contract.Errorf(contract.ErrInvalidInput, "%s", message)
	}
	if status == http.StatusBadRequest || status == http.StatusUnauthorized || status == http.StatusForbidden {
		if message == "" {
			message = "Celigo request was rejected"
		}

		return contract.Errorf(contract.ErrInvalidInput, "%s", message)
	}
	if message == "" {
		message = fmt.Sprintf("Celigo request failed with status %d", status)
	}
	mapped := status
	if status >= 500 {
		mapped = http.StatusBadGateway
	}

	return &contract.RuntimeError{Code: "provider_error", Status: mapped, Message: message}
}

func celigoErrorMessage(payload any) string {
	record, ok := payload.(map[string]any)
	if !ok {
		return ""
	}
	for _, key := range []string{"message", "error", "detail"} {
		if text, ok := record[key].(string); ok && text != "" {
			return text
		}
	}
	errors, ok := record["errors"].([]any)
	if !ok {
		return ""
	}
	for _, item := range errors {
		entry, ok := item.(map[string]any)
		if !ok {
			continue
		}
		for _, key := range []string{"message", "error", "detail"} {
			if text, ok := entry[key].(string); ok && text != "" {
				return text
			}
		}
	}

	return ""
}

func celigoTokenInfo(payload any) (map[string]any, error) {
	record, err := celigoResponseObject(payload, "tokenInfo")
	if err != nil {
		return nil, err
	}
	userID, _ := record["_userId"].(string)
	if userID == "" {
		return nil, contract.Errorf(contract.ErrProviderRequest, "Celigo token info response is missing _userId")
	}

	return map[string]any{"_userId": userID, "scope": celigoStringArray(record["scope"])}, nil
}

func celigoListResource(payload any, fieldName string) (any, error) {
	items, err := celigoResourceArray(payload, fieldName)
	if err != nil {
		return nil, err
	}

	return map[string]any{fieldName: items}, nil
}

func celigoGetResource(payload any, fieldName string) (any, error) {
	record, err := celigoResponseObject(payload, fieldName)
	if err != nil {
		return nil, err
	}
	if nested, ok := record[fieldName].(map[string]any); ok {
		return map[string]any{fieldName: nested}, nil
	}
	if nested, ok := record["data"].(map[string]any); ok {
		return map[string]any{fieldName: nested}, nil
	}

	return map[string]any{fieldName: record}, nil
}

func celigoResourceArray(payload any, fieldName string) ([]any, error) {
	if items, ok := payload.([]any); ok {
		return celigoObjectItems(items, fieldName)
	}
	record, err := celigoResponseObject(payload, fieldName)
	if err != nil {
		return nil, err
	}
	items, ok := record[fieldName].([]any)
	if !ok {
		return nil, contract.Errorf(contract.ErrProviderRequest, "Celigo %s response is not an array", fieldName)
	}

	return celigoObjectItems(items, fieldName)
}

func celigoObjectItems(items []any, fieldName string) ([]any, error) {
	out := make([]any, 0, len(items))
	for index, item := range items {
		record, ok := item.(map[string]any)
		if !ok {
			return nil, contract.Errorf(contract.ErrProviderRequest, "Celigo %s[%d] response is not an object", fieldName, index)
		}
		out = append(out, record)
	}

	return out, nil
}

func celigoResponseObject(payload any, fieldName string) (map[string]any, error) {
	record, ok := payload.(map[string]any)
	if !ok {
		return nil, contract.Errorf(contract.ErrProviderRequest, "Celigo %s response is not an object", fieldName)
	}

	return record, nil
}

func celigoStringArray(value any) []any {
	items, ok := value.([]any)
	if !ok {
		return []any{}
	}
	out := make([]any, 0, len(items))
	for _, item := range items {
		if text, ok := item.(string); ok && text != "" {
			out = append(out, text)
		}
	}

	return out
}
