package ai

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"strings"

	"app/services/contract"
	"app/services/credentials"
	"app/services/providers"
)

const apipieAiBaseURL = "https://apipie.ai/v1"

// apipieAiExecutor implements the APIpie AI model, chat completion and
// embedding actions.
type apipieAiExecutor struct {
	client  *http.Client
	baseURL string
}

func NewApipieAiExecutor() *apipieAiExecutor {
	return &apipieAiExecutor{client: http.DefaultClient, baseURL: apipieAiBaseURL}
}

func (e *apipieAiExecutor) Execute(ctx context.Context, req contract.ExecuteRequest) (any, error) {
	auth, secret, err := providers.ResolveAPIKeySecret(req.Credentials, "APIpie AI", providers.APIKeyHeader("Authorization", "Bearer "))
	if err != nil {
		return nil, err
	}

	switch req.ActionID {
	case "apipie_ai.list_models":
		return e.request(ctx, auth, secret, http.MethodGet, "/models", nil)
	case "apipie_ai.list_detailed_models":
		return e.request(ctx, auth, secret, http.MethodGet, "/models/details", nil)
	case "apipie_ai.create_chat_completion":
		if stream, ok := req.Input["stream"].(bool); ok && stream {
			return nil, contract.Errorf(contract.ErrInvalidInput, "stream=true is not supported by connector actions")
		}

		return e.request(ctx, auth, secret, http.MethodPost, "/chat/completions", apipieAiBody(req.Input))
	case "apipie_ai.create_embedding":
		return e.request(ctx, auth, secret, http.MethodPost, "/embeddings", apipieAiBody(req.Input))
	default:
		return nil, contract.Errorf(contract.ErrActionNotFound, "Action %s is not supported.", req.ActionID)
	}
}

func apipieAiBody(input map[string]any) map[string]any {
	body := make(map[string]any, len(input))
	for name, value := range input {
		body[name] = value
	}

	return body
}

func (e *apipieAiExecutor) request(
	ctx context.Context,
	auth providers.APIKeyAuth,
	secret string,
	method, path string,
	body map[string]any,
) (any, error) {
	call := providers.ProviderCall{
		Method: method,
		URL:    strings.TrimRight(e.baseURL, "/") + path,
		Headers: map[string]string{
			auth.HeaderName: auth.HeaderValue,
			"content-type":  "application/json",
		},
	}
	if body != nil {
		call.Body = body
	}

	raw, status, err := providers.DoProviderCall(ctx, e.client, call)
	if err != nil {
		return nil, providers.ProviderRedactError(err, secret)
	}
	if status < 200 || status >= 300 {
		message := providers.ProviderRedactKey(apipieAiErrorMessage(raw, status), secret)
		return nil, apipieAiStatusError(status, message)
	}

	payload, err := providers.ProviderJSONValue(raw)
	if err != nil {
		return nil, contract.Errorf(contract.ErrProviderRequest, "APIpie AI returned malformed JSON.")
	}

	return payload, nil
}

func apipieAiErrorMessage(raw []byte, status int) string {
	payload, err := providers.ProviderJSONValue(raw)
	if err == nil {
		if record, ok := payload.(map[string]any); ok {
			if nested, ok := record["error"].(map[string]any); ok {
				if message, ok := nested["message"].(string); ok && message != "" {
					return message
				}
			}
			if message, ok := record["error"].(string); ok && message != "" {
				return message
			}
			if message, ok := record["message"].(string); ok && message != "" {
				return message
			}
		}
	}
	if text := strings.TrimSpace(string(raw)); text != "" {
		return text
	}

	return fmt.Sprintf("apipie_ai request failed with %d", status)
}

func apipieAiStatusError(status int, message string) error {
	if status == http.StatusBadRequest || status == http.StatusUnprocessableEntity {
		return contract.Errorf(contract.ErrInvalidInput, "%s", message)
	}

	return providers.ProviderStatusError(status, message)
}

// ApipieAiIdentitySpec declares APIpie AI's identity query; the models
// endpoint proves the key without exposing an account id.
var ApipieAiIdentitySpec = credentials.IdentitySpec{
	Label:                "APIpie AI",
	Path:                 "/models",
	Injection:            providers.APIKeyHeader("Authorization", "Bearer "),
	ErrorMessage:         apipieAiIdentityErrorMessage,
	AllowMissingIdentity: true,
	InvalidResponse:      "APIpie AI returned invalid JSON.",
}

// QueryIdentity validates the API key against the model list.
func (e *apipieAiExecutor) QueryIdentity(ctx context.Context, credential string) (string, error) {
	return providers.NewIdentityRunner(e.client, e.baseURL, ApipieAiIdentitySpec).QueryIdentity(ctx, credential)
}

func apipieAiIdentityErrorMessage(raw []byte) string {
	return apipieAiErrorMessage(raw, http.StatusOK)
}

// apipieAiProxy forwards caller requests to the APIpie AI API with the stored
// bearer credential.
type apipieAiProxy struct {
	forward *providers.HTTPProxyExecutor
	baseURL string
}

func NewApipieAiProxy() *apipieAiProxy {
	return &apipieAiProxy{
		forward: &providers.HTTPProxyExecutor{
			MaxResponseBytes: contract.DefaultProxyMaxResponseBytes,
			Authorize: func(apiKey string) (string, string) {
				return "authorization", "Bearer " + apiKey
			},
			Headers: func(string) map[string]string {
				return map[string]string{"user-agent": providers.ProviderUserAgent}
			},
		},
		baseURL: apipieAiBaseURL,
	}
}

func (p *apipieAiProxy) Proxy(ctx context.Context, req contract.ProxyRequest) (*contract.ProxyResponse, error) {
	auth, _, err := providers.ResolveAPIKeySecret(req.Credentials, "APIpie AI", providers.APIKeyHeader("Authorization", "Bearer "))
	if err != nil {
		return nil, err
	}
	forwarded, err := json.Marshal(map[string]string{
		"baseUrl": p.baseURL,
		"apiKey":  strings.TrimPrefix(auth.HeaderValue, "Bearer "),
	})
	if err != nil {
		return nil, contract.Errorf(contract.ErrCredentialInvalid, "The APIpie AI Connection credential is invalid.")
	}
	req.Credentials = string(forwarded)

	return p.forward.Proxy(ctx, req)
}
