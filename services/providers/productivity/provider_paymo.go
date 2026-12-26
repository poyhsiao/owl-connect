package productivity

import (
	"context"
	"encoding/base64"
	"net/http"
	"net/url"
	"strconv"

	"app/services/contract"
	"app/services/providers"
)

const paymoAPIBaseURL = "https://app.paymoapp.com/api"

type paymoExecutor struct {
	client  *http.Client
	baseURL string
}

func NewPaymoExecutor() *paymoExecutor {
	return &paymoExecutor{client: http.DefaultClient, baseURL: paymoAPIBaseURL}
}

type paymoRoute struct {
	method string
	path   string
	id     bool
	body   bool
	query  []string
}

var paymoRoutes = map[string]paymoRoute{
	"paymo.get_current_user": {path: "/me"},
	"paymo.list_clients":     {path: "/clients", query: []string{"where", "include", "partial_include"}},
	"paymo.get_client":       {path: "/clients/", id: true, query: []string{"include", "partial_include"}},
	"paymo.create_client":    {method: http.MethodPost, path: "/clients", body: true},
	"paymo.update_client":    {method: http.MethodPut, path: "/clients/", id: true, body: true},
	"paymo.delete_client":    {method: http.MethodDelete, path: "/clients/", id: true},
	"paymo.list_projects":    {path: "/projects", query: []string{"where", "include", "partial_include"}},
	"paymo.get_project":      {path: "/projects/", id: true, query: []string{"include", "partial_include"}},
	"paymo.create_project":   {method: http.MethodPost, path: "/projects", body: true},
	"paymo.update_project":   {method: http.MethodPut, path: "/projects/", id: true, body: true},
	"paymo.delete_project":   {method: http.MethodDelete, path: "/projects/", id: true},
	"paymo.list_tasks":       {path: "/tasks", query: []string{"where", "include", "partial_include"}},
	"paymo.get_task":         {path: "/tasks/", id: true, query: []string{"include", "partial_include"}},
	"paymo.create_task":      {method: http.MethodPost, path: "/tasks", body: true},
	"paymo.update_task":      {method: http.MethodPut, path: "/tasks/", id: true, body: true},
	"paymo.delete_task":      {method: http.MethodDelete, path: "/tasks/", id: true},
}

func (e *paymoExecutor) Execute(ctx context.Context, req contract.ExecuteRequest) (any, error) {
	route, ok := paymoRoutes[req.ActionID]
	if !ok {
		return nil, contract.Errorf(contract.ErrActionNotFound, "Action %s is not supported.", req.ActionID)
	}
	_, secret, err := providers.ResolveAPIKeySecret(req.Credentials, "Paymo", providers.APIKeyHeader("Authorization", ""))
	if err != nil {
		return nil, err
	}
	input := req.Input
	if input == nil {
		input = map[string]any{}
	}
	query := url.Values{}
	for _, key := range route.query {
		if value, present := input[key]; present && value != nil {
			query.Set(key, providers.ProviderStringValue(value))
		}
	}
	path := route.path
	if route.id {
		id, err := providers.ProviderRequiredInt(input, "id")
		if err != nil {
			return nil, err
		}
		path += strconv.Itoa(id)
	}
	target := e.baseURL + path
	if encoded := query.Encode(); encoded != "" {
		target += "?" + encoded
	}
	method := route.method
	if method == "" {
		method = http.MethodGet
	}
	headers := map[string]string{
		"Authorization": "Basic " + base64.StdEncoding.EncodeToString([]byte(secret+":x")),
		"accept":        "application/json",
		"content-type":  "application/json",
	}
	var body any
	if route.body {
		data, ok := input["data"].(map[string]any)
		if !ok {
			return nil, contract.Errorf(contract.ErrInvalidInput, "data must be an object.")
		}
		body = data
	}
	raw, status, err := providers.DoProviderCall(ctx, e.client, providers.ProviderCall{
		Method: method, URL: target, Headers: headers, Body: body,
	})
	if err != nil {
		return nil, providers.ProviderRedactAll(err, secret)
	}
	payload, _ := providers.ProviderJSONValue(raw)
	if status < 200 || status >= 300 {
		return nil, providers.ProviderRedactError(paymoStatusError(status, payload), secret)
	}
	if req.ActionID == "paymo.get_current_user" {
		if record, ok := payload.(map[string]any); ok {
			return map[string]any{"user": record}, nil
		}
	}
	if record, ok := payload.(map[string]any); ok {
		return record, nil
	}

	return map[string]any{"result": payload}, nil
}

func paymoStatusError(status int, payload any) error {
	message := providers.ProviderErrorMessage(payload)
	if status == http.StatusBadRequest || status == http.StatusNotFound || status == http.StatusUnprocessableEntity {
		return contract.Errorf(contract.ErrInvalidInput, "%s", message)
	}

	return providers.ProviderStatusError(status, message)
}
