package productivity

import (
	"app/services/contract"
	"app/services/providers"
	"context"
	"net/http"
)

const goodyAPIBaseURL = "https://api.ongoody.com"

type goodyExecutor struct {
	client  *http.Client
	baseURL string
}

func NewGoodyExecutor() *goodyExecutor {
	return &goodyExecutor{client: http.DefaultClient, baseURL: goodyAPIBaseURL}
}

var goodyActionSpecs = map[string]providers.ActionSpec{
	"goody.get_current_user":     {Method: http.MethodGet, Path: "/v1/me"},
	"goody.get_order":            {Method: http.MethodGet, Path: "/v1/orders/{id}"},
	"goody.get_product":          {Method: http.MethodGet, Path: "/v1/products/{id}", Query: []providers.ActionField{{Name: "use_custom_catalog", Input: "use_custom_catalog", Kind: providers.ActionBool}}},
	"goody.list_orders":          {Method: http.MethodGet, Path: "/v1/orders", Query: []providers.ActionField{{Name: "page", Input: "page", Kind: providers.ActionPositiveInt}, {Name: "per_page", Input: "per_page", Kind: providers.ActionPositiveInt}, {Name: "created_at[after]", Input: "created_at_after"}, {Name: "created_at[before]", Input: "created_at_before"}}},
	"goody.list_payment_methods": {Method: http.MethodGet, Path: "/v1/payment_methods"},
	"goody.list_products":        {Method: http.MethodGet, Path: "/v1/products", Query: []providers.ActionField{{Name: "page", Input: "page", Kind: providers.ActionPositiveInt}, {Name: "per_page", Input: "per_page", Kind: providers.ActionPositiveInt}, {Name: "use_custom_catalog", Input: "use_custom_catalog", Kind: providers.ActionBool}, {Name: "country_code", Input: "country_code"}, {Name: "custom_catalog_show_inactive", Input: "custom_catalog_show_inactive", Kind: providers.ActionBool}}},
	"goody.list_workspaces":      {Method: http.MethodGet, Path: "/v1/workspaces"},
}

func (e *goodyExecutor) Execute(ctx context.Context, req contract.ExecuteRequest) (any, error) {
	spec, ok := goodyActionSpecs[req.ActionID]
	if !ok {
		return nil, contract.Errorf(contract.ErrActionNotFound, "Action %s is not supported.", req.ActionID)
	}
	auth, secret, err := providers.ResolveAPIKeySecret(req.Credentials, "Goody", providers.APIKeyHeader("Authorization", "Bearer "))
	if err != nil {
		return nil, err
	}
	return providers.ExecuteActionSpec(ctx, e.client, e.baseURL, spec, req.Input,
		map[string]string{auth.HeaderName: auth.HeaderValue}, secret)

}
