package productivity

import (
	"context"
	"fmt"
	"net/http"
	"net/url"
	"strings"

	"app/services/contract"
	"app/services/providers"
)

const kustomerAPIBaseURL = "https://api.kustomerapp.com/v1"

// kustomerExecutor implements the Kustomer customer read, search and write actions.
type kustomerExecutor struct {
	client  *http.Client
	baseURL string
}

func NewKustomerExecutor() *kustomerExecutor {
	return &kustomerExecutor{client: http.DefaultClient, baseURL: kustomerAPIBaseURL}
}

func (e *kustomerExecutor) Execute(ctx context.Context, req contract.ExecuteRequest) (any, error) {
	auth, secret, err := providers.ResolveAPIKeySecret(req.Credentials, "Kustomer", providers.APIKeyHeader("Authorization", "Bearer "))
	if err != nil {
		return nil, err
	}

	var method, path string
	query := url.Values{}
	var body any
	switch req.ActionID {
	case "kustomer.list_customers":
		path = "/customers"
		kustomerQuery(query, req.Input, []string{"sort", "page", "pageSize"})
		if filter, ok := req.Input["filter"].(map[string]any); ok {
			for _, field := range []string{"createdAt", "updatedAt"} {
				if rangeObj, ok := filter[field].(map[string]any); ok {
					for _, op := range []string{"gt", "gte", "lt", "lte"} {
						if value := providers.ProviderOptionalString(rangeObj, op); value != "" {
							query.Set("filter["+field+"]["+op+"]", value)
						}
					}
				}
			}
		}
	case "kustomer.get_customer":
		var id string
		id, err = providers.ProviderInputString(req.Input, "id")
		path = "/customers/" + providers.JSEncode(id)
		kustomerQuery(query, req.Input, []string{"include"})
	case "kustomer.get_customer_by_email", "kustomer.get_customer_by_external_id", "kustomer.get_customer_by_phone":
		field := map[string]string{
			"kustomer.get_customer_by_email":       "email",
			"kustomer.get_customer_by_external_id": "externalId",
			"kustomer.get_customer_by_phone":       "phone",
		}[req.ActionID]
		var value string
		value, err = providers.ProviderInputString(req.Input, field)
		path = "/customers/" + field + "=" + providers.JSEncode(value)
		kustomerQuery(query, req.Input, []string{"include"})
	case "kustomer.search_customers":
		method, path = http.MethodPost, "/customers/search"
		kustomerQuery(query, req.Input, []string{"page", "pageSize", "idsOnly", "id", "withIntelliAggs", "trackTotalHits"})
		record, ok := req.Input["query"].(map[string]any)
		if !ok {
			err = contract.Errorf(contract.ErrInvalidInput, "query must be a JSON object.")
		}
		body = record
	case "kustomer.create_customer":
		method, path = http.MethodPost, "/customers"
		record, ok := req.Input["customer"].(map[string]any)
		if !ok {
			err = contract.Errorf(contract.ErrInvalidInput, "customer must be a JSON object.")
		}
		body = record
	case "kustomer.update_customer":
		method, path = http.MethodPut, "/customers/"+providers.JSEncode(providers.ProviderOptionalString(req.Input, "id"))
		kustomerQuery(query, req.Input, []string{"replace"})
		record, ok := req.Input["customer"].(map[string]any)
		if !ok {
			err = contract.Errorf(contract.ErrInvalidInput, "customer must be a JSON object.")
		}
		body = record
		if _, idErr := providers.ProviderInputString(req.Input, "id"); idErr != nil {
			err = idErr
		}
	default:
		return nil, contract.Errorf(contract.ErrActionNotFound, "Action %s is not supported.", req.ActionID)
	}
	if err != nil {
		return nil, err
	}

	target := strings.TrimRight(e.baseURL, "/") + path
	if len(query) > 0 {
		target += "?" + query.Encode()
	}
	if method == "" {
		method = http.MethodGet
	}
	raw, status, err := providers.DoProviderCall(ctx, e.client, providers.ProviderCall{
		Method: method, URL: target, Headers: map[string]string{auth.HeaderName: auth.HeaderValue}, Body: body,
	})
	if err != nil {
		return nil, providers.ProviderRedactError(err, secret)
	}
	if status < 200 || status >= 300 {
		return nil, providers.ProviderUpstreamError(raw, status, secret, "Kustomer")
	}

	return providers.ProviderJSONValue(raw)
}

func kustomerQuery(query url.Values, input map[string]any, fields []string) {
	for _, field := range fields {
		value := input[field]
		if value == nil {
			continue
		}
		switch typed := value.(type) {
		case string:
			if strings.TrimSpace(typed) != "" {
				query.Set(field, typed)
			}
		case float64, int, bool:
			query.Set(field, fmt.Sprint(typed))
		}
	}
}
