package ai

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/url"
	"strconv"
	"strings"

	"app/services/contract"
	"app/services/credentials"
	"app/services/providers"
)

const apiframeBaseURL = "https://api.apiframe.ai"

var apiframeActionPathByName = map[string]string{
	"list_models":    "/v2/models",
	"generate_image": "/v2/images/generate",
	"generate_video": "/v2/videos/generate",
	"generate_music": "/v2/music/generate",
	"get_job":        "/v2/jobs",
	"list_jobs":      "/v2/jobs",
}

// apiframeExecutor implements the Apiframe media generation and job actions.
type apiframeExecutor struct {
	client  *http.Client
	baseURL string
}

func NewApiframeExecutor() *apiframeExecutor {
	return &apiframeExecutor{client: http.DefaultClient, baseURL: apiframeBaseURL}
}

func (e *apiframeExecutor) Execute(ctx context.Context, req contract.ExecuteRequest) (any, error) {
	auth, secret, err := providers.ResolveAPIKeySecret(req.Credentials, "Apiframe", providers.APIKeyHeader("X-API-Key", ""))
	if err != nil {
		return nil, err
	}

	name := strings.TrimPrefix(req.ActionID, "apiframe.")
	path, ok := apiframeActionPathByName[name]
	if name == req.ActionID || !ok {
		return nil, contract.Errorf(contract.ErrActionNotFound, "Action %s is not supported.", req.ActionID)
	}

	if strings.HasPrefix(name, "generate_") {
		return e.generate(ctx, auth, secret, path, req.Input)
	}

	target := path
	query := url.Values{}
	switch name {
	case "get_job":
		id, err := providers.ProviderInputString(req.Input, "id")
		if err != nil {
			return nil, err
		}
		target += "/" + url.PathEscape(id)
	case "list_models":
		apiframeSetQuery(query, "modality", providers.ProviderOptionalString(req.Input, "modality"))
	default:
		apiframeSetQuery(query, "status", providers.ProviderOptionalString(req.Input, "status"))
		apiframeSetQuery(query, "model", providers.ProviderOptionalString(req.Input, "model"))
		if limit, ok, err := providers.ProviderOptionalInt(req.Input, "limit"); err != nil {
			return nil, err
		} else if ok {
			query.Set("limit", strconv.Itoa(limit))
		}
		apiframeSetQuery(query, "cursor", providers.ProviderOptionalString(req.Input, "cursor"))
		apiframeSetQuery(query, "scope", providers.ProviderOptionalString(req.Input, "scope"))
		apiframeSetQuery(query, "search", providers.ProviderOptionalString(req.Input, "search"))
		if includeModels, ok := req.Input["includeModels"].(bool); ok {
			query.Set("include_models", strconv.FormatBool(includeModels))
		}
	}

	return e.request(ctx, auth, secret, http.MethodGet, target, query, nil, nil)
}

func (e *apiframeExecutor) generate(ctx context.Context, auth providers.APIKeyAuth, secret, path string, input map[string]any) (any, error) {
	body, _ := input["body"].(map[string]any)
	if body == nil {
		body = map[string]any{}
	}
	headers := map[string]string{}
	if key := providers.ProviderOptionalString(input, "idempotencyKey"); key != "" {
		headers["Idempotency-Key"] = key
	}

	return e.request(ctx, auth, secret, http.MethodPost, path, nil, body, headers)
}

func (e *apiframeExecutor) request(
	ctx context.Context,
	auth providers.APIKeyAuth,
	secret string,
	method, path string,
	query url.Values,
	body map[string]any,
	headers map[string]string,
) (any, error) {
	target := strings.TrimRight(e.baseURL, "/") + path
	if encoded := query.Encode(); encoded != "" {
		target += "?" + encoded
	}
	mergedHeaders := map[string]string{auth.HeaderName: auth.HeaderValue, "accept": "application/json"}
	for name, value := range headers {
		mergedHeaders[name] = value
	}
	call := providers.ProviderCall{Method: method, URL: target, Headers: mergedHeaders}
	if body != nil {
		call.Body = body
	}

	raw, status, err := providers.DoProviderCall(ctx, e.client, call)
	if err != nil {
		return nil, providers.ProviderRedactError(err, secret)
	}
	if status < 200 || status >= 300 {
		var payload any
		if err := json.Unmarshal(raw, &payload); err != nil {
			payload = strings.TrimSpace(string(raw))
		}
		message := providers.ProviderRedactKey(apiframeErrorMessage(payload, status), secret)
		return nil, apiframeStatusError(status, message)
	}
	payload, jsonErr := providers.ProviderJSONValue(raw)
	if jsonErr != nil {
		return nil, contract.Errorf(contract.ErrProviderRequest, "Apiframe returned invalid JSON.")
	}

	return payload, nil
}

