package marketing

import (
	"context"
	"net/http"
	"strings"

	"app/services/contract"
	"app/services/providers"
)

const lushaDefaultBaseURL = "https://api.lusha.com"

// lushaExecutor implements the Lusha contact and company search/enrich actions.
type lushaExecutor struct {
	client  *http.Client
	baseURL string
}

func NewLushaExecutor() *lushaExecutor {
	return &lushaExecutor{client: http.DefaultClient, baseURL: lushaDefaultBaseURL}
}

func (e *lushaExecutor) Execute(ctx context.Context, req contract.ExecuteRequest) (any, error) {
	auth, secret, err := providers.ResolveAPIKeySecret(req.Credentials, "Lusha", providers.APIKeyHeader("api_key", ""))
	if err != nil {
		return nil, err
	}

	var method, path string
	var body any
	switch req.ActionID {
	case "lusha.get_account_usage":
		method, path = http.MethodGet, "/v3/account/usage"
	case "lusha.search_contacts", "lusha.enrich_contacts", "lusha.search_companies", "lusha.enrich_companies":
		method, path = http.MethodPost, lushaPath(req.ActionID)
		required := map[string]string{
			"lusha.search_contacts":  "contacts",
			"lusha.enrich_contacts":  "ids",
			"lusha.search_companies": "companies",
			"lusha.enrich_companies": "ids",
		}[req.ActionID]
		if !lushaHasValue(req.Input[required]) {
			return nil, contract.Errorf(contract.ErrInvalidInput, "%s is required.", required)
		}
		body = req.Input
	default:
		return nil, contract.Errorf(contract.ErrActionNotFound, "Action %s is not supported.", req.ActionID)
	}

	headers := map[string]string{auth.HeaderName: auth.HeaderValue}
	if body != nil {
		headers["content-type"] = "application/json"
	}
	raw, status, err := providers.DoProviderCall(ctx, e.client, providers.ProviderCall{
		Method: method, URL: e.baseURL + path, Body: body, Headers: headers,
	})
	if err != nil {
		return nil, providers.ProviderRedactError(err, secret)
	}
	if status < 200 || status >= 300 {
		return nil, providers.ProviderRedactError(providers.ProviderStatusError(status, lushaErrorMessage(raw, status)), secret)
	}
	value, err := providers.ProviderJSONValue(raw)
	if err != nil {
		return nil, err
	}
	if _, ok := value.(map[string]any); !ok {
		return nil, contract.Errorf(contract.ErrProviderRequest, "Lusha returned a non-object JSON response.")
	}

	return value, nil
}

func lushaPath(action string) string {
	switch action {
	case "lusha.search_contacts":
		return "/v3/contacts/search"
	case "lusha.enrich_contacts":
		return "/v3/contacts/enrich"
	case "lusha.search_companies":
		return "/v3/companies/search"
	default:
		return "/v3/companies/enrich"
	}
}

func lushaHasValue(value any) bool {
	switch typed := value.(type) {
	case nil:
		return false
	case string:
		return strings.TrimSpace(typed) != ""
	case []any:
		return true
	case map[string]any:
		return true
	default:
		return true
	}
}

func lushaErrorMessage(raw []byte, status int) string {
	object, err := providers.ProviderJSONObject(raw, "Lusha")
	if err != nil {
		return strings.TrimSpace(string(raw))
	}
	for _, key := range []string{"message", "error"} {
		if text := providers.ProviderStringOrEmpty(object[key]); text != "" {
			return text
		}
	}
	return http.StatusText(status)
}
