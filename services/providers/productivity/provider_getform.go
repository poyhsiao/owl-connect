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

const (
	getformSubmitBaseURL = "https://forminit.com"
	getformAPIBaseURL    = "https://api.forminit.com"
)

// getformExecutor implements the Forminit form submission and listing actions.
type getformExecutor struct {
	client    *http.Client
	submitURL string
	apiURL    string
}

func NewGetformExecutor() *getformExecutor {
	return &getformExecutor{client: http.DefaultClient, submitURL: getformSubmitBaseURL, apiURL: getformAPIBaseURL}
}

func (e *getformExecutor) Execute(ctx context.Context, req contract.ExecuteRequest) (any, error) {
	switch req.ActionID {
	case "getform.submit_form":
		return e.submitForm(ctx, req)
	case "getform.list_submissions":
		return e.listSubmissions(ctx, req)
	default:
		return nil, contract.Errorf(contract.ErrActionNotFound, "Action %s is not supported.", req.ActionID)
	}
}

func (e *getformExecutor) submitForm(ctx context.Context, req contract.ExecuteRequest) (any, error) {
	formID, err := providers.ProviderInputString(req.Input, "formId")
	if err != nil {
		return nil, err
	}
	if blocks, ok := req.Input["blocks"].([]any); ok {
		for _, block := range blocks {
			if record, ok := block.(map[string]any); ok && record["type"] == "file" {
				return nil, contract.Errorf(contract.ErrInvalidInput, "getform submit_form does not support file blocks in the first pass; use non-file JSON blocks only.")
			}
		}
	}

	auth, err := providers.ResolveAPIKey(req.Credentials, "Getform", providers.APIKeyHeader("x-api-key", ""))
	if err != nil {
		return nil, err
	}

	return e.request(ctx, auth.HeaderValue,
		providers.ProviderCall{
			Method: http.MethodPost,
			URL:    e.submitURL + "/f/" + url.PathEscape(formID),
			Body:   map[string]any{"blocks": req.Input["blocks"]},
		},
	)
}

func (e *getformExecutor) listSubmissions(ctx context.Context, req contract.ExecuteRequest) (any, error) {
	formID, err := providers.ProviderInputString(req.Input, "formId")
	if err != nil {
		return nil, err
	}
	query := url.Values{}
	for _, name := range []string{"page", "size"} {
		value, ok, err := providers.ProviderOptionalInt(req.Input, name)
		if err != nil {
			return nil, err
		}
		if ok {
			query.Set(name, strconv.Itoa(value))
		}
	}
	if value := providers.ProviderOptionalString(req.Input, "query"); value != "" {
		query.Set("query", value)
	}
	if files, ok := req.Input["files"].(bool); ok {
		query.Set("files", strconv.FormatBool(files))
	}
	if value := providers.ProviderOptionalString(req.Input, "timezone"); value != "" {
		query.Set("timezone", value)
	}

	auth, err := providers.ResolveAPIKey(req.Credentials, "Getform", providers.APIKeyHeader("x-api-key", ""))
	if err != nil {
		return nil, err
	}
	endpoint := e.apiURL + "/v1/forms/" + url.PathEscape(formID)
	if len(query) > 0 {
		endpoint += "?" + query.Encode()
	}

	return e.request(ctx, auth.HeaderValue, providers.ProviderCall{Method: http.MethodGet, URL: endpoint})
}

func (e *getformExecutor) request(ctx context.Context, apiKey string, call providers.ProviderCall) (any, error) {
	call.Headers = map[string]string{"x-api-key": apiKey}
	raw, status, err := providers.DoProviderCall(ctx, e.client, call)
	if err != nil {
		return nil, providers.ProviderRedactError(err, apiKey)
	}

	if status < 200 || status >= 300 {
		payload := getformErrorPayload(raw)
		normalizedStatus := getformErrorStatus(status, payload)
		message := providers.ProviderRedactKey(getformErrorMessage(payload, normalizedStatus), apiKey)

		return nil, getformStatusError(normalizedStatus, message)
	}

	payload, err := getformPayload(raw)
	if err != nil {
		return nil, err
	}
	if record, ok := payload.(map[string]any); ok && record["success"] == false {
		normalizedStatus := getformErrorStatus(status, record)

		return nil, getformStatusError(normalizedStatus, providers.ProviderRedactKey(getformErrorMessage(record, normalizedStatus), apiKey))
	}

	return payload, nil
}

func getformErrorPayload(raw []byte) any {
	if strings.TrimSpace(string(raw)) == "" {
		return nil
	}
	payload, err := providers.ProviderJSONValue(raw)
	if err != nil {
		return string(raw)
	}

	return payload
}

func getformPayload(raw []byte) (any, error) {
	if strings.TrimSpace(string(raw)) == "" {
		return nil, contract.Errorf(contract.ErrProviderRequest, "empty getform response.")
	}
	payload, err := providers.ProviderJSONValue(raw)
	if err != nil {
		return nil, contract.Errorf(contract.ErrProviderRequest, "invalid getform JSON response.")
	}

	return payload, nil
}

func getformErrorStatus(status int, payload any) int {
	if record, ok := payload.(map[string]any); ok {
		for _, name := range []string{"code", "statusCode"} {
			if code, ok := record[name].(float64); ok && code == float64(int(code)) && code >= 400 {
				return int(code)
			}
		}
	}
	if status >= 400 {
		return status
	}

	return http.StatusBadGateway
}

func getformErrorMessage(payload any, status int) string {
	if record, ok := payload.(map[string]any); ok {
		for _, name := range []string{"message", "error"} {
			if text, ok := record[name].(string); ok && strings.TrimSpace(text) != "" {
				return strings.TrimSpace(text)
			}
		}
	}
	switch status {
	case http.StatusBadRequest:
		return "getform request is invalid"
	case http.StatusUnauthorized:
		return "getform api key is missing or invalid"
	case http.StatusForbidden:
		return "getform request is forbidden"
	case http.StatusNotFound:
		return "getform resource not found"
	case http.StatusTooManyRequests:
		return "getform rate limit exceeded"
	default:
		return "getform request failed"
	}
}

func getformStatusError(status int, message string) error {
	if status == http.StatusUnauthorized || status == http.StatusForbidden {
		status = http.StatusBadGateway
	}

	return providers.ProviderStatusError(status, message)
}
