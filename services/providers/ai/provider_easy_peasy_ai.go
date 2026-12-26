package ai

import (
	"context"
	"encoding/json"
	"net/http"
	"net/url"
	"strings"

	"app/services/contract"
	"app/services/providers"
)

const easyPeasyAIAPIBaseURL = "https://easy-peasy.ai/api"

type easyPeasyAIExecutor struct {
	client  *http.Client
	baseURL string
}

func NewEasyPeasyAIExecutor() *easyPeasyAIExecutor {
	return &easyPeasyAIExecutor{client: http.DefaultClient, baseURL: easyPeasyAIAPIBaseURL}
}

func (e *easyPeasyAIExecutor) Execute(ctx context.Context, req contract.ExecuteRequest) (any, error) {
	auth, err := providers.ResolveAPIKey(req.Credentials, "Easy-Peasy.AI", providers.APIKeyHeader("x-api-key", ""))
	if err != nil {
		return nil, err
	}

	var method, path string
	var query url.Values
	var body any
	switch req.ActionID {
	case "easy_peasy_ai.generate_text":
		if _, err := providers.ProviderInputString(req.Input, "preset"); err != nil {
			return nil, err
		}
		if _, err := providers.ProviderInputString(req.Input, "keywords"); err != nil {
			return nil, err
		}
		payload := make(map[string]any, len(req.Input)+3)
		for key, value := range req.Input {
			payload[key] = value
		}
		if _, ok := payload["outputs"]; !ok {
			payload["outputs"] = 1
		}
		if _, ok := payload["language"]; !ok {
			payload["language"] = "English"
		}
		if _, ok := payload["shouldUseGPT4"]; !ok {
			payload["shouldUseGPT4"] = false
		}
		method, path, body = http.MethodPost, "/generate", payload
	case "easy_peasy_ai.get_preset":
		slug, err := providers.ProviderInputString(req.Input, "slug")
		if err != nil {
			return nil, err
		}
		if slug == "." || slug == ".." {
			return nil, contract.Errorf(contract.ErrInvalidInput, "slug must identify a preset.")
		}
		path = "/presets/" + providers.JSEncode(slug)
	case "easy_peasy_ai.list_presets":
		path = "/presets"
		if category := providers.ProviderOptionalString(req.Input, "category"); category != "" {
			query = url.Values{"category": {category}}
		}
	default:
		return nil, contract.Errorf(contract.ErrActionNotFound, "Unknown Easy-Peasy.AI action %q.", req.ActionID)
	}

	endpoint := e.baseURL + path
	if len(query) > 0 {
		endpoint += "?" + query.Encode()
	}
	raw, status, err := providers.DoProviderCall(ctx, e.client, providers.ProviderCall{
		Method:  method,
		URL:     endpoint,
		Body:    body,
		Headers: map[string]string{auth.HeaderName: auth.HeaderValue},
	})
	if err != nil {
		return nil, providers.ProviderRedactError(err, auth.HeaderValue)
	}
	if status < 200 || status >= 300 {
		message := providers.ProviderJSONErrorMessage(raw, "error", "message")
		if message == "" {
			message = strings.TrimSpace(string(raw))
		}
		return nil, providers.ProviderRedactError(providers.ProviderStatusError(status, message), auth.HeaderValue)
	}
	payload, err := providers.ProviderJSONValue(raw)
	if err != nil {
		return nil, contract.Errorf(contract.ErrProviderRequest, "Easy-Peasy.AI returned invalid JSON.")
	}
	if req.ActionID == "easy_peasy_ai.generate_text" {
		outputs, ok := payload.([]any)
		if !ok {
			return nil, contract.Errorf(contract.ErrProviderRequest, "Easy-Peasy.AI generated outputs must be an array.")
		}

		return map[string]any{"outputs": outputs}, nil
	}
	if _, ok := payload.(map[string]any); !ok {
		return nil, contract.Errorf(contract.ErrProviderRequest, "Easy-Peasy.AI preset response is invalid.")
	}

	return payload, nil
}

type easyPeasyAIProxy struct {
	forward *providers.HTTPProxyExecutor
	baseURL string
}

func NewEasyPeasyAIProxy() *easyPeasyAIProxy {
	return &easyPeasyAIProxy{
		forward: &providers.HTTPProxyExecutor{MaxResponseBytes: contract.DefaultProxyMaxResponseBytes},
		baseURL: easyPeasyAIAPIBaseURL,
	}
}

func (p *easyPeasyAIProxy) Proxy(ctx context.Context, req contract.ProxyRequest) (*contract.ProxyResponse, error) {
	var credential providers.HttpProxyCredential
	if err := json.Unmarshal([]byte(req.Credentials), &credential); err != nil || strings.TrimSpace(credential.APIKey) == "" {
		return nil, contract.Errorf(contract.ErrCredentialInvalid, "The Easy-Peasy.AI Connection credential must be JSON with an apiKey.")
	}
	forward := *p.forward
	forward.Authorize = func(apiKey string) (string, string) { return "x-api-key", apiKey }
	raw, _ := json.Marshal(map[string]string{"baseUrl": p.baseURL, "apiKey": credential.APIKey})
	req.Credentials = string(raw)

	response, err := forward.Proxy(ctx, req)
	if err != nil {
		return nil, providers.ProviderRedactError(err, credential.APIKey)
	}
	response.Body = []byte(providers.ProviderRedactKey(string(response.Body), credential.APIKey))

	return response, nil
}
