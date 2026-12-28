package marketing

import (
	"context"
	"net/http"

	"app/services/contract"
	"app/services/providers"
)

const theirstackBaseURL = "https://api.theirstack.com"

type theirstackExecutor struct {
	client  *http.Client
	baseURL string
}

func NewTheirStackExecutor() *theirstackExecutor {
	return &theirstackExecutor{client: http.DefaultClient, baseURL: theirstackBaseURL}
}

func (e *theirstackExecutor) Execute(ctx context.Context, req contract.ExecuteRequest) (any, error) {
	auth, secret, err := providers.ResolveAPIKeySecret(req.Credentials, "TheirStack", providers.APIKeyHeader("Authorization", "Bearer "))
	if err != nil {
		return nil, err
	}
	input := req.Input
	if input == nil {
		input = map[string]any{}
	}
	var method, path, listKey string
	var body any
	switch req.ActionID {
	case "theirstack.get_credit_balance":
		path = "/v0/billing/credit-balance"
	case "theirstack.list_technographics":
		if input["company_domain"] == nil && input["company_name"] == nil && input["company_linkedin_url"] == nil {
			return nil, contract.Errorf(contract.ErrInvalidInput, "TheirStack technographics requires company_domain, company_name, or company_linkedin_url.")
		}
		method, path, listKey, body = http.MethodPost, "/v1/companies/technologies", "technologies", input
	case "theirstack.search_companies":
		method, path, listKey, body = http.MethodPost, "/v1/companies/search", "companies", input
	case "theirstack.search_jobs":
		if !theirstackHasJobFilter(input) {
			return nil, contract.Errorf(contract.ErrInvalidInput, "TheirStack job search requires a posting date filter or a company domain, LinkedIn URL, or name filter.")
		}
		method, path, listKey, body = http.MethodPost, "/v1/jobs/search", "jobs", input
	default:
		return nil, contract.Errorf(contract.ErrActionNotFound, "Action %s is not supported.", req.ActionID)
	}

	call := providers.ProviderCall{Method: method, URL: e.baseURL + path, Body: body}
	if method == http.MethodPost {
		call.Headers = map[string]string{"content-type": "application/json"}
	} else {
		call.Method = http.MethodGet
	}
	payload, err := providers.APIKeyCall(ctx, e.client, "TheirStack", auth, secret, call)
	if err != nil {
		return nil, err
	}
	if listKey == "" {
		return payload, nil
	}
	record, ok := payload.(map[string]any)
	if !ok {
		return nil, contract.Errorf(contract.ErrProviderRequest, "TheirStack response must be an object.")
	}
	items, _ := record["data"].([]any)
	if items == nil {
		items = []any{}
	}
	metadata, _ := record["metadata"].(map[string]any)
	if metadata == nil {
		metadata = map[string]any{}
	}

	return map[string]any{listKey: items, "metadata": metadata}, nil
}

func theirstackHasJobFilter(input map[string]any) bool {
	for _, key := range []string{"posted_at_max_age_days", "posted_at_gte", "posted_at_lte"} {
		if input[key] != nil {
			return true
		}
	}
	for _, key := range []string{"company_domain_or", "company_linkedin_url_or", "company_name_or"} {
		items, ok := input[key].([]any)
		if ok && len(items) > 0 {
			return true
		}
	}

	return false
}
