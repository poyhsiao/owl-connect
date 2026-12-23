package marketing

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

const benchmarkoneBaseURL = "https://api.hatchbuck.com/api/v1"

var benchmarkoneSettingPaths = map[string]string{
	"benchmarkone.list_contact_statuses":     "/settings/contactStatus",
	"benchmarkone.list_contact_sources":      "/settings/source",
	"benchmarkone.list_contact_temperatures": "/settings/temperature",
}

// benchmarkoneExecutor implements the BenchmarkONE contact and settings
// actions.
type benchmarkoneExecutor struct {
	client  *http.Client
	baseURL string
}

func NewBenchmarkoneExecutor() *benchmarkoneExecutor {
	return &benchmarkoneExecutor{client: http.DefaultClient, baseURL: benchmarkoneBaseURL}
}

func (e *benchmarkoneExecutor) Execute(ctx context.Context, req contract.ExecuteRequest) (any, error) {
	switch req.ActionID {
	case "benchmarkone.search_contacts", "benchmarkone.create_contact", "benchmarkone.update_contact",
		"benchmarkone.list_contact_statuses", "benchmarkone.list_contact_sources",
		"benchmarkone.list_contact_temperatures":
	default:
		return nil, contract.Errorf(contract.ErrActionNotFound, "Action %s is not supported.", req.ActionID)
	}

	auth, secret, err := providers.ResolveAPIKeySecret(req.Credentials, "BenchmarkONE", providers.APIKeyQuery("api_key"))
	if err != nil {
		return nil, err
	}

	method := http.MethodGet
	path := benchmarkoneSettingPaths[req.ActionID]
	var body any
	switch req.ActionID {
	case "benchmarkone.search_contacts":
		method = http.MethodPost
		path = "/contact/search"
		body, err = benchmarkoneSearchBody(req.Input)
		if err != nil {
			return nil, err
		}
	case "benchmarkone.create_contact":
		method = http.MethodPost
		path = "/contact"
		body, err = benchmarkoneContactInput(req.Input)
		if err != nil {
			return nil, err
		}
	case "benchmarkone.update_contact":
		method = http.MethodPut
		path = "/contact"
		contactID, err := providers.ProviderInputString(req.Input, "contactId")
		if err != nil {
			return nil, err
		}
		contact, err := benchmarkoneContactInput(req.Input)
		if err != nil {
			return nil, err
		}
		merged := make(map[string]any, len(contact)+1)
		for name, value := range contact {
			merged[name] = value
		}
		merged["contactId"] = contactID
		body = merged
	}

	target := strings.TrimRight(e.baseURL, "/") + path
	query := url.Values{}
	query.Set(auth.QueryName, auth.QueryValue)
	target += "?" + query.Encode()

	raw, status, err := providers.DoProviderCall(ctx, e.client, providers.ProviderCall{
		Method: method,
		URL:    target,
		Body:   body,
	})
	if err != nil {
		return nil, providers.ProviderRedactError(err, secret)
	}

	payload, parseErr := providers.ProviderJSONValue(raw)
	if status < 200 || status >= 300 {
		return nil, benchmarkoneStatusError(status, providers.ProviderRedactKey(benchmarkoneErrorMessage(payload), secret))
	}
	if parseErr != nil {
		return nil, parseErr
	}

	switch req.ActionID {
	case "benchmarkone.search_contacts":
		contacts, err := benchmarkoneObjectArray(payload, "BenchmarkONE contact search response")
		if err != nil {
			return nil, err
		}

		return map[string]any{"contacts": contacts}, nil
	case "benchmarkone.create_contact", "benchmarkone.update_contact":
		contact, ok := payload.(map[string]any)
		if !ok {
			return nil, contract.Errorf(contract.ErrProviderRequest, "BenchmarkONE contact response must be an object.")
		}

		return map[string]any{"contact": contact}, nil
	default:
		values, err := benchmarkoneObjectArray(payload, "BenchmarkONE settings response")
		if err != nil {
			return nil, err
		}

		return map[string]any{"values": values}, nil
	}
}

