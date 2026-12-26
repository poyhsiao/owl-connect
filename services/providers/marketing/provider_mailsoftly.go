package marketing

import (
	"context"
	"net/http"
	"net/url"
	"strings"

	"app/services/contract"
	"app/services/providers"
)

const mailsoftlyBaseURL = "https://app.mailsoftly.com/api/v3"

type mailsoftlyRequestSpec struct {
	method      string
	path        string
	queryFields []string
}

var mailsoftlyRequests = map[string]mailsoftlyRequestSpec{
	"mailsoftly.get_contacts":                 {method: http.MethodGet, path: "/get_contacts"},
	"mailsoftly.get_contact":                  {method: http.MethodGet, path: "/get_contact", queryFields: []string{"contact_id", "type"}},
	"mailsoftly.create_contact":               {method: http.MethodPost, path: "/create_contact"},
	"mailsoftly.update_contact":               {method: http.MethodPost, path: "/update_contact"},
	"mailsoftly.search_contacts":              {method: http.MethodGet, path: "/search_contacts", queryFields: []string{"email", "first_name", "last_name"}},
	"mailsoftly.get_contact_lists":            {method: http.MethodGet, path: "/get_contact_lists"},
	"mailsoftly.get_contact_list":             {method: http.MethodGet, path: "/get_contact_list", queryFields: []string{"contact_list_id"}},
	"mailsoftly.get_contact_list_contacts":    {method: http.MethodGet, path: "/get_contact_list_contacts", queryFields: []string{"contact_list_id"}},
	"mailsoftly.create_contact_list":          {method: http.MethodPost, path: "/create_contact_list"},
	"mailsoftly.add_contact_to_contact_list":  {method: http.MethodPost, path: "/add_contact_to_contact_list"},
	"mailsoftly.add_contacts_to_contact_list": {method: http.MethodPost, path: "/add_contacts_to_contact_list"},
}

type mailsoftlyExecutor struct {
	client  *http.Client
	baseURL string
}

func NewMailsoftlyExecutor() *mailsoftlyExecutor {
	return &mailsoftlyExecutor{client: http.DefaultClient, baseURL: mailsoftlyBaseURL}
}

func (e *mailsoftlyExecutor) Execute(ctx context.Context, req contract.ExecuteRequest) (any, error) {
	spec, ok := mailsoftlyRequests[req.ActionID]
	if !ok {
		return nil, contract.Errorf(contract.ErrActionNotFound, "Action %s is not supported.", req.ActionID)
	}
	auth, secret, err := providers.ResolveAPIKeySecret(req.Credentials, "Mailsoftly", providers.APIKeyHeader("Authorization", ""))
	if err != nil {
		return nil, err
	}

	input := req.Input
	if input == nil {
		input = map[string]any{}
	}
	if email, ok := input["email"].(string); ok {
		copied := make(map[string]any, len(input))
		for key, value := range input {
			copied[key] = value
		}
		copied["email"] = strings.TrimSpace(email)
		input = copied
	}

	target := e.baseURL + spec.path
	call := providers.ProviderCall{
		Method:  spec.method,
		URL:     target,
		Headers: map[string]string{"Authorization": auth.HeaderValue},
	}
	if len(spec.queryFields) > 0 {
		query := url.Values{}
		for _, field := range spec.queryFields {
			if value := input[field]; value != nil {
				query.Set(field, providers.ProviderStringValue(value))
			}
		}
		if len(query) > 0 {
			call.URL = target + "?" + query.Encode()
		}
	}
	if spec.method == http.MethodPost {
		call.Body = input
	}

	raw, _, err := providers.ProviderRESTCall(ctx, e.client, call, "Mailsoftly", secret, false)
	if err != nil {
		return nil, err
	}
	payload, err := providers.ProviderJSONValue(raw)
	if err != nil {
		return nil, providers.ProviderRedactError(err, secret)
	}
	if object, ok := payload.(map[string]any); ok && object["status"] == "error" {
		return nil, providers.ProviderRESTError("Mailsoftly", http.StatusBadGateway, raw, secret, false)
	}

	return payload, nil
}
