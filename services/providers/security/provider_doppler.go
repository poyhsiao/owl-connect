package security

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/url"
	"strconv"
	"strings"

	"app/services/contract"
	"app/services/providers"
)

const dopplerBaseURL = "https://api.doppler.com"

// DopplerExecutor implements Doppler's v3 secrets, projects, configs, tokens,
// integrations and change-request actions.
type DopplerExecutor struct {
	Client  *http.Client
	BaseURL string
}

func NewDopplerExecutor() *DopplerExecutor { return &DopplerExecutor{} }

// DopplerOperations returns the upstream action descriptors.
func DopplerOperations() []dopplerOperation {
	return append([]dopplerOperation(nil), dopplerOperations...)
}

func (e *DopplerExecutor) baseURL() string {
	if e.BaseURL != "" {
		return e.BaseURL
	}

	return dopplerBaseURL
}

func (e *DopplerExecutor) client() *http.Client {
	if e.Client != nil {
		return e.Client
	}

	return http.DefaultClient
}

func (e *DopplerExecutor) Execute(ctx context.Context, req contract.ExecuteRequest) (any, error) {
	operation, ok := dopplerOperationByID(req.ActionID)
	if !ok {
		return nil, contract.Errorf(contract.ErrActionNotFound, "Action %s is not supported.", req.ActionID)
	}

	auth, secret, err := providers.ResolveAPIKeySecret(req.Credentials, "Doppler", providers.APIKeyHeader("Authorization", "Bearer "))
	if err != nil {
		return nil, err
	}
	for _, field := range operation.required {
		value, exists := req.Input[field]
		if !exists || value == nil {
			return nil, contract.Errorf(contract.ErrInvalidInput, "%s is required for %s.", field, req.ActionID)
		}
		if text, ok := value.(string); ok && strings.TrimSpace(text) == "" {
			return nil, contract.Errorf(contract.ErrInvalidInput, "%s must not be empty.", field)
		}
	}
	if operation.name == "delete_service_token" {
		slug := providers.ProviderOptionalString(req.Input, "slug")
		token := providers.ProviderOptionalString(req.Input, "token")
		if slug == "" && token == "" {
			return nil, contract.Errorf(contract.ErrInvalidInput, "slug or token is required.")
		}
	}

	path := operation.path
	for _, field := range dopplerPathFields(operation.path) {
		value, err := providers.ProviderInputString(req.Input, field)
		if err != nil {
			return nil, err
		}
		path = strings.ReplaceAll(path, "{"+field+"}", providers.JSEncode(value))
	}
	endpoint := e.baseURL() + path
	query := url.Values{}
	for _, field := range operation.query {
		dopplerAppendQuery(query, field, req.Input[field])
	}
	if encoded := query.Encode(); encoded != "" {
		endpoint += "?" + encoded
	}
	var body any
	if len(operation.body) > 0 {
		payload := map[string]any{}
		for _, field := range operation.body {
			if value, exists := req.Input[field]; exists && value != nil {
				payload[field] = value
			}
		}
		if len(payload) > 0 {
			body = payload
		}
	}

	raw, status, err := providers.DoProviderCall(ctx, e.client(), providers.ProviderCall{
		Method: operation.method, URL: endpoint, Body: body,
		Headers: map[string]string{auth.HeaderName: auth.HeaderValue},
	})
	if err != nil {
		return nil, providers.ProviderRedactError(err, secret)
	}
	payload, err := providers.ProviderJSONValue(raw)
	if err != nil {
		return nil, providers.ProviderRedactError(err, secret)
	}
	if status < 200 || status >= 300 {
		message := dopplerErrorMessage(payload)
		if message == "" {
			message = fmt.Sprintf("Doppler request failed with HTTP %d", status)
		}

		return nil, providers.ProviderRedactError(providers.ProviderStatusError(status, message), secret)
	}

	return payload, nil
}

func dopplerOperationByID(actionID string) (dopplerOperation, bool) {
	if !strings.HasPrefix(actionID, "doppler.") {
		return dopplerOperation{}, false
	}
	name := strings.TrimPrefix(actionID, "doppler.")
	for _, operation := range dopplerOperations {
		if operation.name == name {
			return operation, true
		}
	}

	return dopplerOperation{}, false
}

func dopplerPathFields(path string) []string {
	var fields []string
	for {
		start := strings.Index(path, "{")
		if start < 0 {
			return fields
		}
		end := strings.Index(path[start:], "}")
		if end < 0 {
			return fields
		}
		fields = append(fields, path[start+1:start+end])
		path = path[start+end+1:]
	}
}

func dopplerAppendQuery(query url.Values, field string, value any) {
	if value == nil {
		return
	}
	if items, ok := value.([]any); ok {
		for _, item := range items {
			dopplerAppendQuery(query, field, item)
		}

		return
	}
	target := field
	switch field {
	case "perPage":
		target = "per_page"
	case "dynamicSecretsTtlSec":
		target = "dynamic_secrets_ttl_sec"
	case "includeManagedSecrets":
		target = "include_managed_secrets"
	case "includeDynamicSecrets":
		target = "include_dynamic_secrets"
	case "nameTransformer":
		target = "name_transformer"
	case "deleteFromTarget":
		target = "delete_from_target"
	}
	switch typed := value.(type) {
	case string:
		query.Add(target, typed)
	case bool:
		query.Add(target, strconv.FormatBool(typed))
	case float64:
		query.Add(target, strconv.FormatFloat(typed, 'f', -1, 64))
	case int:
		query.Add(target, strconv.Itoa(typed))
	case map[string]any:
		encoded, err := json.Marshal(typed)
		if err == nil {
			query.Add(target, string(encoded))
		}
	}
}

func dopplerErrorMessage(payload any) string {
	switch value := payload.(type) {
	case string:
		return strings.TrimSpace(value)
	case map[string]any:
		for _, key := range []string{"message", "error", "error_message"} {
			if text, ok := value[key].(string); ok && strings.TrimSpace(text) != "" {
				return text
			}
		}
		if messages, ok := value["messages"].([]any); ok {
			for _, item := range messages {
				if text, ok := item.(string); ok && strings.TrimSpace(text) != "" {
					return text
				}
			}
		}
	}

	return ""
}
