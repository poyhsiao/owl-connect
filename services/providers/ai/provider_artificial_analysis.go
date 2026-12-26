package ai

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

const artificialAnalysisBaseURL = "https://artificialanalysis.ai/api/v2"

// artificialAnalysisEndpoint is one reference endpoint: its path, the input
// fields forwarded as query parameters, and whether the path needs a slug.
type artificialAnalysisEndpoint struct {
	path   string
	params []string
	slug   bool
}

var artificialAnalysisEndpoints = map[string]artificialAnalysisEndpoint{
	"list_free_models":          {path: "/language/models/free", params: []string{"page"}},
	"list_models":               {path: "/language/models", params: []string{"page", "prompt_type"}},
	"get_model":                 {path: "/language/models/{slug}", params: []string{"prompt_type"}, slug: true},
	"get_model_performance":     {path: "/language/models/{slug}/performance", params: []string{"window", "interval", "prompt_type"}, slug: true},
	"list_providers":            {path: "/language/providers", params: []string{"page"}},
	"get_provider":              {path: "/language/providers/{slug}", params: []string{"prompt_type"}, slug: true},
	"get_provider_performance":  {path: "/language/providers/{slug}/performance", params: []string{"window", "interval", "prompt_type"}, slug: true},
	"get_provider_measurements": {path: "/language/providers/{slug}/measurements", params: []string{"prompt_type", "start_date"}, slug: true},
}

// artificialAnalysisExecutor implements the Artificial Analysis benchmark reads.
type artificialAnalysisExecutor struct {
	client  *http.Client
	baseURL string
}

func NewArtificialAnalysisExecutor() *artificialAnalysisExecutor {
	return &artificialAnalysisExecutor{client: http.DefaultClient, baseURL: artificialAnalysisBaseURL}
}

func (e *artificialAnalysisExecutor) Execute(ctx context.Context, req contract.ExecuteRequest) (any, error) {
	name := strings.TrimPrefix(req.ActionID, "artificial_analysis.")
	endpoint, ok := artificialAnalysisEndpoints[name]
	if !ok || name == req.ActionID {
		return nil, contract.Errorf(contract.ErrActionNotFound, "Action %s is not supported.", req.ActionID)
	}

	auth, secret, err := providers.ResolveAPIKeySecret(req.Credentials, "Artificial Analysis", providers.APIKeyHeader("x-api-key", ""))
	if err != nil {
		return nil, err
	}

	target := strings.TrimRight(e.baseURL, "/") + endpoint.path
	if endpoint.slug {
		slug, err := providers.ProviderInputString(req.Input, "slug")
		if err != nil {
			return nil, err
		}
		slug = strings.TrimSpace(slug)
		if slug == "." || slug == ".." {
			return nil, contract.Errorf(contract.ErrInvalidInput, "slug must not be %q.", slug)
		}
		target = strings.ReplaceAll(target, "{slug}", providers.JSEncode(slug))
	}
	query := url.Values{}
	for _, name := range endpoint.params {
		if value, ok := req.Input[name]; ok && value != nil {
			query.Set(name, providers.ProviderStringValue(value))
		}
	}
	if len(query) > 0 {
		target += "?" + query.Encode()
	}

	raw, status, err := providers.DoProviderCall(ctx, e.client, providers.ProviderCall{
		Method:  http.MethodGet,
		URL:     target,
		Headers: map[string]string{auth.HeaderName: auth.HeaderValue, "accept": "application/json"},
	})
	if err != nil {
		return nil, providers.ProviderRedactError(err, secret)
	}

	payload, parseErr := providers.ProviderJSONValue(raw)
	if status < 200 || status >= 300 {
		message := artificialAnalysisErrorMessage(payload, status)
		return nil, providers.ProviderStatusError(status, providers.ProviderRedactKey(message, secret))
	}
	if parseErr != nil {
		return nil, parseErr
	}
	record, ok := payload.(map[string]any)
	if !ok {
		return nil, contract.Errorf(contract.ErrProviderRequest, "Artificial Analysis returned a non-object JSON response.")
	}

	return record, nil
}

func artificialAnalysisErrorMessage(payload any, status int) string {
	if record, ok := payload.(map[string]any); ok {
		if text, ok := record["error"].(string); ok && strings.TrimSpace(text) != "" {
			return fmt.Sprintf("Artificial Analysis request failed (%d): %s", status, strings.TrimSpace(text))
		}
	}

	return fmt.Sprintf("Artificial Analysis request failed (%d)", status)
}

// artificialAnalysisProxy forwards caller requests to the Artificial Analysis
// API with the stored key.
type artificialAnalysisProxy struct {
	forward *providers.HTTPProxyExecutor
	baseURL string
}

func NewArtificialAnalysisProxy() *artificialAnalysisProxy {
	return &artificialAnalysisProxy{
		forward: &providers.HTTPProxyExecutor{
			MaxResponseBytes: contract.DefaultProxyMaxResponseBytes,
			Authorize:        func(apiKey string) (string, string) { return "x-api-key", apiKey },
			Headers: func(string) map[string]string {
				return map[string]string{"accept": "application/json"}
			},
		},
		baseURL: artificialAnalysisBaseURL,
	}
}

func (p *artificialAnalysisProxy) Proxy(ctx context.Context, req contract.ProxyRequest) (*contract.ProxyResponse, error) {
	auth, _, err := providers.ResolveAPIKeySecret(req.Credentials, "Artificial Analysis", providers.APIKeyHeader("x-api-key", ""))
	if err != nil {
		return nil, err
	}
	forwarded, err := json.Marshal(map[string]string{"baseUrl": p.baseURL, "apiKey": auth.HeaderValue})
	if err != nil {
		return nil, contract.Errorf(contract.ErrCredentialInvalid, "The Artificial Analysis Connection credential is invalid.")
	}
	req.Credentials = string(forwarded)

	return p.forward.Proxy(ctx, req)
}
