package marketing

import (
	"context"
	"net/http"
	"net/url"

	"app/services/contract"
	"app/services/providers"
)

const storeLeadsAPIBaseURL = "https://storeleads.app/json/api/v1/all"

type storeLeadsExecutor struct {
	client  *http.Client
	baseURL string
}

func NewStoreLeadsExecutor() *storeLeadsExecutor {
	return &storeLeadsExecutor{client: http.DefaultClient, baseURL: storeLeadsAPIBaseURL}
}

type storeLeadsQueryField struct {
	input string
	query string
}

var storeLeadsQueryFields = map[string][]storeLeadsQueryField{
	"store_leads.get_domain":        {{"follow_redirects", "follow_redirects"}, {"fields", "fields"}},
	"store_leads.list_domains":      {{"cursor", "cursor"}, {"aq", "aq"}, {"fields", "fields"}, {"page_size", "page_size"}},
	"store_leads.get_app":           {{"fields", "fields"}},
	"store_leads.list_apps":         {{"page", "page"}, {"page_size", "page_size"}, {"sort", "sort"}, {"q", "q"}, {"fields", "fields"}, {"platform", "f:p"}, {"categories", "f:categories"}},
	"store_leads.get_technology":    {{"fields", "fields"}},
	"store_leads.list_technologies": {{"page", "page"}, {"page_size", "page_size"}, {"sort", "sort"}, {"q", "q"}, {"fields", "fields"}},
}

func (e *storeLeadsExecutor) Execute(ctx context.Context, req contract.ExecuteRequest) (any, error) {
	auth, secret, err := providers.ResolveAPIKeySecret(req.Credentials, "Store Leads", providers.APIKeyHeader("Authorization", "Bearer "))
	if err != nil {
		return nil, err
	}
	fields, ok := storeLeadsQueryFields[req.ActionID]
	if !ok {
		return nil, contract.Errorf(contract.ErrActionNotFound, "Action %s is not supported.", req.ActionID)
	}
	input := req.Input
	if input == nil {
		input = map[string]any{}
	}
	path := ""
	switch req.ActionID {
	case "store_leads.get_domain":
		id, err := providers.ProviderInputString(input, "domain")
		if err != nil {
			return nil, err
		}
		path = "/domain/" + providers.JSEncode(id)
	case "store_leads.list_domains":
		path = "/domain"
	case "store_leads.get_app":
		id, err := providers.ProviderInputString(input, "app_id")
		if err != nil {
			return nil, err
		}
		path = "/app/" + providers.JSEncode(id)
	case "store_leads.list_apps":
		path = "/app"
	case "store_leads.get_technology":
		id, err := providers.ProviderInputString(input, "technology")
		if err != nil {
			return nil, err
		}
		path = "/technology/" + providers.JSEncode(id)
	case "store_leads.list_technologies":
		path = "/technology"
	}
	query := url.Values{}
	for _, field := range fields {
		if value, present := input[field.input]; present && value != nil && value != "" {
			query.Set(field.query, providers.ProviderQueryString(value))
		}
	}
	callURL := e.baseURL + path
	if len(query) > 0 {
		callURL += "?" + query.Encode()
	}
	raw, _, err := providers.ProviderRESTCall(ctx, e.client, providers.ProviderCall{
		Method:  http.MethodGet,
		URL:     callURL,
		Headers: map[string]string{auth.HeaderName: auth.HeaderValue, "accept": "application/json"},
	}, "Store Leads", secret, false)
	if err != nil {
		return nil, err
	}
	body, err := providers.ProviderJSONObjectExact(raw, "Store Leads response")
	if err != nil {
		return nil, providers.ProviderRedactError(err, secret)
	}
	switch req.ActionID {
	case "store_leads.get_domain":
		return storeLeadsRequiredObject(body, "domain", secret)
	case "store_leads.list_domains":
		items, ok := body["domains"].([]any)
		if !ok {
			return nil, providers.ProviderRedactError(contract.Errorf(contract.ErrProviderRequest, "Store Leads domains list is missing domains."), secret)
		}
		return map[string]any{"domains": items, "next_cursor": body["next_cursor"]}, nil
	case "store_leads.get_app":
		return storeLeadsRequiredObject(body, "app", secret)
	case "store_leads.list_apps":
		return storeLeadsRequiredArray(body, "apps", secret)
	case "store_leads.get_technology":
		return storeLeadsRequiredObject(body, "technology", secret)
	default:
		return storeLeadsRequiredArray(body, "technologies", secret)
	}
}

func storeLeadsRequiredObject(body map[string]any, key, secret string) (any, error) {
	value, ok := body[key].(map[string]any)
	if !ok {
		return nil, providers.ProviderRedactError(contract.Errorf(contract.ErrProviderRequest, "Store Leads response is missing %s.", key), secret)
	}
	return map[string]any{key: value}, nil
}

func storeLeadsRequiredArray(body map[string]any, key, secret string) (any, error) {
	items, ok := body[key].([]any)
	if !ok {
		return nil, providers.ProviderRedactError(contract.Errorf(contract.ErrProviderRequest, "Store Leads response is missing %s.", key), secret)
	}
	return map[string]any{key: items}, nil
}
