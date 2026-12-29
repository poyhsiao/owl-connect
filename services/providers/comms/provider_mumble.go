package comms

import (
	"context"
	"net/http"
	"net/url"
	"strconv"

	"app/services/contract"
	"app/services/providers"
)

const mumbleAPIBaseURL = "https://app.mumble.co.il/mumbleapi"

var mumbleActionNames = map[string]bool{
	"mumble.create_customer": true,
	"mumble.create_label":    true,
	"mumble.delete_customer": true,
	"mumble.delete_label":    true,
	"mumble.get_customer":    true,
	"mumble.list_customers":  true,
	"mumble.list_labels":     true,
	"mumble.update_customer": true,
}

type mumbleExecutor struct {
	client  *http.Client
	baseURL string
}

func NewMumbleExecutor() *mumbleExecutor {
	return &mumbleExecutor{client: http.DefaultClient, baseURL: mumbleAPIBaseURL}
}

func (e *mumbleExecutor) Execute(ctx context.Context, req contract.ExecuteRequest) (any, error) {
	if !mumbleActionNames[req.ActionID] {
		return nil, contract.Errorf(contract.ErrActionNotFound, "Action %s is not supported.", req.ActionID)
	}
	auth, secret, err := providers.ResolveAPIKeySecret(req.Credentials, "Mumble", providers.APIKeyHeader("mumble-api-key", ""))
	if err != nil {
		return nil, err
	}

	method, path := http.MethodGet, ""
	query := url.Values{}
	var body map[string]any
	switch req.ActionID {
	case "mumble.create_customer", "mumble.update_customer":
		body, err = mumbleCustomerBody(req.Input)
		if err != nil {
			return nil, err
		}
		if req.ActionID == "mumble.update_customer" {
			if fields, ok := req.Input["customFields"].(map[string]any); ok {
				for key, value := range fields {
					body[key] = value
				}
			}
		}
		method, path = http.MethodPost, "/add-new-customer"
		if req.ActionID == "mumble.update_customer" {
			path = "/edit-customer"
		}
	case "mumble.get_customer":
		phone, err := providers.ProviderInputString(req.Input, "customerPhone")
		if err != nil {
			return nil, err
		}
		query.Set("customer_phone", phone)
		path = "/get-customer"
	case "mumble.list_customers":
		if n, ok, err := providers.ProviderOptionalNumber(req.Input, "page"); err != nil {
			return nil, err
		} else if ok {
			query.Set("page", providers.ProviderStringValue(n))
		}
		path = "/get-all-customers"
	case "mumble.delete_customer":
		phone, err := providers.ProviderInputString(req.Input, "customerPhone")
		if err != nil {
			return nil, err
		}
		body = map[string]any{"customer_phone": phone}
		method, path = http.MethodDelete, "/delete-customer"
	case "mumble.create_label", "mumble.delete_label":
		label, err := providers.ProviderInputString(req.Input, "labelName")
		if err != nil {
			return nil, err
		}
		body = map[string]any{"label_name": label}
		method = http.MethodPost
		path = "/add-new-label"
		if req.ActionID == "mumble.delete_label" {
			method, path = http.MethodDelete, "/delete-label"
		}
	case "mumble.list_labels":
		path = "/get-labels"
	}

	headers := map[string]string{auth.HeaderName: auth.HeaderValue, "accept": "application/json", "content-type": "application/json"}
	target := e.baseURL + path
	if len(query) > 0 {
		target += "?" + query.Encode()
	}
	raw, status, err := providers.DoProviderCall(ctx, e.client, providers.ProviderCall{
		Method: method, URL: target, Headers: headers, Body: body,
	})
	if err != nil {
		return nil, providers.ProviderRedactError(err, secret)
	}
	payload, err := providers.ProviderJSONObject(raw, "Mumble")
	if err != nil {
		return nil, providers.ProviderRedactError(err, secret)
	}
	if status < 200 || status >= 300 {
		message := mumbleErrorMessage(payload, status)
		return nil, providers.ProviderRedactError(providers.ProviderStatusError(status, providers.ProviderRedactKey(message, secret)), secret)
	}

	switch req.ActionID {
	case "mumble.create_customer", "mumble.update_customer", "mumble.delete_customer", "mumble.create_label", "mumble.delete_label":
		success, ok := payload["success"].(bool)
		if !ok {
			return nil, providers.ProviderRedactError(contract.Errorf(contract.ErrProviderRequest, "Mumble success field is missing."), secret)
		}
		var message any
		if text := providers.ProviderOptionalString(payload, "message"); text != "" {
			message = text
		}
		return map[string]any{"success": success, "message": message}, nil
	case "mumble.get_customer":
		customer, _ := payload["customer"].(map[string]any)
		if customer == nil {
			return nil, providers.ProviderRedactError(contract.Errorf(contract.ErrProviderRequest, "Mumble customer field is missing."), secret)
		}
		return map[string]any{"customer": customer}, nil
	case "mumble.list_customers":
		customers, _ := payload["customers"].([]any)
		if customers == nil {
			customers = []any{}
		}
		return map[string]any{
			"customers":   customers,
			"total":       mumbleNullable(payload, "total"),
			"currentPage": mumbleNullable(payload, "current_page"),
			"perPage":     mumbleNullable(payload, "per_page"),
			"totalPages":  mumbleFirstNullable(payload, "total_pages", "pages"),
		}, nil
	case "mumble.list_labels":
		labels, _ := payload["labels"].([]any)
		if labels == nil {
			return nil, providers.ProviderRedactError(contract.Errorf(contract.ErrProviderRequest, "Mumble labels field is missing."), secret)
		}
		return map[string]any{"labels": labels}, nil
	}

	return payload, nil
}

func mumbleCustomerBody(input map[string]any) (map[string]any, error) {
	body := map[string]any{}
	if attribution, ok := input["marketingAttribution"].(map[string]any); ok {
		for key, value := range attribution {
			body[key] = value
		}
	}
	phone, err := providers.ProviderInputString(input, "customerPhone")
	if err != nil {
		return nil, err
	}
	body["customer_phone"] = phone
	for src, dst := range map[string]string{"name": "name", "email": "email", "source": "source", "botToken": "bot_token"} {
		if value := providers.ProviderOptionalString(input, src); value != "" {
			body[dst] = value
		}
	}

	return body, nil
}

func mumbleNullable(payload map[string]any, key string) any {
	if value, ok := payload[key]; ok && value != nil {
		return value
	}

	return nil
}

func mumbleFirstNullable(payload map[string]any, keys ...string) any {
	for _, key := range keys {
		if value, ok := payload[key]; ok && value != nil {
			return value
		}
	}

	return nil
}

func mumbleErrorMessage(payload map[string]any, status int) string {
	for _, key := range []string{"message", "error"} {
		if message := providers.ProviderOptionalString(payload, key); message != "" {
			return message
		}
	}

	return "Mumble request failed with status " + strconv.Itoa(status)
}
