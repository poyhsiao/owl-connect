package marketing

import (
	"context"
	"encoding/json"
	"math"
	"net/http"
	"strconv"
	"strings"

	"app/services/contract"
	"app/services/providers"
)

const anymailFinderBaseURL = "https://api.anymailfinder.com"

// anymailFinderExecutor implements the Anymail Finder account, email
// discovery and verification actions.
type anymailFinderExecutor struct {
	client  *http.Client
	baseURL string
}

func NewAnymailFinderExecutor() *anymailFinderExecutor {
	return &anymailFinderExecutor{client: http.DefaultClient, baseURL: anymailFinderBaseURL}
}

func (e *anymailFinderExecutor) Execute(ctx context.Context, req contract.ExecuteRequest) (any, error) {
	auth, secret, err := providers.ResolveAPIKeySecret(req.Credentials, "Anymail Finder", providers.APIKeyHeader("Authorization", ""))
	if err != nil {
		return nil, err
	}

	switch req.ActionID {
	case "anymail_finder.get_account":
		raw, err := e.request(ctx, auth, secret, http.MethodGet, "/v5.1/account", nil)
		if err != nil {
			return nil, err
		}
		email, err := anymailFinderResponseString(raw, "email")
		if err != nil {
			return nil, err
		}
		credits, err := anymailFinderResponseNumber(raw, "credits_left")
		if err != nil {
			return nil, err
		}

		return map[string]any{"email": email, "creditsLeft": credits, "raw": raw}, nil
	case "anymail_finder.find_person_email":
		if err := anymailFinderValidatePersonSearch(req.Input); err != nil {
			return nil, err
		}
		body := anymailFinderCompact(map[string]any{
			"domain":       anymailFinderOptionalString(req.Input, "domain"),
			"company_name": anymailFinderOptionalString(req.Input, "companyName"),
			"first_name":   anymailFinderOptionalString(req.Input, "firstName"),
			"last_name":    anymailFinderOptionalString(req.Input, "lastName"),
			"full_name":    anymailFinderOptionalString(req.Input, "fullName"),
			"linkedin_url": anymailFinderOptionalString(req.Input, "linkedinUrl"),
		})

		return e.post(ctx, auth, secret, "/v5.1/find-email/person", body)
	case "anymail_finder.find_company_emails":
		body, err := anymailFinderCompanyFields(req.Input)
		if err != nil {
			return nil, err
		}
		body["email_type"] = anymailFinderOptionalString(req.Input, "emailType")

		return e.post(ctx, auth, secret, "/v5.1/find-email/company", anymailFinderCompact(body))
	case "anymail_finder.find_decision_maker_email":
		body, err := anymailFinderCompanyFields(req.Input)
		if err != nil {
			return nil, err
		}
		if categories, ok := req.Input["categories"]; ok {
			body["decision_maker_category"] = categories
		}

		return e.post(ctx, auth, secret, "/v5.1/find-email/decision-maker", anymailFinderCompact(body))
	case "anymail_finder.verify_email":
		email, err := providers.ProviderInputString(req.Input, "email")
		if err != nil {
			return nil, err
		}

		return e.post(ctx, auth, secret, "/v5.1/verify-email", map[string]any{"email": email})
	default:
		return nil, contract.Errorf(contract.ErrActionNotFound, "Action %s is not supported.", req.ActionID)
	}
}

func (e *anymailFinderExecutor) post(
	ctx context.Context,
	auth providers.APIKeyAuth,
	secret string,
	path string,
	body map[string]any,
) (any, error) {
	payload, err := e.request(ctx, auth, secret, http.MethodPost, path, body)
	if err != nil {
		return nil, err
	}

	return map[string]any{"result": payload, "raw": payload}, nil
}

func (e *anymailFinderExecutor) request(
	ctx context.Context,
	auth providers.APIKeyAuth,
	secret string,
	method string,
	path string,
	body map[string]any,
) (map[string]any, error) {
	call := providers.ProviderCall{
		Method:  method,
		URL:     strings.TrimRight(e.baseURL, "/") + path,
		Headers: map[string]string{auth.HeaderName: auth.HeaderValue},
	}
	if body != nil {
		call.Body = body
	}
	raw, status, err := providers.DoProviderCall(ctx, e.client, call)
	if err != nil {
		return nil, providers.ProviderRedactError(err, secret)
	}
	payload, err := anymailFinderPayload(raw, status)
	if err != nil {
		return nil, err
	}
	if status >= 200 && status < 300 {
		return payload, nil
	}

	message, _ := payload["message"].(string)
	if strings.TrimSpace(message) == "" {
		message, _ = payload["error"].(string)
	}
	if strings.TrimSpace(message) == "" {
		message = "Anymail Finder request failed with " + strconv.Itoa(status)
	}

	return nil, anymailFinderStatusError(status, providers.ProviderRedactKey(message, secret))
}

