package finance

import (
	"context"
	"net/http"
	"net/url"
	"strings"

	"app/services/contract"
	"app/services/providers"
)

const lexofficeAPIBaseURL = "https://api.lexware.io"

type lexofficeExecutor struct {
	client  *http.Client
	baseURL string
}

func NewLexofficeExecutor() *lexofficeExecutor {
	return &lexofficeExecutor{client: http.DefaultClient, baseURL: lexofficeAPIBaseURL}
}

func (e *lexofficeExecutor) Execute(ctx context.Context, req contract.ExecuteRequest) (any, error) {
	switch req.ActionID {
	case "lexoffice.get_profile", "lexoffice.list_contacts", "lexoffice.get_contact",
		"lexoffice.create_contact", "lexoffice.update_contact", "lexoffice.list_articles",
		"lexoffice.get_article", "lexoffice.create_article", "lexoffice.update_article",
		"lexoffice.list_voucherlist":
	default:
		return nil, contract.Errorf(contract.ErrActionNotFound, "Action %s is not supported.", req.ActionID)
	}

	auth, secret, err := providers.ResolveAPIKeySecret(req.Credentials, "lexoffice", providers.APIKeyHeader("authorization", "Bearer "))
	if err != nil {
		return nil, err
	}

	method := http.MethodGet
	var path, resultKey string
	query := url.Values{}
	var body any

	switch req.ActionID {
	case "lexoffice.get_profile":
		path = "/v1/profile"
	case "lexoffice.list_contacts":
		path = "/v1/contacts"
		lexofficeQuery(query, req.Input, "email", "name", "number", "customer", "vendor", "page", "size")
	case "lexoffice.get_contact":
		id, err := providers.ProviderInputString(req.Input, "id")
		if err != nil {
			return nil, err
		}
		path = "/v1/contacts/" + providers.JSEncode(id)
		resultKey = "contact"
	case "lexoffice.create_contact":
		path = "/v1/contacts"
		method, resultKey = http.MethodPost, "result"
	case "lexoffice.update_contact":
		id, err := providers.ProviderInputString(req.Input, "id")
		if err != nil {
			return nil, err
		}
		path = "/v1/contacts/" + providers.JSEncode(id)
		method, resultKey = http.MethodPut, "result"
	case "lexoffice.list_articles":
		path = "/v1/articles"
		lexofficeQuery(query, req.Input, "articleNumber", "gtin", "type", "page", "size")
	case "lexoffice.get_article":
		id, err := providers.ProviderInputString(req.Input, "id")
		if err != nil {
			return nil, err
		}
		path = "/v1/articles/" + providers.JSEncode(id)
		resultKey = "article"
	case "lexoffice.create_article":
		path = "/v1/articles"
		method, resultKey = http.MethodPost, "result"
	case "lexoffice.update_article":
		id, err := providers.ProviderInputString(req.Input, "id")
		if err != nil {
			return nil, err
		}
		path = "/v1/articles/" + providers.JSEncode(id)
		method, resultKey = http.MethodPut, "result"
	case "lexoffice.list_voucherlist":
		path = "/v1/voucherlist"
		lexofficeQuery(query, req.Input,
			"voucherType", "voucherStatus", "archived", "contactId", "voucherDateFrom", "voucherDateTo",
			"createdDateFrom", "createdDateTo", "updatedDateFrom", "updatedDateTo", "voucherNumber", "size", "page", "sort")
	}

	if resultKey == "result" {
		record, ok := req.Input["data"].(map[string]any)
		if !ok {
			return nil, contract.Errorf(contract.ErrInvalidInput, "data must be an object.")
		}
		body = record
	}

	target := strings.TrimRight(e.baseURL, "/") + path
	if len(query) > 0 {
		target += "?" + query.Encode()
	}
	raw, status, err := providers.DoProviderCall(ctx, e.client, providers.ProviderCall{
		Method: method, URL: target, Headers: map[string]string{auth.HeaderName: auth.HeaderValue}, Body: body,
	})
	if err != nil {
		return nil, providers.ProviderRedactError(err, secret)
	}
	payload, parseErr := providers.ProviderJSONValue(raw)
	if parseErr != nil {
		if status < 200 || status >= 300 {
			payload = strings.TrimSpace(string(raw))
		} else {
			return nil, contract.Errorf(contract.ErrProviderRequest, "lexoffice response was not valid JSON.")
		}
	}
	if status < 200 || status >= 300 {
		message := providers.ProviderRedactKey(lexofficeErrorMessage(payload, status), secret)
		return nil, providers.ProviderRedactError(providers.ProviderStatusError(status, message), secret)
	}
	if resultKey != "" {
		return map[string]any{resultKey: payload}, nil
	}
	return payload, nil
}

func lexofficeQuery(query url.Values, input map[string]any, fields ...string) {
	for _, field := range fields {
		if value, ok := input[field]; ok && value != nil {
			text := providers.ProviderStringValue(value)
			if text != "" {
				query.Set(field, text)
			}
		}
	}
}

func lexofficeErrorMessage(payload any, status int) string {
	if record, ok := payload.(map[string]any); ok {
		for _, key := range []string{"message", "error", "detail"} {
			if value := providers.ProviderOptionalString(record, key); value != "" {
				return value
			}
		}
	}
	if text, ok := payload.(string); ok {
		return text
	}
	return ""
}
