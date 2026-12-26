package marketing

import (
	"context"
	"encoding/json"
	"net/http"
	"net/url"
	"strings"

	"app/services/contract"
	"app/services/providers"
)

const contactoutAPIBaseURL = "https://api.contactout.com"

type contactoutExecutor struct {
	client  *http.Client
	baseURL string
}

func NewContactoutExecutor() *contactoutExecutor {
	return &contactoutExecutor{client: http.DefaultClient, baseURL: contactoutAPIBaseURL}
}

func (e *contactoutExecutor) Execute(ctx context.Context, req contract.ExecuteRequest) (any, error) {
	spec, ok := contactoutActions[req.ActionID]
	if !ok {
		return nil, contract.Errorf(contract.ErrActionNotFound, "Action %s is not supported.", req.ActionID)
	}
	auth, secret, err := providers.ResolveAPIKeySecret(req.Credentials, "ContactOut", providers.APIKeyHeader("token", ""))
	if err != nil {
		return nil, err
	}

	input := req.Input
	if input == nil {
		input = map[string]any{}
	}
	var body map[string]any
	var query url.Values
	if spec.method == http.MethodPost {
		switch req.ActionID {
		case "contactout.search_people":
			body, err = contactoutFilters(input, "page", "data_types", "reveal_info")
		case "contactout.count_people", "contactout.search_companies":
			body, err = contactoutFilters(input)
		default:
			body = input
		}
		if err != nil {
			return nil, err
		}
	} else {
		switch req.ActionID {
		case "contactout.enrich_person":
			if err := contactoutCheckPersonEnrichment(input); err != nil {
				return nil, err
			}
		case "contactout.find_decision_makers":
			if !contactoutAnyString(input, "linkedin_url", "domain", "name") {
				return nil, contract.Errorf(contract.ErrInvalidInput, "linkedin_url, domain, or name is required.")
			}
		}
		query = url.Values{}
		for name, value := range input {
			if value == nil {
				continue
			}
			switch typed := value.(type) {
			case bool:
				query.Set(name, providers.ProviderStringValue(typed))
			case string:
				query.Set(name, typed)
			case float64:
				query.Set(name, providers.ProviderStringValue(typed))
			case int:
				query.Set(name, providers.ProviderStringValue(typed))
			default:
				encoded, marshalErr := json.Marshal(typed)
				if marshalErr != nil {
					return nil, contract.Errorf(contract.ErrInvalidInput, "%s is not JSON serializable.", name)
				}
				query.Set(name, string(encoded))
			}
		}
	}

	target := strings.TrimRight(e.baseURL, "/") + spec.path
	if len(query) > 0 {
		target += "?" + query.Encode()
	}
	headers := map[string]string{
		auth.HeaderName: auth.HeaderValue,
		"authorization": "basic",
		"content-type":  "application/json",
	}
	raw, status, err := providers.DoProviderCall(ctx, e.client, providers.ProviderCall{
		Method: spec.method, URL: target, Body: body, Headers: headers,
	})
	if err != nil {
		return nil, providers.ProviderRedactError(err, secret)
	}
	payload, message := contactoutDecode(raw, status)
	if status < 200 || status >= 300 {
		message = providers.ProviderRedactKey(message, secret)
		if status == http.StatusBadRequest || status == http.StatusUnauthorized ||
			status == http.StatusForbidden || status == http.StatusNotFound || status == http.StatusUnprocessableEntity {
			return nil, contract.Errorf(contract.ErrInvalidInput, "%s", message)
		}
		return nil, providers.ProviderStatusError(status, message)
	}
	if _, ok := payload.(map[string]any); !ok {
		return nil, contract.Errorf(contract.ErrProviderRequest, "ContactOut response must be a JSON object.")
	}
	return payload, nil
}

type contactoutActionSpec struct {
	method string
	path   string
}

var contactoutActions = map[string]contactoutActionSpec{
	"contactout.enrich_linkedin_profile":        {http.MethodGet, "/v1/linkedin/enrich"},
	"contactout.enrich_email_profile":           {http.MethodGet, "/v1/email/enrich"},
	"contactout.enrich_person":                  {http.MethodPost, "/v1/people/enrich"},
	"contactout.get_linkedin_contact_info":      {http.MethodGet, "/v1/people/linkedin"},
	"contactout.enrich_companies_by_domain":     {http.MethodPost, "/v1/domain/enrich"},
	"contactout.search_people":                  {http.MethodPost, "/v1/people/search"},
	"contactout.count_people":                   {http.MethodPost, "/v1/people/count"},
	"contactout.find_decision_makers":           {http.MethodGet, "/v1/people/decision-makers"},
	"contactout.search_companies":               {http.MethodPost, "/v1/company/search"},
	"contactout.get_linkedin_profile_by_email":  {http.MethodGet, "/v1/people/person"},
	"contactout.check_personal_email_available": {http.MethodGet, "/v1/people/linkedin/personal_email_status"},
	"contactout.check_work_email_available":     {http.MethodGet, "/v1/people/linkedin/work_email_status"},
	"contactout.check_phone_available":          {http.MethodGet, "/v1/people/linkedin/phone_status"},
	"contactout.verify_email":                   {http.MethodGet, "/v1/email/verify"},
	"contactout.get_usage_stats":                {http.MethodGet, "/v1/stats"},
}

func contactoutFilters(input map[string]any, passthrough ...string) (map[string]any, error) {
	filters, ok := input["filters"].(map[string]any)
	if !ok || len(filters) == 0 {
		return nil, contract.Errorf(contract.ErrInvalidInput, "filters must contain at least one search filter.")
	}
	body := make(map[string]any, len(filters)+len(passthrough))
	for key, value := range filters {
		body[key] = value
	}
	for _, key := range passthrough {
		if value, exists := input[key]; exists {
			body[key] = value
		}
	}
	return body, nil
}

func contactoutCheckPersonEnrichment(input map[string]any) error {
	if contactoutAnyString(input, "linkedin_url", "email", "phone") {
		return nil
	}
	hasName := contactoutAnyString(input, "full_name") ||
		(contactoutAnyString(input, "first_name") && contactoutAnyString(input, "last_name"))
	hasSecondary := false
	for _, key := range []string{"company", "company_domain", "education"} {
		if _, ok := input[key].([]any); ok {
			hasSecondary = true
		}
	}
	if contactoutAnyString(input, "location") {
		hasSecondary = true
	}
	if !hasName || !hasSecondary {
		return contract.Errorf(contract.ErrInvalidInput,
			"Provide linkedin_url, email, phone, or a name plus company, company_domain, education, or location.")
	}
	return nil
}

func contactoutAnyString(input map[string]any, keys ...string) bool {
	for _, key := range keys {
		if value, ok := input[key].(string); ok && strings.TrimSpace(value) != "" {
			return true
		}
	}
	return false
}

func contactoutDecode(raw []byte, status int) (any, string) {
	value, err := providers.ProviderJSONValue(raw)
	if err != nil {
		if status < 200 || status >= 300 {
			return nil, strings.TrimSpace(string(raw))
		}
		return nil, "ContactOut returned invalid JSON."
	}
	if record, ok := value.(map[string]any); ok {
		for _, key := range []string{"error", "message", "status_message", "detail"} {
			if text, ok := record[key].(string); ok && strings.TrimSpace(text) != "" {
				return value, strings.TrimSpace(text)
			}
		}
		return value, ""
	}
	return value, ""
}
