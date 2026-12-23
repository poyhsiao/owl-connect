package finance

import (
	"context"
	"encoding/json"
	"net/http"
	"net/url"
	"strings"

	"app/services/contract"
	"app/services/providers"
)

type checkoutComCredential struct {
	Environment string `json:"environment"`
	Prefix      string `json:"prefix"`
}

// checkoutComExecutor implements the Checkout.com customer actions plus the
// Checkout.com proxy.
type checkoutComExecutor struct {
	client  *http.Client
	baseURL string
}

func NewCheckoutComExecutor() *checkoutComExecutor {
	return &checkoutComExecutor{client: http.DefaultClient}
}

func (e *checkoutComExecutor) apiBaseURL(environment, prefix string) string {
	if e.baseURL != "" {
		return strings.TrimRight(e.baseURL, "/")
	}
	if environment == "production" {
		return "https://" + prefix + ".api.checkout.com"
	}

	return "https://" + prefix + ".api.sandbox.checkout.com"
}

func (e *checkoutComExecutor) Execute(ctx context.Context, req contract.ExecuteRequest) (any, error) {
	auth, secret, err := providers.ResolveAPIKeySecret(req.Credentials, "Checkout.com", providers.APIKeyHeader("Authorization", "Bearer "))
	if err != nil {
		return nil, err
	}
	var credential checkoutComCredential
	if err := json.Unmarshal([]byte(req.Credentials), &credential); err != nil {
		return nil, contract.Errorf(contract.ErrCredentialInvalid, "The Checkout.com Connection credential must be JSON with an apiKey.")
	}
	environment, err := checkoutComEnvironment(credential.Environment)
	if err != nil {
		return nil, err
	}
	prefix, err := checkoutComPrefix(credential.Prefix)
	if err != nil {
		return nil, err
	}
	baseURL := e.apiBaseURL(environment, prefix)

	switch req.ActionID {
	case "checkout_com.create_customer":
		return e.createCustomer(ctx, baseURL, auth, secret, req.Input)
	case "checkout_com.get_customer":
		return e.getCustomer(ctx, baseURL, auth, secret, req.Input)
	case "checkout_com.update_customer":
		return e.updateCustomer(ctx, baseURL, auth, secret, req.Input)
	case "checkout_com.delete_customer":
		return e.deleteCustomer(ctx, baseURL, auth, secret, req.Input)
	default:
		return nil, contract.Errorf(contract.ErrActionNotFound, "Action %s is not supported.", req.ActionID)
	}
}

func (e *checkoutComExecutor) createCustomer(ctx context.Context, baseURL string, auth providers.APIKeyAuth, secret string, input map[string]any) (any, error) {
	payload, err := e.request(ctx, baseURL, auth, secret, http.MethodPost, "/customers", checkoutComCustomerBody(input))
	if err != nil {
		return nil, err
	}
	record, ok := payload.(map[string]any)
	if !ok {
		return nil, contract.Errorf(contract.ErrProviderRequest, "The Checkout.com create customer response was invalid.")
	}
	id, ok := record["id"].(string)
	if !ok || id == "" {
		return nil, contract.Errorf(contract.ErrProviderRequest, "The Checkout.com create customer response was invalid.")
	}

	return map[string]any{"customer_id": id}, nil
}

func (e *checkoutComExecutor) getCustomer(ctx context.Context, baseURL string, auth providers.APIKeyAuth, secret string, input map[string]any) (any, error) {
	identifier, err := providers.ProviderInputString(input, "identifier")
	if err != nil {
		return nil, err
	}
	payload, err := e.request(ctx, baseURL, auth, secret, http.MethodGet, "/customers/"+url.PathEscape(identifier), nil)
	if err != nil {
		return nil, err
	}
	record, ok := payload.(map[string]any)
	if !ok {
		return nil, contract.Errorf(contract.ErrProviderRequest, "The Checkout.com customer response was invalid.")
	}
	if id, ok := record["id"].(string); !ok || id == "" {
		return nil, contract.Errorf(contract.ErrProviderRequest, "The Checkout.com customer response was invalid.")
	}
	if email, ok := record["email"].(string); !ok || email == "" {
		return nil, contract.Errorf(contract.ErrProviderRequest, "The Checkout.com customer response was invalid.")
	}

	return map[string]any{"customer": record}, nil
}

func (e *checkoutComExecutor) updateCustomer(ctx context.Context, baseURL string, auth providers.APIKeyAuth, secret string, input map[string]any) (any, error) {
	id, err := providers.ProviderInputString(input, "customer_id")
	if err != nil {
		return nil, err
	}
	if _, err := e.request(ctx, baseURL, auth, secret, http.MethodPatch, "/customers/"+url.PathEscape(id), checkoutComCustomerBody(input)); err != nil {
		return nil, err
	}

	return map[string]any{"updated": true}, nil
}

func (e *checkoutComExecutor) deleteCustomer(ctx context.Context, baseURL string, auth providers.APIKeyAuth, secret string, input map[string]any) (any, error) {
	id, err := providers.ProviderInputString(input, "customer_id")
	if err != nil {
		return nil, err
	}
	if _, err := e.request(ctx, baseURL, auth, secret, http.MethodDelete, "/customers/"+url.PathEscape(id), nil); err != nil {
		return nil, err
	}

	return map[string]any{"deleted": true}, nil
}

