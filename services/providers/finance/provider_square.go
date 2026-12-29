package finance

import (
	"context"
	"net/http"
	"net/url"
	"strconv"
	"strings"

	"app/services/contract"
	"app/services/providers"
)

const (
	squareAPIBaseURL = "https://connect.squareup.com"
	squareAPIVersion = "2026-05-20"
)

type squareExecutor struct {
	client  *http.Client
	baseURL string
}

func NewSquareExecutor() *squareExecutor {
	return &squareExecutor{client: http.DefaultClient, baseURL: squareAPIBaseURL}
}

func (e *squareExecutor) Execute(ctx context.Context, req contract.ExecuteRequest) (any, error) {
	apiKey, err := providers.ProviderAPIKey(req.Credentials, "Square", true)
	if err != nil {
		return nil, err
	}
	input := req.Input
	if input == nil {
		input = map[string]any{}
	}
	method, path := http.MethodGet, ""
	query := url.Values{}
	var body any
	switch req.ActionID {
	case "square.list_locations":
		path = "/v2/locations"
	case "square.list_customers":
		path = "/v2/customers"
		for _, field := range []string{"cursor", "limit", "sort_field"} {
			if value := providers.ProviderStringValue(input[field]); value != "" {
				query.Set(field, value)
			}
		}
	case "square.get_customer":
		customerID, err := providers.ProviderInputString(input, "customer_id")
		if err != nil {
			return nil, err
		}
		path = "/v2/customers/" + url.PathEscape(customerID)
	case "square.create_customer":
		method, path = http.MethodPost, "/v2/customers"
		body, err = squareCustomerBody(input)
		if err != nil {
			return nil, err
		}
	case "square.update_customer":
		customerID, err := providers.ProviderInputString(input, "customer_id")
		if err != nil {
			return nil, err
		}
		method, path = http.MethodPut, "/v2/customers/"+url.PathEscape(customerID)
		body, err = squareCustomerBody(input)
		if err != nil {
			return nil, err
		}
	case "square.search_customers":
		method, path = http.MethodPost, "/v2/customers/search"
		payload := map[string]any{}
		for _, field := range []string{"query", "limit", "cursor"} {
			if value := input[field]; value != nil {
				payload[field] = value
			}
		}
		body = payload
	default:
		return nil, contract.Errorf(contract.ErrActionNotFound, "Action %s is not supported.", req.ActionID)
	}

	endpoint := e.baseURL + path
	if len(query) > 0 {
		endpoint += "?" + query.Encode()
	}
	headers := map[string]string{
		"accept":         "application/json",
		"authorization":  "Bearer " + apiKey,
		"square-version": squareAPIVersion,
	}
	if body != nil {
		headers["content-type"] = "application/json"
	}
	raw, status, err := providers.DoProviderCall(ctx, e.client, providers.ProviderCall{
		Method: method, URL: endpoint, Body: body, Headers: headers,
	})
	if err != nil {
		return nil, providers.ProviderRedactError(err, apiKey)
	}
	if status < 200 || status >= 300 {
		message := squareErrorMessage(raw)
		if message == "" {
			message = "Square request failed with " + strconv.Itoa(status) + "."
		}
		return nil, providers.ProviderRedactError(providers.ProviderStatusError(status, message), apiKey)
	}
	record, err := providers.ProviderJSONObject(raw, "Square response")
	if err != nil {
		return nil, err
	}
	switch req.ActionID {
	case "square.list_locations":
		locations, _ := record["locations"].([]any)
		if locations == nil {
			locations = []any{}
		}
		return map[string]any{"locations": locations}, nil
	case "square.list_customers", "square.search_customers":
		customers, _ := record["customers"].([]any)
		if customers == nil {
			customers = []any{}
		}
		cursor, _ := record["cursor"].(string)
		return map[string]any{"customers": customers, "cursor": cursor, "nextCursor": cursor}, nil
	default:
		field := "customer"
		customer, ok := record[field].(map[string]any)
		if !ok {
			return nil, contract.Errorf(contract.ErrProviderRequest, "Square %s response is invalid.", req.ActionID)
		}
		return map[string]any{field: customer}, nil
	}
}

func squareCustomerBody(input map[string]any) (map[string]any, error) {
	customer, ok, err := providers.ProviderOptionalObject(input, "customer")
	if err != nil {
		return nil, err
	}
	if !ok || len(customer) == 0 {
		return nil, contract.Errorf(contract.ErrInvalidInput, "customer must be an object.")
	}
	body := map[string]any{}
	for key, value := range customer {
		body[key] = value
	}
	if value := providers.ProviderOptionalString(input, "idempotency_key"); value != "" {
		body["idempotency_key"] = value
	}
	return body, nil
}

func squareErrorMessage(raw []byte) string {
	record, err := providers.ProviderJSONObject(raw, "Square error")
	if err != nil {
		return ""
	}
	if errors, ok := record["errors"].([]any); ok {
		for _, entry := range errors {
			if item, ok := entry.(map[string]any); ok {
				for _, key := range []string{"detail", "code"} {
					if text, ok := item[key].(string); ok && strings.TrimSpace(text) != "" {
						return strings.TrimSpace(text)
					}
				}
			}
		}
	}
	for _, key := range []string{"message", "error"} {
		if text, ok := record[key].(string); ok && strings.TrimSpace(text) != "" {
			return strings.TrimSpace(text)
		}
	}
	return ""
}
