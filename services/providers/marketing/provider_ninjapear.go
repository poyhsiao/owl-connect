package marketing

import (
	"context"
	"net/http"
	"net/url"
	"strconv"

	"app/services/contract"
	"app/services/providers"
)

const ninjapearAPIBaseURL = "https://nubela.co"

type ninjapearExecutor struct {
	client  *http.Client
	baseURL string
}

func NewNinjapearExecutor() *ninjapearExecutor {
	return &ninjapearExecutor{client: http.DefaultClient, baseURL: ninjapearAPIBaseURL}
}

var ninjapearPaths = map[string]string{
	"ninjapear.get_credit_balance":     "/api/v1/meta/credit-balance",
	"ninjapear.check_disposable_email": "/api/v1/contact/disposable-email",
	"ninjapear.lookup_company_website": "/api/v1/company/website",
	"ninjapear.get_company_details":    "/api/v1/company/details",
	"ninjapear.get_employee_count":     "/api/v1/company/employee-count",
	"ninjapear.list_customers":         "/api/v1/customer/listing",
	"ninjapear.list_competitors":       "/api/v1/competitor/listing",
	"ninjapear.list_products":          "/api/v1/product/listing",
}

func (e *ninjapearExecutor) Execute(ctx context.Context, req contract.ExecuteRequest) (any, error) {
	path, ok := ninjapearPaths[req.ActionID]
	if !ok {
		return nil, contract.Errorf(contract.ErrActionNotFound, "Action %s is not supported.", req.ActionID)
	}
	auth, secret, err := providers.ResolveAPIKeySecret(req.Credentials, "NinjaPear", providers.APIKeyHeader("Authorization", "Bearer "))
	if err != nil {
		return nil, err
	}

	query := url.Values{}
	switch req.ActionID {
	case "ninjapear.get_credit_balance":
	case "ninjapear.check_disposable_email":
		email, err := providers.ProviderInputString(req.Input, "email")
		if err != nil {
			return nil, err
		}
		query.Set("email", email)
	case "ninjapear.lookup_company_website":
		name, err := providers.ProviderInputString(req.Input, "company_name")
		if err != nil {
			return nil, err
		}
		query.Set("company_name", name)
		ninjapearString(query, req.Input, "country_code", "hint")
	case "ninjapear.get_company_details":
		website, err := providers.ProviderInputString(req.Input, "website")
		if err != nil {
			return nil, err
		}
		query.Set("website", website)
		ninjapearBool(query, req.Input, "include_employee_count")
		ninjapearString(query, req.Input, "follower_count", "addresses", "use_cache")
	case "ninjapear.get_employee_count", "ninjapear.list_competitors", "ninjapear.list_products":
		website, err := providers.ProviderInputString(req.Input, "website")
		if err != nil {
			return nil, err
		}
		query.Set("website", website)
		ninjapearString(query, req.Input, "use_cache")
	case "ninjapear.list_customers":
		website, err := providers.ProviderInputString(req.Input, "website")
		if err != nil {
			return nil, err
		}
		query.Set("website", website)
		ninjapearString(query, req.Input, "cursor", "use_cache")
		ninjapearBool(query, req.Input, "quality_filter")
		if value, ok, err := providers.ProviderOptionalInt(req.Input, "page_size"); err == nil && ok {
			query.Set("page_size", strconv.Itoa(value))
		}
	}

	target := e.baseURL + path
	if len(query) > 0 {
		target += "?" + query.Encode()
	}
	call := providers.ProviderCall{
		Method:  http.MethodGet,
		URL:     target,
		Headers: map[string]string{"Authorization": auth.HeaderValue, "accept": "application/json"},
	}

	return providers.ProviderRequestJSON(ctx, e.client, call, secret)
}

func ninjapearString(query url.Values, input map[string]any, names ...string) {
	for _, name := range names {
		if value := providers.ProviderOptionalString(input, name); value != "" {
			query.Set(name, value)
		}
	}
}

func ninjapearBool(query url.Values, input map[string]any, names ...string) {
	for _, name := range names {
		if value, ok := input[name].(bool); ok {
			query.Set(name, strconv.FormatBool(value))
		}
	}
}
