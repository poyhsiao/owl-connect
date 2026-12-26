package marketing

import (
	"context"
	"net/http"
	"net/url"
	"strconv"

	"app/services/contract"
	"app/services/providers"
)

const salesflareAPIBaseURL = "https://api.salesflare.com"

type salesflareExecutor struct {
	client  *http.Client
	baseURL string
}

func NewSalesflareExecutor() *salesflareExecutor {
	return &salesflareExecutor{client: http.DefaultClient, baseURL: salesflareAPIBaseURL}
}

type salesflareRoute struct {
	method    string
	path      string
	output    string
	idKey     string
	omitID    bool
	listQuery bool
}

var salesflareRoutes = map[string]salesflareRoute{
	"salesflare.get_current_user":   {path: "/me", output: "user"},
	"salesflare.list_accounts":      {path: "/accounts", output: "accounts", listQuery: true},
	"salesflare.get_account":        {path: "/accounts/", output: "account", idKey: "id"},
	"salesflare.create_account":     {method: http.MethodPost, path: "/accounts", output: "account"},
	"salesflare.update_account":     {method: http.MethodPut, path: "/accounts/", output: "account", idKey: "account_id", omitID: true},
	"salesflare.list_contacts":      {path: "/contacts", output: "contacts", listQuery: true},
	"salesflare.create_contact":     {method: http.MethodPost, path: "/contacts", output: "contact"},
	"salesflare.get_contact":        {path: "/contacts/", output: "contact", idKey: "id"},
	"salesflare.update_contact":     {method: http.MethodPut, path: "/contacts/", output: "contact", idKey: "contact_id", omitID: true},
	"salesflare.list_opportunities": {path: "/opportunities", output: "opportunities", listQuery: true},
	"salesflare.get_opportunity":    {path: "/opportunities/", output: "opportunity", idKey: "id"},
	"salesflare.create_opportunity": {method: http.MethodPost, path: "/opportunities", output: "opportunity"},
	"salesflare.update_opportunity": {method: http.MethodPut, path: "/opportunities/", output: "opportunity", idKey: "id", omitID: true},
	"salesflare.list_tasks":         {path: "/tasks", output: "tasks", listQuery: true},
	"salesflare.create_task":        {method: http.MethodPost, path: "/tasks"},
	"salesflare.update_task":        {method: http.MethodPut, path: "/tasks/", idKey: "id", omitID: true},
}

var salesflareQueryKeys = map[string]bool{
	"search": true, "details": true, "name": true, "id": true, "email": true,
	"phone_number": true, "domain": true, "account": true, "includeArchived": true,
	"type": true, "status": true, "stage": true, "owner": true, "min_value": true,
	"max_value": true, "closed": true, "done": true, "hotness": true, "assignees": true,
	"limit": true, "offset": true, "order_by": true, "custom": true,
}

func (e *salesflareExecutor) Execute(ctx context.Context, req contract.ExecuteRequest) (any, error) {
	route, ok := salesflareRoutes[req.ActionID]
	if !ok {
		return nil, contract.Errorf(contract.ErrActionNotFound, "Action %s is not supported.", req.ActionID)
	}
	auth, secret, err := providers.ResolveAPIKeySecret(req.Credentials, "Salesflare", providers.APIKeyHeader("Authorization", "Bearer "))
	if err != nil {
		return nil, err
	}
	input := req.Input
	if input == nil {
		input = map[string]any{}
	}
	path := route.path
	if route.idKey != "" {
		id, ok, err := providers.ProviderOptionalInt(input, route.idKey)
		if err != nil || !ok || id < 1 {
			return nil, contract.Errorf(contract.ErrInvalidInput, "%s must be a positive integer.", route.idKey)
		}
		path += strconv.Itoa(id)
	}
	query := url.Values{}
	if route.listQuery {
		for key, value := range input {
			if !salesflareQueryKeys[key] || value == nil {
				continue
			}
			if items, ok := value.([]any); ok {
				for _, item := range items {
					query.Add(key, providers.ProviderStringValue(item))
				}
				continue
			}
			query.Set(key, providers.ProviderStringValue(value))
		}
	}
	call := providers.ProviderCall{
		Method:  route.method,
		URL:     providers.ProviderURL(e.baseURL, path, query),
		Headers: map[string]string{auth.HeaderName: auth.HeaderValue},
	}
	if call.Method == "" {
		call.Method = http.MethodGet
	}
	if call.Method == http.MethodPost || call.Method == http.MethodPut {
		body := map[string]any{}
		for key, value := range input {
			if route.omitID && key == route.idKey || key == "raw" || value == nil {
				continue
			}
			body[key] = value
		}
		if rawObject, ok, err := providers.ProviderOptionalObject(input, "raw"); err != nil {
			return nil, err
		} else if ok {
			for key, value := range rawObject {
				if _, exists := body[key]; !exists {
					body[key] = value
				}
			}
		}
		call.Body = body
	}
	raw, status, err := providers.DoProviderCall(ctx, e.client, call)
	if err != nil {
		return nil, providers.ProviderRedactError(err, secret)
	}
	payload, err := providers.ProviderJSONValue(raw)
	if err != nil {
		if status < 200 || status >= 300 {
			return nil, providers.ProviderRedactError(providers.ProviderUpstreamError(raw, status, secret, "Salesflare"), secret)
		}
		return nil, err
	}
	if status < 200 || status >= 300 {
		return nil, providers.ProviderRedactError(providers.ProviderUpstreamError(raw, status, secret, "Salesflare"), secret)
	}
	if route.output == "" {
		return payload, nil
	}
	return map[string]any{route.output: payload}, nil
}
