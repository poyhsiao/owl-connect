package finance

import (
	"context"
	"net/http"

	"app/services/contract"
	"app/services/providers"
)

const taxjarBaseURL = "https://api.taxjar.com/v2"

type taxjarExecutor struct {
	client  *http.Client
	baseURL string
}

func NewTaxjarExecutor() *taxjarExecutor {
	return &taxjarExecutor{client: http.DefaultClient, baseURL: taxjarBaseURL}
}

type taxjarRoute struct {
	method     string
	path       string
	params     map[string]string
	query      []string
	forward    bool
	deleteKey  string
	wrapResult string
}

var taxjarRoutes = map[string]taxjarRoute{
	"taxjar.calculate_sales_tax_for_order":       {method: http.MethodPost, path: "/taxes", forward: true},
	"taxjar.show_tax_rates_for_location":         {path: "/rates/{zip}", params: map[string]string{"zip": "zip"}, query: []string{"country", "state", "city", "street"}},
	"taxjar.list_tax_categories":                 {path: "/categories"},
	"taxjar.list_nexus_regions":                  {path: "/nexus/regions"},
	"taxjar.summarize_tax_rates_for_all_regions": {path: "/summary_rates"},
	"taxjar.list_customers":                      {path: "/customers", query: []string{"page", "per_page"}},
	"taxjar.show_customer":                       {path: "/customers/{customer_id}", params: map[string]string{"customer_id": "customer_id"}},
	"taxjar.create_customer":                     {method: http.MethodPost, path: "/customers", forward: true},
	"taxjar.update_customer":                     {method: http.MethodPut, path: "/customers/{customer_id}", params: map[string]string{"customer_id": "customer_id"}, forward: true},
	"taxjar.delete_customer":                     {method: http.MethodDelete, path: "/customers/{customer_id}", params: map[string]string{"customer_id": "customer_id"}, deleteKey: "customer_id"},
	"taxjar.list_order_transactions":             {path: "/transactions/orders", query: []string{"from_transaction_date", "to_transaction_date", "provider"}},
	"taxjar.show_order_transaction":              {path: "/transactions/orders/{transaction_id}", params: map[string]string{"transaction_id": "transaction_id"}},
	"taxjar.create_order_transaction":            {method: http.MethodPost, path: "/transactions/orders", forward: true},
	"taxjar.update_order_transaction":            {method: http.MethodPut, path: "/transactions/orders/{transaction_id}", params: map[string]string{"transaction_id": "transaction_id"}, forward: true},
	"taxjar.delete_order_transaction":            {method: http.MethodDelete, path: "/transactions/orders/{transaction_id}", params: map[string]string{"transaction_id": "transaction_id"}, deleteKey: "transaction_id"},
	"taxjar.list_refund_transactions":            {path: "/transactions/refunds", query: []string{"from_transaction_date", "to_transaction_date", "provider"}},
	"taxjar.show_refund_transaction":             {path: "/transactions/refunds/{transaction_id}", params: map[string]string{"transaction_id": "transaction_id"}},
	"taxjar.create_refund_transaction":           {method: http.MethodPost, path: "/transactions/refunds", forward: true},
	"taxjar.update_refund_transaction":           {method: http.MethodPut, path: "/transactions/refunds/{transaction_id}", params: map[string]string{"transaction_id": "transaction_id"}, forward: true},
	"taxjar.delete_refund_transaction":           {method: http.MethodDelete, path: "/transactions/refunds/{transaction_id}", params: map[string]string{"transaction_id": "transaction_id"}, deleteKey: "transaction_id"},
	"taxjar.validate_vat_number":                 {path: "/validation", query: []string{"vat"}, wrapResult: "validation"},
}

func (e *taxjarExecutor) Execute(ctx context.Context, req contract.ExecuteRequest) (any, error) {
	route, ok := taxjarRoutes[req.ActionID]
	if !ok {
		return nil, contract.Errorf(contract.ErrActionNotFound, "Action %s is not supported.", req.ActionID)
	}
	spec := providers.RESTSpec{
		Label:   "TaxJar",
		BaseURL: e.baseURL,
		Auth:    providers.APIKeyHeader("Authorization", "Bearer "),
		Headers: map[string]string{"accept": "application/json", "content-type": "application/json", "x-api-version": "2022-01-24"},
		StatusError: func(status int, message string) error {
			if status == http.StatusTooManyRequests {
				return providers.ProviderStatusError(status, message)
			}
			if status == http.StatusUnauthorized || status == http.StatusForbidden {
				return contract.Errorf(contract.ErrCredentialInvalid, "%s", message)
			}
			if status >= 400 && status < 500 {
				return contract.Errorf(contract.ErrInvalidInput, "%s", message)
			}
			return providers.ProviderStatusError(http.StatusBadGateway, message)
		},
		Message: func(payload any, status int) string {
			if message := providers.ProviderRESTPayloadMessage(payload); message != "" {
				return message
			}
			return "TaxJar request failed with HTTP " + http.StatusText(status)
		},
		Validate: func(_ string, input map[string]any) error {
			for name := range route.params {
				if _, err := providers.ProviderInputString(input, name); err != nil {
					return err
				}
			}
			if req.ActionID == "taxjar.validate_vat_number" {
				_, err := providers.ProviderInputString(input, "vat_number")
				return err
			}
			if req.ActionID == "taxjar.list_order_transactions" || req.ActionID == "taxjar.list_refund_transactions" {
				for _, key := range []string{"from_transaction_date", "to_transaction_date"} {
					if _, err := providers.ProviderInputString(input, key); err != nil {
						return err
					}
				}
			}
			return nil
		},
		Prepare: func(_ string, input map[string]any) (map[string]any, error) {
			if req.ActionID != "taxjar.validate_vat_number" {
				return input, nil
			}
			prepared := make(map[string]any, len(input)+1)
			for key, value := range input {
				prepared[key] = value
			}
			prepared["vat"] = input["vat_number"]
			return prepared, nil
		},
		Transform: func(_ string, payload any, _ http.Header, input map[string]any) (any, error) {
			record, _ := payload.(map[string]any)
			if record == nil {
				record = map[string]any{}
			}
			if route.deleteKey != "" {
				return map[string]any{"deleted": true, route.deleteKey: input[route.deleteKey], "response": record}, nil
			}
			if route.wrapResult != "" {
				return map[string]any{route.wrapResult: record}, nil
			}
			return record, nil
		},
		Routes: map[string]providers.RESTRoute{},
	}
	for id, r := range taxjarRoutes {
		route := providers.RESTRoute{
			Method: r.method, Path: r.path, PathParams: r.params, Query: r.query, ForwardInput: r.forward,
		}
		spec.Routes[id] = route
	}
	return providers.ExecuteREST(ctx, e.client, spec, req)
}
