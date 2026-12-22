package marketing

import (
	"context"
	"net/http"
	"net/url"
	"strconv"
	"strings"

	"app/services/contract"
	"app/services/providers"
)

// theCompaniesAPIBaseURL is The Companies API root.
const theCompaniesAPIBaseURL = "https://api.thecompaniesapi.com"

var theCompaniesAPISocialFields = []string{
	"angellist", "dribbble", "facebook", "github", "instagram", "linkedin", "pinterest",
	"snapchat", "souncloud", "tiktok", "twitter", "wellfound", "youtube",
}

// TheCompaniesAPIExecutor implements The Companies API enrichment and search actions.
type TheCompaniesAPIExecutor struct {
	Client  *http.Client
	BaseURL string
}

func NewTheCompaniesAPIExecutor() *TheCompaniesAPIExecutor {
	return &TheCompaniesAPIExecutor{Client: http.DefaultClient, BaseURL: theCompaniesAPIBaseURL}
}

func (e *TheCompaniesAPIExecutor) baseURL() string {
	if strings.TrimSpace(e.BaseURL) == "" {
		return theCompaniesAPIBaseURL
	}

	return strings.TrimRight(e.BaseURL, "/")
}

func (e *TheCompaniesAPIExecutor) client() *http.Client {
	if e.Client == nil {
		return http.DefaultClient
	}

	return e.Client
}

func (e *TheCompaniesAPIExecutor) Execute(ctx context.Context, req contract.ExecuteRequest) (any, error) {
	switch req.ActionID {
	case "the_companies_api.get_company",
		"the_companies_api.get_company_by_email",
		"the_companies_api.get_company_by_social",
		"the_companies_api.search_companies",
		"the_companies_api.count_companies":
	default:
		return nil, contract.Errorf(contract.ErrActionNotFound, "Action %s is not supported.", req.ActionID)
	}

	auth, err := providers.ResolveAPIKey(req.Credentials, "The Companies API", providers.APIKeyHeader("Authorization", "Basic "))
	if err != nil {
		return nil, err
	}

	method := http.MethodGet
	path := "/v2/user"
	query := url.Values{}
	var body any
	parameters := map[string]any{}
	for key, value := range req.Input {
		parameters[key] = value
	}
	switch req.ActionID {
	case "the_companies_api.get_company":
		domain, err := providers.ProviderInputString(req.Input, "domain")
		if err != nil {
			return nil, err
		}
		path = "/v2/companies/" + url.PathEscape(domain)
		delete(parameters, "domain")
	case "the_companies_api.get_company_by_email":
		if _, err := providers.ProviderInputString(req.Input, "email"); err != nil {
			return nil, err
		}
		path = "/v2/companies/by-email"
	case "the_companies_api.get_company_by_social":
		if !theCompaniesAPIHasSocial(req.Input) {
			return nil, contract.Errorf(contract.ErrInvalidInput, "provide at least one social profile URL.")
		}
		path = "/v2/companies/by-social"
	case "the_companies_api.search_companies":
		method, path, body = http.MethodPost, "/v2/companies", parameters
	case "the_companies_api.count_companies":
		method, path, body = http.MethodPost, "/v2/companies/count", parameters
	}
	if method == http.MethodGet {
		for key, value := range parameters {
			if value != nil {
				query.Set(key, toStringValue(value))
			}
		}
	}

	requestURL := e.baseURL() + path
	if encoded := query.Encode(); encoded != "" {
		requestURL += "?" + encoded
	}
	raw, status, err := providers.DoProviderCall(ctx, e.client(), providers.ProviderCall{
		Method: method,
		URL:    requestURL,
		Body:   body,
		Headers: map[string]string{
			auth.HeaderName: auth.HeaderValue,
		},
	})
	if err != nil {
		return nil, err
	}

	payload, err := providers.ProviderJSONObject(raw, "The Companies API")
	if err != nil {
		return nil, err
	}
	if status < 200 || status >= 300 {
		message := theCompaniesAPIErrorMessage(payload)
		if message == "tokenNotFound" {
			return nil, &contract.RuntimeError{Code: "authorization_failed", Status: status, Message: message}
		}
		return nil, providers.ProviderStatusError(status, message)
	}

	return payload, nil
}

func theCompaniesAPIHasSocial(input map[string]any) bool {
	for _, field := range theCompaniesAPISocialFields {
		if value := providers.ProviderOptionalString(input, field); value != "" {
			return true
		}
	}

	return false
}

func theCompaniesAPIErrorMessage(payload map[string]any) string {
	if message, ok := payload["message"].(string); ok && strings.TrimSpace(message) != "" {
		return message
	}
	if message, ok := payload["messages"].(string); ok && strings.TrimSpace(message) != "" {
		return message
	}

	return "The Companies API request failed."
}

func toStringValue(value any) string {
	switch typed := value.(type) {
	case string:
		return typed
	case bool:
		return strconv.FormatBool(typed)
	case int:
		return strconv.Itoa(typed)
	case float64:
		return strconv.FormatFloat(typed, 'f', -1, 64)
	default:
		return ""
	}
}
