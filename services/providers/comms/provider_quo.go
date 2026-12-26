package comms

import (
	"context"
	"net/http"
	"net/url"
	"strconv"

	"app/services/contract"
	"app/services/providers"
)

const quoAPIBaseURL = "https://api.openphone.com"

type quoExecutor struct {
	client  *http.Client
	baseURL string
}

func NewQuoExecutor() *quoExecutor {
	return &quoExecutor{client: http.DefaultClient, baseURL: quoAPIBaseURL}
}

type quoRoute struct {
	method       string
	path         string
	pathKey      string
	query        []string
	arrayQuery   []string
	required     []string
	body         bool
	omitIDInBody bool
}

var quoRoutes = map[string]quoRoute{
	"quo.list_phone_numbers": {path: "/v1/phone-numbers", query: []string{"userId"}},
	"quo.get_phone_number":   {path: "/v1/phone-numbers/", pathKey: "phoneNumberId"},
	"quo.list_users":         {path: "/v1/users", query: []string{"maxResults", "pageToken"}},
	"quo.get_user":           {path: "/v1/users/", pathKey: "userId"},
	"quo.list_contacts":      {path: "/v1/contacts", arrayQuery: []string{"externalIds", "sources"}, query: []string{"maxResults", "pageToken"}},
	"quo.get_contact":        {path: "/v1/contacts/", pathKey: "id"},
	"quo.create_contact":     {method: http.MethodPost, path: "/v1/contacts", body: true},
	"quo.update_contact":     {method: http.MethodPatch, path: "/v1/contacts/", pathKey: "id", body: true, omitIDInBody: true},
	"quo.delete_contact":     {method: http.MethodDelete, path: "/v1/contacts/", pathKey: "id"},
	"quo.list_messages":      {path: "/v1/messages", query: []string{"phoneNumberId", "userId", "createdAfter", "createdBefore", "maxResults", "pageToken"}, arrayQuery: []string{"participants"}, required: []string{"phoneNumberId", "participants"}},
	"quo.get_message":        {path: "/v1/messages/", pathKey: "id"},
	"quo.send_text_message":  {method: http.MethodPost, path: "/v1/messages", body: true},
}

func (e *quoExecutor) Execute(ctx context.Context, req contract.ExecuteRequest) (any, error) {
	route, ok := quoRoutes[req.ActionID]
	if !ok {
		return nil, contract.Errorf(contract.ErrActionNotFound, "Action %s is not supported.", req.ActionID)
	}
	auth, secret, err := providers.ResolveAPIKeySecret(req.Credentials, "Quo", providers.APIKeyHeader("Authorization", ""))
	if err != nil {
		return nil, err
	}
	input := req.Input
	if input == nil {
		input = map[string]any{}
	}
	for _, name := range route.required {
		if name == "participants" {
			if _, ok := input[name].([]any); !ok {
				return nil, contract.Errorf(contract.ErrInvalidInput, "%s must be an array.", name)
			}
			continue
		}
		if _, err := providers.ProviderInputString(input, name); err != nil {
			return nil, err
		}
	}
	path := route.path
	if route.pathKey != "" {
		id, err := providers.ProviderInputString(input, route.pathKey)
		if err != nil {
			return nil, err
		}
		path += providers.JSEncode(id)
	}
	query := url.Values{}
	for _, key := range route.query {
		value, present := input[key]
		if !present || value == nil {
			continue
		}
		if key == "maxResults" {
			if n, ok := providers.ProviderInteger(value); ok {
				query.Set(key, strconv.Itoa(n))
				continue
			}
		}
		query.Set(key, providers.ProviderStringValue(value))
	}
	for _, key := range route.arrayQuery {
		list, ok := input[key].([]any)
		if !ok {
			continue
		}
		for _, item := range list {
			text, err := providers.ProviderInputString(map[string]any{"item": item}, "item")
			if err != nil {
				return nil, contract.Errorf(contract.ErrInvalidInput, "%s must contain non-empty strings.", key)
			}
			query.Add(key, text)
		}
	}
	target := e.baseURL + path
	if len(query) > 0 {
		target += "?" + query.Encode()
	}
	call := providers.ProviderCall{
		Method:  route.method,
		URL:     target,
		Headers: map[string]string{"Authorization": auth.HeaderValue, "content-type": "application/json"},
	}
	if call.Method == "" {
		call.Method = http.MethodGet
	}
	if route.body {
		body := map[string]any{}
		for key, value := range input {
			if route.omitIDInBody && key == "id" {
				continue
			}
			if value != nil {
				body[key] = value
			}
		}
		call.Body = body
	}
	raw, status, err := providers.DoProviderCall(ctx, e.client, call)
	if err != nil {
		return nil, providers.ProviderRedactAll(err, secret)
	}
	payload, _ := providers.ProviderJSONValue(raw)
	if status < 200 || status >= 300 {
		return nil, providers.ProviderRedactError(quoStatusError(status, payload), secret)
	}
	record, ok := payload.(map[string]any)
	if !ok {
		if payload == nil {
			return map[string]any{"data": nil}, nil
		}
		return nil, contract.Errorf(contract.ErrProviderRequest, "Quo returned an invalid JSON payload.")
	}
	return record, nil
}

func quoStatusError(status int, payload any) error {
	message := providers.ProviderErrorMessage(payload)
	if status == http.StatusTooManyRequests {
		return providers.ProviderStatusError(http.StatusTooManyRequests, message)
	}
	if status == http.StatusBadRequest || status == http.StatusUnauthorized || status == http.StatusNotFound {
		return contract.Errorf(contract.ErrInvalidInput, "%s", message)
	}
	if status == http.StatusPaymentRequired || status == http.StatusForbidden || status >= 500 {
		return providers.ProviderStatusError(http.StatusBadGateway, message)
	}
	return providers.ProviderStatusError(status, message)
}
