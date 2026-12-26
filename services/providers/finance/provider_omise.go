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

const omiseDefaultBaseURL = "https://api.omise.co"

type omiseExecutor struct {
	client  *http.Client
	baseURL string
}

func NewOmiseExecutor() *omiseExecutor {
	return &omiseExecutor{client: http.DefaultClient}
}

var omiseOrders = map[string]bool{"chronological": true, "reverse_chronological": true}

func (e *omiseExecutor) Execute(ctx context.Context, req contract.ExecuteRequest) (any, error) {
	auth, secret, err := providers.ResolveAPIKeySecret(req.Credentials, "Omise", providers.APIKeyBasic(":"))
	if err != nil {
		return nil, err
	}
	baseURL := e.baseURL
	if baseURL == "" {
		baseURL = omiseDefaultBaseURL
	}
	input := req.Input
	method := http.MethodGet
	path := ""
	query := url.Values{}
	form := url.Values{}
	switch req.ActionID {
	case "omise.get_account":
		path = "/account"
	case "omise.get_balance":
		path = "/balance"
	case "omise.list_customers", "omise.list_charges":
		if err := omiseListQuery(input, query); err != nil {
			return nil, err
		}
		if req.ActionID == "omise.list_customers" {
			path = "/customers"
		} else {
			path = "/charges"
		}
	case "omise.get_customer", "omise.update_customer", "omise.delete_customer":
		id, err := providers.ProviderInputString(input, "customer_id")
		if err != nil {
			return nil, err
		}
		path = "/customers/" + providers.JSEncode(id)
		if req.ActionID == "omise.update_customer" {
			if err := omiseValidateCustomerMetadata(input); err != nil {
				return nil, err
			}
			method = http.MethodPatch
			omiseCustomerForm(input, form)
			if len(form) == 0 {
				return nil, contract.Errorf(contract.ErrInvalidInput, "update_customer requires email, description, or metadata.")
			}
		} else if req.ActionID == "omise.delete_customer" {
			method = http.MethodDelete
		}
	case "omise.create_customer":
		if err := omiseValidateCustomerMetadata(input); err != nil {
			return nil, err
		}
		method, path = http.MethodPost, "/customers"
		omiseCustomerForm(input, form)
	case "omise.get_charge":
		id, err := providers.ProviderInputString(input, "charge_id")
		if err != nil {
			return nil, err
		}
		path = "/charges/" + providers.JSEncode(id)
	default:
		return nil, contract.Errorf(contract.ErrActionNotFound, "Action %s is not supported.", req.ActionID)
	}

	target := strings.TrimRight(baseURL, "/") + path
	if len(query) > 0 {
		target += "?" + query.Encode()
	}
	var callForm url.Values
	if len(form) > 0 {
		callForm = form
	}
	raw, status, err := providers.DoProviderCall(ctx, e.client, providers.ProviderCall{
		Method:  method,
		URL:     target,
		Form:    callForm,
		Headers: map[string]string{"authorization": auth.HeaderValue},
	})
	if err != nil {
		return nil, providers.ProviderRedactError(err, secret)
	}
	object, err := providers.ProviderJSONObject(raw, "Omise")
	if err != nil {
		return nil, providers.ProviderRedactError(err, secret)
	}
	if status < http.StatusOK || status >= http.StatusMultipleChoices {
		message := providers.ProviderOptionalString(object, "message")
		if message == "" {
			message = "Omise request failed."
		}
		return nil, providers.ProviderRedactError(providers.ProviderStatusError(status, message), secret)
	}
	if req.ActionID == "omise.get_account" {
		return map[string]any{"account": object}, nil
	}
	if req.ActionID == "omise.get_balance" {
		return map[string]any{"balance": object}, nil
	}
	if strings.HasPrefix(req.ActionID, "omise.list_") {
		pagination := make(map[string]any, len(object))
		for key, value := range object {
			if key != "data" {
				pagination[key] = value
			}
		}
		items, _ := object["data"].([]any)
		if items == nil {
			items = []any{}
		}
		key := "customers"
		if req.ActionID == "omise.list_charges" {
			key = "charges"
		}
		return map[string]any{key: items, "pagination": pagination}, nil
	}
	key := strings.TrimPrefix(req.ActionID, "omise.get_")
	if req.ActionID == "omise.delete_customer" {
		key = "customer"
	} else if strings.HasPrefix(req.ActionID, "omise.create_") || strings.HasPrefix(req.ActionID, "omise.update_") {
		key = "customer"
	}
	return map[string]any{key: object}, nil
}

func omiseListQuery(input map[string]any, query url.Values) error {
	if limit, ok, err := providers.ProviderOptionalInt(input, "limit"); err != nil || ok && (limit < 1 || limit > 100) {
		return contract.Errorf(contract.ErrInvalidInput, "limit must be between 1 and 100.")
	} else if ok {
		query.Set("limit", strconv.Itoa(limit))
	}
	if offset, ok, err := providers.ProviderOptionalInt(input, "offset"); err != nil || ok && offset < 0 {
		return contract.Errorf(contract.ErrInvalidInput, "offset must be non-negative.")
	} else if ok {
		query.Set("offset", strconv.Itoa(offset))
	}
	if order := providers.ProviderOptionalString(input, "order"); order != "" {
		if !omiseOrders[order] {
			return contract.Errorf(contract.ErrInvalidInput, "order must be chronological or reverse_chronological.")
		}
		query.Set("order", order)
	}
	for _, key := range []string{"from", "to"} {
		if value := providers.ProviderOptionalString(input, key); value != "" {
			query.Set(key, value)
		}
	}
	return nil
}

func omiseValidateCustomerMetadata(input map[string]any) error {
	if value, ok := input["metadata"]; ok && value != nil {
		if _, ok := value.(map[string]any); !ok {
			return contract.Errorf(contract.ErrInvalidInput, "metadata must be an object.")
		}
	}
	return nil
}

func omiseCustomerForm(input map[string]any, form url.Values) {
	for _, key := range []string{"email", "description"} {
		if value := providers.ProviderOptionalString(input, key); value != "" {
			form.Set(key, value)
		}
	}
	if metadata, ok := input["metadata"].(map[string]any); ok {
		for key, value := range metadata {
			if text := providers.ProviderStringValue(value); text != "" {
				form.Set("metadata["+key+"]", text)
			}
		}
	}
}
