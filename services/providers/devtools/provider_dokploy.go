package devtools

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/url"
	"regexp"
	"strconv"
	"strings"

	"app/services/contract"
	"app/services/providers"
)

var dokploySensitiveQuery = regexp.MustCompile(`(?i)([?&](?:api[-_]?key|authorization|cookie|password|secret|token)=)[^&#\s]*`)

// DokployExecutor implements Dokploy's generated API operations against a
// self-hosted instance configured in the Connection credential.
type DokployExecutor struct {
	Client              *http.Client
	BaseURL             string
	AllowPrivateNetwork bool
}

func NewDokployExecutor() *DokployExecutor { return &DokployExecutor{} }

func (e *DokployExecutor) client() *http.Client {
	if e.Client != nil {
		return e.Client
	}

	return http.DefaultClient
}

func (e *DokployExecutor) Execute(ctx context.Context, req contract.ExecuteRequest) (any, error) {
	operation, ok := dokployOperationByID(req.ActionID)
	if !ok {
		return nil, contract.Errorf(contract.ErrActionNotFound, "Action %s is not supported.", req.ActionID)
	}

	var credential struct {
		APIKey  string `json:"apiKey"`
		BaseURL string `json:"baseUrl"`
	}
	if strings.TrimSpace(req.Credentials) == "" {
		return nil, contract.Errorf(contract.ErrCredentialInvalid, "The Dokploy Connection has no api_key credential.")
	}
	if err := json.Unmarshal([]byte(req.Credentials), &credential); err != nil {
		return nil, contract.Errorf(contract.ErrCredentialInvalid, "The Dokploy Connection credential must be JSON with an apiKey and baseUrl.")
	}
	apiKey := strings.TrimSpace(credential.APIKey)
	if apiKey == "" {
		return nil, contract.Errorf(contract.ErrCredentialInvalid, "The Dokploy Connection credential needs an apiKey.")
	}
	baseURL, err := e.normalizeBaseURL(credential.BaseURL)
	if err != nil {
		return nil, err
	}
	auth := providers.APIKeyAuth{HeaderName: "x-api-key", HeaderValue: apiKey}

	if operation.Multipart {
		return nil, contract.Errorf(contract.ErrInvalidInput, "%s requires a transit file upload, which is not supported by the Go runtime.", req.ActionID)
	}
	for _, field := range operation.Required {
		value, exists := req.Input[field]
		if !exists || value == nil {
			return nil, contract.Errorf(contract.ErrInvalidInput, "%s is required for %s.", field, req.ActionID)
		}
		if text, ok := value.(string); ok && strings.TrimSpace(text) == "" {
			return nil, contract.Errorf(contract.ErrInvalidInput, "%s must not be empty.", field)
		}
	}

	endpoint := baseURL + operation.Path
	query := url.Values{}
	for _, field := range operation.Query {
		dokployAppendQuery(query, field, req.Input[field])
	}
	if encoded := query.Encode(); encoded != "" {
		endpoint += "?" + encoded
	}
	var body any
	if operation.Method == http.MethodPost || operation.Method == http.MethodPut || operation.Method == http.MethodPatch {
		payload := map[string]any{}
		for _, field := range operation.Body {
			if value, exists := req.Input[field]; exists && value != nil {
				payload[field] = value
			}
		}
		if len(payload) > 0 {
			body = payload
		}
	}

	raw, status, err := providers.DoProviderCall(ctx, e.client(), providers.ProviderCall{
		Method: operation.Method, URL: endpoint, Body: body,
		Headers: map[string]string{auth.HeaderName: auth.HeaderValue},
	})
	if err != nil {
		return nil, dokployRedact(providers.ProviderRedactError(err, apiKey), apiKey)
	}
	payload, err := providers.ProviderJSONValue(raw)
	if err != nil {
		return nil, dokployRedact(providers.ProviderRedactError(err, apiKey), apiKey)
	}
	if status < 200 || status >= 300 {
		message := dokployMessage(payload)
		if message == "" {
			message = fmt.Sprintf("Dokploy request failed with HTTP %d", status)
		}

		return nil, dokployRedact(providers.ProviderRedactError(providers.ProviderStatusError(status, message), apiKey), apiKey)
	}

	return payload, nil
}

func (e *DokployExecutor) normalizeBaseURL(value string) (string, error) {
	raw := strings.TrimSpace(value)
	if raw == "" {
		return "", contract.Errorf(contract.ErrCredentialInvalid, "The Dokploy Connection credential needs a baseUrl.")
	}
	parsed, err := url.Parse(raw)
	if err != nil || (parsed.Scheme != "http" && parsed.Scheme != "https") || parsed.Host == "" {
		return "", contract.Errorf(contract.ErrCredentialInvalid, "The Dokploy Connection baseUrl must be an HTTP or HTTPS URL.")
	}
	if parsed.User != nil {
		return "", contract.Errorf(contract.ErrCredentialInvalid, "The Dokploy Connection baseUrl must not include credentials.")
	}
	if !e.AllowPrivateNetwork && !providers.AllowPrivateNetwork() {
		if err := providers.CheckPublicProviderTarget(parsed.Hostname()); err != nil {
			return "", contract.Errorf(contract.ErrCredentialInvalid, "The Dokploy Connection baseUrl must be a public address.")
		}
	}
	parsed.RawQuery = ""
	parsed.Fragment = ""
	path := strings.TrimRight(parsed.Path, "/")
	if !strings.HasSuffix(path, "/api") {
		path += "/api"
	}
	parsed.Path = path

	return strings.TrimRight(parsed.String(), "/"), nil
}

func dokployOperationByID(actionID string) (DokployOperation, bool) {
	for _, operation := range dokployOperations {
		if operation.ActionID == actionID {
			return operation, true
		}
	}

	return DokployOperation{}, false
}

func dokployAppendQuery(query url.Values, field string, value any) {
	if value == nil {
		return
	}
	if items, ok := value.([]any); ok {
		for _, item := range items {
			dokployAppendQuery(query, field, item)
		}

		return
	}
	switch typed := value.(type) {
	case string:
		query.Add(field, typed)
	case bool:
		query.Add(field, strconv.FormatBool(typed))
	case float64:
		query.Add(field, strconv.FormatFloat(typed, 'f', -1, 64))
	case int:
		query.Add(field, strconv.Itoa(typed))
	case map[string]any:
		encoded, err := json.Marshal(typed)
		if err == nil {
			query.Add(field, string(encoded))
		}
	}
}

func dokployMessage(payload any) string {
	record, ok := payload.(map[string]any)
	if !ok {
		if text, ok := payload.(string); ok {
			return strings.TrimSpace(text)
		}

		return ""
	}
	for _, key := range []string{"message", "error"} {
		if text, ok := record[key].(string); ok && strings.TrimSpace(text) != "" {
			return text
		}
	}

	return ""
}

func dokployRedact(err error, secret string) error {
	redacted := providers.ProviderRedactError(err, secret)

	var runtimeError *contract.RuntimeError
	if !errors.As(redacted, &runtimeError) {
		return redacted
	}
	message := dokploySensitiveQuery.ReplaceAllString(runtimeError.Message, "${1}[redacted]")
	copyError := *runtimeError
	copyError.Message = message

	return &copyError
}
