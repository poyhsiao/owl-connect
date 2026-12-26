package productivity

import (
	"context"
	"net/http"
	"net/url"
	"strings"

	"app/services/contract"
	"app/services/providers"
)

const parmaAPIBaseURL = "https://app.parma.ai"

type parmaExecutor struct {
	client  *http.Client
	baseURL string
}

func NewParmaExecutor() *parmaExecutor {
	return &parmaExecutor{client: http.DefaultClient, baseURL: parmaAPIBaseURL}
}

type parmaRoute struct {
	method  string
	path    string
	query   []string
	body    []string
	deleted bool
}

var parmaRoutes = map[string]parmaRoute{
	"parma.list_deals":                     {path: "/api/v1/deals", query: []string{"page"}},
	"parma.get_deal":                       {path: "/api/v1/deals/{id}"},
	"parma.list_groups":                    {path: "/api/v1/groups", query: []string{"query"}},
	"parma.list_notes":                     {path: "/api/v1/notes", query: []string{"page"}},
	"parma.create_note":                    {method: http.MethodPost, path: "/api/v1/notes", body: []string{"datetime", "relationship_ids", "body"}},
	"parma.update_note":                    {method: http.MethodPatch, path: "/api/v1/notes/{id}", body: []string{"datetime", "relationship_ids", "body"}},
	"parma.list_pipelines":                 {path: "/api/v1/pipelines"},
	"parma.get_pipeline":                   {path: "/api/v1/pipelines/{id}"},
	"parma.list_relationship_groups":       {path: "/api/v1/relationships/{relationship_id}/groups"},
	"parma.add_relationship_to_group":      {method: http.MethodPost, path: "/api/v1/relationships/{relationship_id}/groups", body: []string{"group_id"}},
	"parma.remove_relationship_from_group": {method: http.MethodDelete, path: "/api/v1/relationships/{relationship_id}/groups/{relationship_group_id}", deleted: true},
	"parma.list_relationship_notes":        {path: "/api/v1/relationships/{relationship_id}/notes", query: []string{"page"}},
	"parma.list_relationships":             {path: "/api/v1/relationships", query: []string{"name", "type", "page", "schedulinglink", "linkedin", "instagram", "twitter", "telegram", "sms", "phone", "whatsapp", "email"}},
	"parma.create_relationship":            {method: http.MethodPost, path: "/api/v1/relationships", body: []string{"name", "type", "company_id", "group_ids", "about"}},
	"parma.get_relationship":               {path: "/api/v1/relationships/{id}"},
	"parma.update_relationship":            {method: http.MethodPatch, path: "/api/v1/relationships/{id}", body: []string{"name", "type", "company_id", "group_ids", "about", "properties"}},
	"parma.delete_relationship":            {method: http.MethodDelete, path: "/api/v1/relationships/{id}", deleted: true},
	"parma.list_stages":                    {path: "/api/v1/stages"},
	"parma.get_stage":                      {path: "/api/v1/stages/{id}"},
	"parma.list_users":                     {path: "/api/v1/users"},
	"parma.get_user":                       {path: "/api/v1/users/{id}"},
	"parma.get_current_user":               {path: "/api/v1/users/me"},
}

func (e *parmaExecutor) Execute(ctx context.Context, req contract.ExecuteRequest) (any, error) {
	route, ok := parmaRoutes[req.ActionID]
	if !ok {
		return nil, contract.Errorf(contract.ErrActionNotFound, "Action %s is not supported.", req.ActionID)
	}
	auth, secret, err := providers.ResolveAPIKeySecret(req.Credentials, "Parma", providers.APIKeyHeader("Authorization", "Bearer "))
	if err != nil {
		return nil, err
	}
	input := req.Input
	if input == nil {
		input = map[string]any{}
	}
	path := route.path
	for _, key := range []string{"id", "relationship_id", "relationship_group_id"} {
		placeholder := "{" + key + "}"
		if strings.Contains(path, placeholder) {
			value, err := providers.ProviderInputString(input, key)
			if err != nil {
				return nil, err
			}
			path = strings.ReplaceAll(path, placeholder, providers.JSEncode(value))
		}
	}
	query := url.Values{}
	for _, key := range route.query {
		if value, present := input[key]; present && value != nil {
			query.Set(key, providers.ProviderStringValue(value))
		}
	}
	target := e.baseURL + path
	if encoded := query.Encode(); encoded != "" {
		target += "?" + encoded
	}
	method := route.method
	if method == "" {
		method = http.MethodGet
	}
	headers := map[string]string{auth.HeaderName: auth.HeaderValue, "accept": "application/json"}
	var body any
	if len(route.body) > 0 {
		payload := map[string]any{}
		for _, key := range route.body {
			if value, present := input[key]; present && value != nil {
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
		return nil, providers.ProviderRedactAll(err, secret)
	}
	payload, _ := providers.ProviderJSONValue(raw)
	if status < 200 || status >= 300 {
		return nil, providers.ProviderRedactError(providers.ProviderStatusError(status, providers.ProviderErrorMessage(payload)), secret)
	}
	if route.deleted {
		return map[string]any{"deleted": true}, nil
	}
	if record, ok := payload.(map[string]any); ok {
		return record, nil
	}

	return map[string]any{"result": payload}, nil
}