func benchmarkoneSearchBody(input map[string]any) (map[string]any, error) {
	body := map[string]any{}
	for _, name := range []string{"contactId", "firstName", "lastName"} {
		if value := strings.TrimSpace(providers.ProviderOptionalString(input, name)); value != "" {
			body[name] = value
		}
	}
	emails := []any{}
	for _, address := range benchmarkoneStringArray(input["emailAddresses"]) {
		if trimmed := strings.TrimSpace(address); trimmed != "" {
			emails = append(emails, map[string]any{"address": trimmed})
		}
	}
	body["emails"] = emails
	if len(body) == 1 && len(emails) == 0 {
		return nil, contract.Errorf(contract.ErrInvalidInput, "at least one contact search field is required.")
	}

	return body, nil
}

func benchmarkoneContactInput(input map[string]any) (map[string]any, error) {
	contact, ok := input["contact"].(map[string]any)
	if !ok {
		return nil, contract.Errorf(contract.ErrInvalidInput, "contact must be an object.")
	}

	return contact, nil
}

func benchmarkoneStringArray(value any) []string {
	switch items := value.(type) {
	case []any:
		out := make([]string, 0, len(items))
		for _, item := range items {
			if text, ok := item.(string); ok {
				out = append(out, text)
			}
		}
		return out
	case []string:
		return items
	default:
		return nil
	}
}

func benchmarkoneObjectArray(value any, label string) ([]any, error) {
	items, ok := value.([]any)
	if !ok {
		return []any{}, nil
	}
	for _, item := range items {
		if _, ok := item.(map[string]any); !ok {
			return nil, contract.Errorf(contract.ErrProviderRequest, "%s must be an array of objects.", label)
		}
	}

	return items, nil
}

func benchmarkoneErrorMessage(payload any) string {
	record, _ := payload.(map[string]any)
	for _, name := range []string{"Message", "message", "error"} {
		if text, ok := record[name].(string); ok && strings.TrimSpace(text) != "" {
			return strings.TrimSpace(text)
		}
	}

	return ""
}

func benchmarkoneStatusError(status int, message string) error {
	if strings.TrimSpace(message) == "" {
		message = "BenchmarkONE request failed with status " + strconv.Itoa(status)
	}
	if status >= 400 && status < 500 && status != http.StatusTooManyRequests &&
		status != http.StatusUnauthorized && status != http.StatusForbidden {
		return contract.Errorf(contract.ErrInvalidInput, "%s", message)
	}

	return providers.ProviderStatusError(status, message)
}

// benchmarkoneProxy forwards caller requests to the BenchmarkONE API with the
// connection's API key as the api_key query parameter.
type benchmarkoneProxy struct {
	forward *providers.HTTPProxyExecutor
}

func NewBenchmarkoneProxy() *benchmarkoneProxy {
	return &benchmarkoneProxy{forward: &providers.HTTPProxyExecutor{
		MaxResponseBytes: contract.DefaultProxyMaxResponseBytes,
		Headers: func(string) map[string]string {
			return map[string]string{"accept": "application/json"}
		},
	}}
}

func (p *benchmarkoneProxy) Proxy(ctx context.Context, req contract.ProxyRequest) (*contract.ProxyResponse, error) {
	apiKey, err := providers.ParseAPIKeyCredential(req.Credentials, "BenchmarkONE")
	if err != nil {
		return nil, err
	}
	query := url.Values{}
	for name, values := range req.Query {
		for _, value := range values {
			query.Add(name, value)
		}
	}
	query.Set("api_key", apiKey)
	req.Query = query
	forwarded, err := json.Marshal(map[string]string{"baseUrl": benchmarkoneBaseURL})
	if err != nil {
		return nil, contract.Errorf(contract.ErrCredentialInvalid, "The BenchmarkONE Connection credential is invalid.")
	}
	req.Credentials = string(forwarded)

	response, err := p.forward.Proxy(ctx, req)
	if err != nil {
		return nil, providers.ProviderRedactError(err, apiKey)
	}

	return response, nil
}