func apiframeErrorMessage(payload any, status int) string {
	if text, ok := payload.(string); ok && strings.TrimSpace(text) != "" {
		return strings.TrimSpace(text)
	}
	if record, ok := payload.(map[string]any); ok {
		if text, ok := record["error"].(string); ok && text != "" {
			return text
		}
		if nested, ok := record["error"].(map[string]any); ok {
			if text, ok := nested["message"].(string); ok && text != "" {
				return text
			}
		}
		if text, ok := record["message"].(string); ok && text != "" {
			return text
		}
	}

	return fmt.Sprintf("Apiframe request failed with %d", status)
}

func apiframeStatusError(status int, message string) error {
	if status == http.StatusBadRequest || status == http.StatusNotFound {
		return contract.Errorf(contract.ErrInvalidInput, "%s", message)
	}

	return providers.ProviderStatusError(status, message)
}

func apiframeSetQuery(query url.Values, name, value string) {
	if value != "" {
		query.Set(name, value)
	}
}

// ApiframeIdentitySpec declares Apiframe's identity query; IdentityRunner owns
// the auth, call, classify, parse, extract and redact flow.
var ApiframeIdentitySpec = credentials.IdentitySpec{
	Label:           "Apiframe",
	Path:            "/v2/me",
	Injection:       providers.APIKeyHeader("X-API-Key", ""),
	ErrorMessage:    apiframeIdentityErrorMessage,
	Record:          apiframeIdentityRecord,
	IdentityFields:  []string{"id", "email", "name"},
	InvalidResponse: "Apiframe returned invalid JSON.",
	MissingIdentity: "Apiframe returned an account without an id.",
}

// QueryIdentity resolves the Apiframe account of an API key.
func (e *apiframeExecutor) QueryIdentity(ctx context.Context, credential string) (string, error) {
	return providers.NewIdentityRunner(e.client, e.baseURL, ApiframeIdentitySpec).QueryIdentity(ctx, credential)
}

func apiframeIdentityErrorMessage(raw []byte) string {
	payload, _ := providers.ProviderJSONValue(raw)
	record, _ := payload.(map[string]any)
	if message, ok := record["error"].(string); ok && message != "" {
		return message
	}
	if message, ok := record["message"].(string); ok && message != "" {
		return message
	}

	return ""
}

func apiframeIdentityRecord(payload any) (map[string]any, error) {
	record, ok := payload.(map[string]any)
	if !ok {
		return nil, contract.Errorf(contract.ErrProviderRequest, "Apiframe returned invalid JSON.")
	}
	if team, ok := record["team"].(map[string]any); ok && len(team) > 0 {
		return team, nil
	}
	if user, ok := record["user"].(map[string]any); ok && len(user) > 0 {
		return user, nil
	}

	return record, nil
}

// apiframeProxy forwards caller requests to the Apiframe API with the stored
// X-API-Key credential.
type apiframeProxy struct {
	forward *providers.HTTPProxyExecutor
	baseURL string
}

func NewApiframeProxy() *apiframeProxy {
	return &apiframeProxy{
		forward: &providers.HTTPProxyExecutor{
			MaxResponseBytes: contract.DefaultProxyMaxResponseBytes,
			Authorize: func(apiKey string) (string, string) {
				return "X-API-Key", apiKey
			},
			Headers: func(string) map[string]string {
				return map[string]string{"accept": "application/json"}
			},
		},
		baseURL: apiframeBaseURL,
	}
}

func (p *apiframeProxy) Proxy(ctx context.Context, req contract.ProxyRequest) (*contract.ProxyResponse, error) {
	auth, _, err := providers.ResolveAPIKeySecret(req.Credentials, "Apiframe", providers.APIKeyHeader("X-API-Key", ""))
	if err != nil {
		return nil, err
	}
	forwarded, err := json.Marshal(map[string]string{"baseUrl": p.baseURL, "apiKey": auth.HeaderValue})
	if err != nil {
		return nil, contract.Errorf(contract.ErrCredentialInvalid, "The Apiframe Connection credential is invalid.")
	}
	req.Credentials = string(forwarded)

	return p.forward.Proxy(ctx, req)
}