func anymailFinderPayload(raw []byte, status int) (map[string]any, error) {
	if strings.TrimSpace(string(raw)) == "" {
		return map[string]any{}, nil
	}

	var value any
	if err := json.Unmarshal(raw, &value); err == nil {
		if record, ok := value.(map[string]any); ok {
			return record, nil
		}

		return map[string]any{}, nil
	}
	if status >= 200 && status < 300 {
		return nil, contract.Errorf(contract.ErrProviderRequest, "Anymail Finder returned malformed JSON")
	}

	return map[string]any{"message": string(raw)}, nil
}

func anymailFinderStatusError(status int, message string) error {
	switch {
	case status == http.StatusUnauthorized || status == http.StatusForbidden || status == http.StatusTooManyRequests:
		return providers.ProviderStatusError(status, message)
	case status >= 400 && status < 500:
		return providers.ProviderStatusError(http.StatusBadRequest, message)
	default:
		return providers.ProviderStatusError(http.StatusBadGateway, message)
	}
}

func anymailFinderValidatePersonSearch(input map[string]any) error {
	if anymailFinderOptionalString(input, "linkedinUrl") != "" {
		return nil
	}
	hasName := anymailFinderOptionalString(input, "fullName") != "" ||
		(anymailFinderOptionalString(input, "firstName") != "" && anymailFinderOptionalString(input, "lastName") != "")
	hasCompany := anymailFinderOptionalString(input, "domain") != "" || anymailFinderOptionalString(input, "companyName") != ""
	if hasName && hasCompany {
		return nil
	}

	return contract.Errorf(contract.ErrInvalidInput, "linkedinUrl or a person name together with domain or companyName is required")
}

func anymailFinderCompanyFields(input map[string]any) (map[string]any, error) {
	domain := anymailFinderOptionalString(input, "domain")
	companyName := anymailFinderOptionalString(input, "companyName")
	if domain == "" && companyName == "" {
		return nil, contract.Errorf(contract.ErrInvalidInput, "domain or companyName is required")
	}

	return map[string]any{"domain": domain, "company_name": companyName}, nil
}

func anymailFinderOptionalString(input map[string]any, name string) string {
	value, _ := input[name].(string)

	return strings.TrimSpace(value)
}

func anymailFinderCompact(values map[string]any) map[string]any {
	out := make(map[string]any, len(values))
	for key, value := range values {
		if value == nil {
			continue
		}
		if text, ok := value.(string); ok && text == "" {
			continue
		}
		out[key] = value
	}

	return out
}

func anymailFinderResponseString(payload map[string]any, key string) (string, error) {
	value, _ := payload[key].(string)
	if strings.TrimSpace(value) == "" {
		return "", contract.Errorf(contract.ErrProviderRequest, "Anymail Finder response is missing %s", key)
	}

	return strings.TrimSpace(value), nil
}

func anymailFinderResponseNumber(payload map[string]any, key string) (float64, error) {
	value, ok := payload[key].(float64)
	if !ok || math.IsNaN(value) || math.IsInf(value, 0) {
		return 0, contract.Errorf(contract.ErrProviderRequest, "Anymail Finder response is missing %s", key)
	}

	return value, nil
}

// anymailFinderProxy forwards caller requests to the Anymail Finder API with
// the stored key.
type anymailFinderProxy struct {
	forward *providers.HTTPProxyExecutor
	baseURL string
}

func NewAnymailFinderProxy() *anymailFinderProxy {
	forward := providers.NewHTTPProxyExecutor()
	forward.Authorize = func(apiKey string) (string, string) { return "Authorization", apiKey }
	forward.Headers = func(string) map[string]string {
		return map[string]string{"accept": "application/json", "content-type": "application/json"}
	}

	return &anymailFinderProxy{forward: forward, baseURL: anymailFinderBaseURL}
}

func (p *anymailFinderProxy) Proxy(ctx context.Context, req contract.ProxyRequest) (*contract.ProxyResponse, error) {
	apiKey, err := providers.ParseAPIKeyCredential(req.Credentials, "Anymail Finder")
	if err != nil {
		return nil, err
	}
	forwarded, err := json.Marshal(map[string]string{"baseUrl": p.baseURL, "apiKey": apiKey})
	if err != nil {
		return nil, contract.Errorf(contract.ErrCredentialInvalid, "The Anymail Finder Connection credential is invalid.")
	}
	req.Credentials = string(forwarded)

	return p.forward.Proxy(ctx, req)
}
