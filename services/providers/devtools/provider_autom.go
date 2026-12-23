package devtools

import (
	"context"
	"encoding/json"
	"net/http"
	"net/url"
	"strings"

	"app/services/contract"
	"app/services/providers"
)

const (
	automBaseURL   = "https://api.autom.dev"
	automUsagePath = "/v1/usage"
)

// automExecutor implements the Autom usage and Google finder actions.
type automExecutor struct {
	client  *http.Client
	baseURL string
}

func NewAutomExecutor() *automExecutor {
	return &automExecutor{client: http.DefaultClient, baseURL: automBaseURL}
}

func (e *automExecutor) Execute(ctx context.Context, req contract.ExecuteRequest) (any, error) {
	switch req.ActionID {
	case "autom.get_usage", "autom.find_google_countries", "autom.find_google_languages", "autom.find_google_locations":
	default:
		return nil, contract.Errorf(contract.ErrActionNotFound, "Action %s is not supported.", req.ActionID)
	}

	auth, err := providers.ResolveAPIKey(req.Credentials, "Autom", providers.APIKeyHeader("x-api-key", ""))
	if err != nil {
		return nil, err
	}

	if req.ActionID == "autom.get_usage" {
		payload, err := e.request(ctx, auth, automUsagePath, nil)
		if err != nil {
			return nil, err
		}
		record, ok := payload.(map[string]any)
		if !ok {
			return nil, contract.Errorf(contract.ErrProviderRequest, "invalid Autom get_usage response")
		}
		return record, nil
	}

	query, err := providers.ProviderInputString(req.Input, "query")
	if err != nil {
		return nil, err
	}
	path := map[string]string{
		"autom.find_google_countries": "/v1/finder/google-countries",
		"autom.find_google_languages": "/v1/finder/google-languages",
		"autom.find_google_locations": "/v1/finder/google-locations",
	}[req.ActionID]
	payload, err := e.request(ctx, auth, path, url.Values{"query": {query}})
	if err != nil {
		return nil, err
	}
	items, ok := payload.([]any)
	if !ok {
		return nil, contract.Errorf(contract.ErrProviderRequest, "invalid Autom %s response: expected array", strings.TrimPrefix(req.ActionID, "autom."))
	}
	key := map[string]string{
		"autom.find_google_countries": "countries",
		"autom.find_google_languages": "languages",
		"autom.find_google_locations": "locations",
	}[req.ActionID]

	return map[string]any{key: items}, nil
}

func (e *automExecutor) request(ctx context.Context, auth providers.APIKeyAuth, path string, query url.Values) (any, error) {
	target := strings.TrimRight(e.baseURL, "/") + path
	if len(query) > 0 {
		target += "?" + query.Encode()
	}
	raw, status, err := providers.DoProviderCall(ctx, e.client, providers.ProviderCall{
		Method:  http.MethodGet,
		URL:     target,
		Headers: map[string]string{auth.HeaderName: auth.HeaderValue},
	})
	if err != nil {
		return nil, providers.ProviderRedactError(err, auth.HeaderValue)
	}

	payload := automPayload(raw)
	if status < 200 || status >= 300 {
		return nil, providers.ProviderStatusError(status, providers.ProviderRedactKey(automErrorMessage(payload, status), auth.HeaderValue))
	}

	return payload, nil
}

func automPayload(raw []byte) any {
	if len(raw) == 0 {
		return nil
	}
	var value any
	if err := json.Unmarshal(raw, &value); err != nil {
		return string(raw)
	}

	return value
}

func automErrorMessage(payload any, status int) string {
	if text, ok := payload.(string); ok && strings.TrimSpace(text) != "" {
		return text
	}
	if record, ok := payload.(map[string]any); ok {
		for _, key := range []string{"error", "message"} {
			if text, ok := record[key].(string); ok && text != "" {
				return text
			}
		}
	}

	return "Autom request failed with HTTP " + http.StatusText(status) + "."
}

// automProxy forwards caller requests to the Autom API with the connection's
// x-api-key header.
type automProxy struct{}

func NewAutomProxy() *automProxy {
	return &automProxy{}
}

func (p *automProxy) Proxy(ctx context.Context, req contract.ProxyRequest) (*contract.ProxyResponse, error) {
	apiKey, err := providers.ParseAPIKeyCredential(req.Credentials, "Autom")
	if err != nil {
		return nil, err
	}
	forwarded, err := json.Marshal(map[string]string{"baseUrl": automBaseURL, "apiKey": apiKey})
	if err != nil {
		return nil, contract.Errorf(contract.ErrCredentialInvalid, "The Autom Connection credential is invalid.")
	}
	req.Credentials = string(forwarded)
	forward := &providers.HTTPProxyExecutor{
		MaxResponseBytes: contract.DefaultProxyMaxResponseBytes,
		Headers: func(apiKey string) map[string]string {
			return map[string]string{"x-api-key": apiKey}
		},
	}

	return forward.Proxy(ctx, req)
}
