package marketing

import (
	"context"
	"net/http"
	"strings"

	"app/services/contract"
	"app/services/providers"
)

const leadmagicAPIBaseURL = "https://api.leadmagic.io/v1"

// leadmagicExecutor implements the LeadMagic people, company and credit actions.
type leadmagicExecutor struct {
	client  *http.Client
	baseURL string
}

func NewLeadmagicExecutor() *leadmagicExecutor {
	return &leadmagicExecutor{client: http.DefaultClient, baseURL: leadmagicAPIBaseURL}
}

func (e *leadmagicExecutor) Execute(ctx context.Context, req contract.ExecuteRequest) (any, error) {
	auth, secret, err := providers.ResolveAPIKeySecret(req.Credentials, "LeadMagic", providers.APIKeyHeader("X-API-Key", ""))
	if err != nil {
		return nil, err
	}

	var method, path string
	var body any
	switch req.ActionID {
	case "leadmagic.get_credits":
		method, path = http.MethodGet, "/credits"
	case "leadmagic.validate_email":
		method, path = http.MethodPost, "/people/email-validation"
		var email string
		email, err = providers.ProviderInputString(req.Input, "email")
		body = map[string]any{"email": email}
	case "leadmagic.find_work_email":
		method, path = http.MethodPost, "/people/email-finder"
		body, err = leadmagicFindWorkEmailBody(req.Input)
	case "leadmagic.find_mobile":
		method, path = http.MethodPost, "/people/mobile-finder"
		body, err = leadmagicPickBody(req.Input, [][2]string{
			{"profileUrl", "profile_url"}, {"workEmail", "work_email"}, {"personalEmail", "personal_email"},
		}, []string{"profileUrl", "workEmail", "personalEmail"})
	case "leadmagic.enrich_profile":
		method, path = http.MethodPost, "/people/profile-search"
		var profileURL string
		profileURL, err = providers.ProviderInputString(req.Input, "profileUrl")
		profileBody := map[string]any{"profile_url": profileURL}
		if extended, ok := req.Input["extendedResponse"].(bool); ok {
			profileBody["extended_response"] = extended
		}
		body = profileBody
	case "leadmagic.enrich_company":
		method, path = http.MethodPost, "/companies/company-search"
		body, err = leadmagicPickBody(req.Input, [][2]string{
			{"companyDomain", "company_domain"}, {"profileUrl", "profile_url"}, {"companyName", "company_name"},
		}, []string{"companyDomain", "profileUrl", "companyName"})
	default:
		return nil, contract.Errorf(contract.ErrActionNotFound, "Action %s is not supported.", req.ActionID)
	}
	if err != nil {
		return nil, err
	}

	headers := map[string]string{auth.HeaderName: auth.HeaderValue}
	if body != nil {
		headers["content-type"] = "application/json"
	}
	raw, status, err := providers.DoProviderCall(ctx, e.client, providers.ProviderCall{
		Method: method, URL: strings.TrimRight(e.baseURL, "/") + path, Headers: headers, Body: body,
	})
	if err != nil {
		return nil, providers.ProviderRedactError(err, secret)
	}
	if status < 200 || status >= 300 {
		return nil, providers.ProviderUpstreamError(raw, status, secret, "LeadMagic")
	}

	return providers.ProviderJSONObject(raw, "LeadMagic")
}

func leadmagicPickBody(input map[string]any, fields [][2]string, anyOf []string) (map[string]any, error) {
	present := false
	for _, key := range anyOf {
		if strings.TrimSpace(providers.ProviderOptionalString(input, key)) != "" {
			present = true
			break
		}
	}
	if !present {
		return nil, contract.Errorf(contract.ErrInvalidInput, "%s is required.", strings.Join(anyOf, ", "))
	}
	body := map[string]any{}
	for _, field := range fields {
		if value := strings.TrimSpace(providers.ProviderOptionalString(input, field[0])); value != "" {
			body[field[1]] = value
		}
	}

	return body, nil
}

func leadmagicFindWorkEmailBody(input map[string]any) (map[string]any, error) {
	hasName := false
	for _, key := range []string{"fullName", "firstName", "lastName"} {
		if strings.TrimSpace(providers.ProviderOptionalString(input, key)) != "" {
			hasName = true
			break
		}
	}
	hasCompany := false
	for _, key := range []string{"domain", "companyName"} {
		if strings.TrimSpace(providers.ProviderOptionalString(input, key)) != "" {
			hasCompany = true
			break
		}
	}
	if !hasName || !hasCompany {
		return nil, contract.Errorf(contract.ErrInvalidInput, "a name field and domain or companyName are required.")
	}
	body := map[string]any{}
	for _, field := range [][2]string{
		{"firstName", "first_name"}, {"lastName", "last_name"}, {"fullName", "full_name"},
		{"domain", "domain"}, {"companyName", "company_name"},
	} {
		if value := strings.TrimSpace(providers.ProviderOptionalString(input, field[0])); value != "" {
			body[field[1]] = value
		}
	}

	return body, nil
}
