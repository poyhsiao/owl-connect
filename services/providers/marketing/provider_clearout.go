package marketing

import (
	"context"
	"encoding/json"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"time"

	"app/services/contract"
	"app/services/providers"
)

const clearoutDefaultBaseURL = "https://api.clearout.io/v2"

// clearoutExecutor implements the Clearout email verification actions.
type clearoutExecutor struct {
	client  *http.Client
	baseURL string
}

func NewClearoutExecutor() *clearoutExecutor {
	return &clearoutExecutor{client: http.DefaultClient, baseURL: clearoutDefaultBaseURL}
}

func (e *clearoutExecutor) Execute(ctx context.Context, req contract.ExecuteRequest) (any, error) {
	paths := map[string]struct {
		path   string
		method string
	}{
		"clearout.get_available_credits":         {"/email_verify/getcredits", http.MethodGet},
		"clearout.instant_verify_email":          {"/email_verify/instant", http.MethodPost},
		"clearout.verify_catch_all_email":        {"/email/verify/catchall", http.MethodPost},
		"clearout.verify_disposable_email":       {"/email/verify/disposable", http.MethodPost},
		"clearout.verify_free_account_email":     {"/email/verify/free", http.MethodPost},
		"clearout.verify_role_account_email":     {"/email/verify/role", http.MethodPost},
		"clearout.verify_gibberish_email":        {"/email/verify/gibberish", http.MethodPost},
		"clearout.verify_business_account_email": {"/email/verify/business", http.MethodPost},
	}
	action, ok := paths[req.ActionID]
	if !ok {
		return nil, contract.Errorf(contract.ErrActionNotFound, "Action %s is not supported.", req.ActionID)
	}

	auth, secret, err := providers.ResolveAPIKeySecret(req.Credentials, "Clearout", providers.APIKeyHeader("Authorization", "Bearer "))
	if err != nil {
		return nil, err
	}
	baseURL, err := e.resolveBaseURL(req.Credentials)
	if err != nil {
		return nil, err
	}

	call := providers.ProviderCall{
		Method:  action.method,
		URL:     strings.TrimRight(baseURL, "/") + action.path,
		Headers: map[string]string{auth.HeaderName: auth.HeaderValue},
	}
	if action.method == http.MethodPost {
		body := map[string]any{}
		email, err := providers.ProviderInputString(req.Input, "email")
		if err != nil {
			return nil, err
		}
		body["email"] = email
		timeout, ok, err := providers.ProviderOptionalInt(req.Input, "timeout")
		if err != nil {
			return nil, err
		}
		if ok {
			body["timeout"] = timeout
			call.Timeout = time.Duration(timeout) * time.Millisecond
		}
		call.Body = body
	}

	raw, status, err := providers.DoProviderCall(ctx, e.client, call)
	if err != nil {
		return nil, providers.ProviderRedactError(err, secret)
	}
	payload, parseErr := providers.ProviderJSONValue(raw)
	record, isRecord := payload.(map[string]any)
	if parseErr != nil || !isRecord {
		return nil, providers.ProviderStatusError(http.StatusBadGateway, "clearout returned invalid JSON")
	}
	if status < 200 || status >= 300 {
		return nil, clearoutStatusError(status, providers.ProviderRedactKey(clearoutErrorMessage(record), secret))
	}

	return record, nil
}

func (e *clearoutExecutor) resolveBaseURL(credentials string) (string, error) {
	baseURL := e.baseURL
	var credential struct {
		BaseURL string `json:"baseUrl"`
	}
	if err := json.Unmarshal([]byte(credentials), &credential); err == nil && strings.TrimSpace(credential.BaseURL) != "" {
		normalized, err := clearoutNormalizeBaseURL(credential.BaseURL)
		if err != nil {
			return "", err
		}
		baseURL = normalized
	}

	return strings.TrimRight(baseURL, "/"), nil
}

func clearoutNormalizeBaseURL(value string) (string, error) {
	parsed, err := url.Parse(strings.TrimSpace(value))
	if err != nil || parsed.Scheme == "" || parsed.Host == "" {
		return "", contract.Errorf(contract.ErrCredentialInvalid, "baseUrl must be a valid Clearout HTTPS URL.")
	}
	host := strings.ToLower(strings.TrimRight(parsed.Hostname(), "."))
	if parsed.Scheme != "https" || host != "api.clearout.io" {
		return "", contract.Errorf(contract.ErrCredentialInvalid, "baseUrl must use a Clearout-owned HTTPS host.")
	}
	parsed.User = nil
	parsed.RawQuery = ""
	parsed.Fragment = ""
	parsed.Path = strings.TrimRight(parsed.Path, "/")

	return strings.TrimRight(parsed.String(), "/"), nil
}

func clearoutErrorMessage(payload map[string]any) string {
	if message, ok := payload["message"].(string); ok && strings.TrimSpace(message) != "" {
		return strings.TrimSpace(message)
	}
	if errorObject, ok := payload["error"].(map[string]any); ok {
		if message, ok := errorObject["message"].(string); ok && strings.TrimSpace(message) != "" {
			return strings.TrimSpace(message)
		}
	}

	return ""
}

func clearoutStatusError(status int, message string) error {
	if strings.TrimSpace(message) == "" {
		message = "clearout request failed with " + strconv.Itoa(status)
	}
	switch {
	case status == http.StatusBadRequest:
		return contract.Errorf(contract.ErrInvalidInput, "%s", message)
	case status == http.StatusPaymentRequired:
		return providers.ProviderStatusError(http.StatusBadGateway, message)
	default:
		return providers.ProviderStatusError(status, message)
	}
}

type clearoutProxy struct {
	executor *clearoutExecutor
	forward  *providers.HTTPProxyExecutor
}

func NewClearoutProxy() *clearoutProxy {
	return &clearoutProxy{
		executor: NewClearoutExecutor(),
		forward: &providers.HTTPProxyExecutor{
			MaxResponseBytes: contract.DefaultProxyMaxResponseBytes,
			Authorize: func(apiKey string) (string, string) {
				return "Authorization", "Bearer " + apiKey
			},
			Headers: func(string) map[string]string {
				return map[string]string{"accept": "application/json"}
			},
		},
	}
}

func (p *clearoutProxy) Proxy(ctx context.Context, req contract.ProxyRequest) (*contract.ProxyResponse, error) {
	apiKey, err := providers.ParseAPIKeyCredential(req.Credentials, "Clearout")
	if err != nil {
		return nil, err
	}
	baseURL, err := p.executor.resolveBaseURL(req.Credentials)
	if err != nil {
		return nil, err
	}
	forwarded, err := json.Marshal(map[string]string{"baseUrl": baseURL, "apiKey": apiKey})
	if err != nil {
		return nil, contract.Errorf(contract.ErrCredentialInvalid, "The Clearout Connection credential is invalid.")
	}
	req.Credentials = string(forwarded)
	response, err := p.forward.Proxy(ctx, req)
	if err != nil {
		return nil, providers.ProviderRedactError(err, apiKey)
	}

	return response, nil
}