func (e *checkoutComExecutor) request(ctx context.Context, baseURL string, auth providers.APIKeyAuth, secret, method, path string, body any) (any, error) {
	raw, status, err := providers.DoProviderCall(ctx, e.client, providers.ProviderCall{
		Method:  method,
		URL:     baseURL + path,
		Body:    body,
		Headers: map[string]string{"authorization": auth.HeaderValue},
	})
	if err != nil {
		return nil, providers.ProviderRedactError(err, secret)
	}
	payload, parseErr := providers.ProviderJSONValue(raw)
	if status < 200 || status >= 300 {
		return nil, checkoutComStatusError(status, providers.ProviderRedactKey(checkoutComErrorMessage(payload), secret))
	}
	if parseErr != nil {
		return nil, parseErr
	}

	return payload, nil
}

func checkoutComStatusError(status int, message string) error {
	switch {
	case status == http.StatusTooManyRequests:
		return providers.ProviderStatusError(status, message)
	case status == http.StatusUnauthorized || status == http.StatusForbidden:
		return providers.ProviderStatusError(http.StatusBadGateway, message)
	case status >= 400 && status < 500:
		return providers.ProviderStatusError(http.StatusBadRequest, message)
	default:
		return providers.ProviderStatusError(http.StatusBadGateway, message)
	}
}

func checkoutComErrorMessage(payload any) string {
	if record, ok := payload.(map[string]any); ok {
		if message, ok := record["error_type"].(string); ok && message != "" {
			return message
		}
		if codes, ok := record["error_codes"].([]any); ok {
			parts := make([]string, 0, len(codes))
			for _, code := range codes {
				if text, ok := code.(string); ok {
					parts = append(parts, text)
				}
			}
			if len(parts) > 0 {
				return strings.Join(parts, ", ")
			}
		}
	}

	return "Checkout.com request failed."
}

func checkoutComCustomerBody(input map[string]any) map[string]any {
	body := map[string]any{}
	if email := providers.ProviderOptionalString(input, "email"); email != "" {
		body["email"] = email
	}
	if name := providers.ProviderOptionalString(input, "name"); name != "" {
		body["name"] = name
	}
	for _, field := range []string{"phone", "metadata"} {
		if value, ok := input[field]; ok && value != nil {
			body[field] = value
		}
	}
	if defaultValue := providers.ProviderOptionalString(input, "default"); defaultValue != "" {
		body["default"] = defaultValue
	}

	return body
}

func checkoutComEnvironment(value string) (string, error) {
	environment := strings.TrimSpace(value)
	if environment != "sandbox" && environment != "production" {
		return "", contract.Errorf(contract.ErrCredentialInvalid, "The Checkout.com Connection environment must be sandbox or production.")
	}

	return environment, nil
}

func checkoutComPrefix(value string) (string, error) {
	prefix := strings.ToLower(strings.TrimSpace(value))
	if len(prefix) != 8 {
		return "", contract.Errorf(contract.ErrCredentialInvalid, "The Checkout.com Connection prefix must contain exactly 8 lowercase letters or digits.")
	}
	for _, character := range prefix {
		if (character < 'a' || character > 'z') && (character < '0' || character > '9') {
			return "", contract.Errorf(contract.ErrCredentialInvalid, "The Checkout.com Connection prefix must contain exactly 8 lowercase letters or digits.")
		}
	}

	return prefix, nil
}

type checkoutComProxy struct {
	forward *providers.HTTPProxyExecutor
}

func NewCheckoutComProxy() *checkoutComProxy {
	return &checkoutComProxy{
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

func (p *checkoutComProxy) Proxy(ctx context.Context, req contract.ProxyRequest) (*contract.ProxyResponse, error) {
	apiKey, err := providers.ParseAPIKeyCredential(req.Credentials, "Checkout.com")
	if err != nil {
		return nil, err
	}
	var credential checkoutComCredential
	if err := json.Unmarshal([]byte(req.Credentials), &credential); err != nil {
		return nil, contract.Errorf(contract.ErrCredentialInvalid, "The Checkout.com Connection credential must be JSON with an apiKey.")
	}
	environment, err := checkoutComEnvironment(credential.Environment)
	if err != nil {
		return nil, err
	}
	prefix, err := checkoutComPrefix(credential.Prefix)
	if err != nil {
		return nil, err
	}
	baseURL := "https://" + prefix + ".api.sandbox.checkout.com"
	if environment == "production" {
		baseURL = "https://" + prefix + ".api.checkout.com"
	}
	forwarded, err := json.Marshal(map[string]string{"baseUrl": baseURL, "apiKey": apiKey})
	if err != nil {
		return nil, contract.Errorf(contract.ErrCredentialInvalid, "The Checkout.com Connection credential is invalid.")
	}
	req.Credentials = string(forwarded)

	return p.forward.Proxy(ctx, req)
}
