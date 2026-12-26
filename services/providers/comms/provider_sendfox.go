package comms

import (
	"context"
	"net/http"
	"net/url"
	"strconv"
	"strings"

	"app/services/contract"
	"app/services/providers"
)

const sendfoxAPIBaseURL = "https://api.sendfox.com"

type sendfoxRoute struct {
	method  string
	path    string
	idKeys  []string
	query   []string
	body    []string
	listKey string
}

var sendfoxRoutes = map[string]sendfoxRoute{
	"sendfox.list_contacts":            {path: "/contacts", query: []string{"query", "page", "unsubscribed", "email"}, listKey: "contacts"},
	"sendfox.create_contact":           {method: http.MethodPost, path: "/contacts", body: []string{"email", "first_name", "last_name", "ip_address", "lists", "contact_fields"}},
	"sendfox.get_contact":              {path: "/contacts/{contact_id}", idKeys: []string{"contact_id"}},
	"sendfox.update_contact":           {method: http.MethodPatch, path: "/contacts/{contact_id}", idKeys: []string{"contact_id"}, body: []string{"first_name", "last_name", "lists", "contact_fields"}},
	"sendfox.delete_contact":           {method: http.MethodDelete, path: "/contacts/{contact_id}", idKeys: []string{"contact_id"}},
	"sendfox.unsubscribe_contact":      {method: http.MethodPatch, path: "/unsubscribe", body: []string{"email"}},
	"sendfox.list_contact_lists":       {path: "/lists", query: []string{"query", "page"}, listKey: "lists"},
	"sendfox.create_contact_list":      {method: http.MethodPost, path: "/lists", body: []string{"name"}},
	"sendfox.get_contact_list":         {path: "/lists/{list_id}", idKeys: []string{"list_id"}},
	"sendfox.update_contact_list":      {method: http.MethodPatch, path: "/lists/{list_id}", idKeys: []string{"list_id"}, body: []string{"name"}},
	"sendfox.delete_contact_list":      {method: http.MethodDelete, path: "/lists/{list_id}", idKeys: []string{"list_id"}},
	"sendfox.list_contacts_in_list":    {path: "/lists/{list_id}/contacts", idKeys: []string{"list_id"}, query: []string{"query", "page"}, listKey: "contacts"},
	"sendfox.add_contact_to_list":      {method: http.MethodPost, path: "/lists/{list_id}/contacts", idKeys: []string{"list_id"}, body: []string{"contact_id"}},
	"sendfox.remove_contact_from_list": {method: http.MethodDelete, path: "/lists/{list_id}/contacts/{contact_id}", idKeys: []string{"list_id", "contact_id"}},
}

type sendfoxExecutor struct {
	client  *http.Client
	baseURL string
}

func NewSendfoxExecutor() *sendfoxExecutor {
	return &sendfoxExecutor{client: http.DefaultClient, baseURL: sendfoxAPIBaseURL}
}

func (e *sendfoxExecutor) Execute(ctx context.Context, req contract.ExecuteRequest) (any, error) {
	route, ok := sendfoxRoutes[req.ActionID]
	if !ok {
		return nil, contract.Errorf(contract.ErrActionNotFound, "Action %s is not supported.", req.ActionID)
	}
	secret, err := providers.ProviderAPIKey(req.Credentials, "SendFox", true)
	if err != nil {
		return nil, err
	}
	input := req.Input
	if input == nil {
		input = map[string]any{}
	}
	path := route.path
	for _, key := range route.idKeys {
		value, err := sendfoxPositiveInt(input[key], key)
		if err != nil {
			return nil, err
		}
		path = strings.ReplaceAll(path, "{"+key+"}", strconv.Itoa(value))
	}
	query := url.Values{}
	for _, key := range route.query {
		if value, ok := input[key]; ok && value != nil {
			query.Set(key, providers.ProviderStringValue(value))
		}
	}
	target := strings.TrimRight(e.baseURL, "/") + path
	if len(query) > 0 {
		target += "?" + query.Encode()
	}
	method := route.method
	if method == "" {
		method = http.MethodGet
	}
	headers := map[string]string{"Authorization": "Bearer " + secret, "accept": "application/json"}
	var body any
	if len(route.body) > 0 {
		payload := map[string]any{}
		for _, key := range route.body {
			if value, ok := input[key]; ok && value != nil {
				payload[key] = value
			}
		}
		if len(payload) > 0 {
			body = payload
			headers["content-type"] = "application/json"
		}
	}
	raw, status, err := providers.DoProviderCall(ctx, e.client, providers.ProviderCall{
		Method: method, URL: target, Headers: headers, Body: body,
	})
	if err != nil {
		return nil, providers.ProviderRedactError(err, secret)
	}
	payload, parseErr := providers.ProviderJSONValue(raw)
	if status < 200 || status >= 300 {
		message := providers.ProviderJSONErrorMessage(raw, "message", "error", "detail")
		if message == "" {
			message = "sendfox request failed."
		}
		return nil, providers.ProviderRedactError(sendfoxStatusError(status, message), secret)
	}
	if parseErr != nil {
		if len(strings.TrimSpace(string(raw))) == 0 {
			return map[string]any{}, nil
		}
		return nil, providers.ProviderRedactError(contract.Errorf(contract.ErrProviderRequest, "sendfox returned invalid JSON."), secret)
	}
	if route.listKey != "" {
		record, ok := payload.(map[string]any)
		if !ok {
			return nil, providers.ProviderRedactError(providers.ProviderStatusError(http.StatusBadGateway, "sendfox returned invalid JSON."), secret)
		}
		items, _ := record["data"].([]any)
		if items == nil {
			items = []any{}
		}
		meta := map[string]any{
			"current_page": sendfoxNumberOr(record["current_page"], 1),
			"total":        sendfoxNumberOr(record["total"], len(items)),
			"per_page":     sendfoxNumberOr(record["per_page"], len(items)),
		}
		return map[string]any{route.listKey: items, "meta": meta}, nil
	}
	return payload, nil
}

func sendfoxPositiveInt(value any, field string) (int, error) {
	number, ok := providers.ProviderInteger(value)
	if !ok {
		if text, isString := value.(string); isString {
			if parsed, err := strconv.Atoi(strings.TrimSpace(text)); err == nil {
				number, ok = parsed, true
			}
		}
	}
	if !ok || number <= 0 {
		return 0, contract.Errorf(contract.ErrInvalidInput, "%s must be a positive integer.", field)
	}
	return number, nil
}

func sendfoxNumberOr(value any, fallback int) int {
	if number, ok := providers.ProviderInteger(value); ok {
		return number
	}
	return fallback
}

func sendfoxStatusError(status int, message string) error {
	if status == http.StatusTooManyRequests {
		return &contract.RuntimeError{Code: "rate_limited", Status: status, Message: message}
	}
	if status == http.StatusBadRequest || status == http.StatusNotFound || status == http.StatusConflict || status == http.StatusUnprocessableEntity {
		return contract.Errorf(contract.ErrInvalidInput, "%s", message)
	}
	return providers.ProviderStatusError(status, message)
}
