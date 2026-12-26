package marketing

import (
	"context"
	"net/http"
	"net/url"
	"strconv"
	"strings"

	"app/services/contract"
	"app/services/providers"
)

const rebrandlyAPIBaseURL = "https://api.rebrandly.com/v1"

type rebrandlyExecutor struct {
	client  *http.Client
	baseURL string
}

func NewRebrandlyExecutor() *rebrandlyExecutor {
	return &rebrandlyExecutor{client: http.DefaultClient, baseURL: rebrandlyAPIBaseURL}
}

type rebrandlyRoute struct {
	method    string
	path      string
	pathParam string
	query     []string
	body      []string
	require   []string
	listKey   string
	arrayKeys []string
	delete    bool
}

var rebrandlyRoutes = map[string]rebrandlyRoute{
	"rebrandly.get_account": {path: "/account"},
	"rebrandly.list_domains": {
		path: "/domains", listKey: "domains", arrayKeys: []string{"domains", "links", "data", "items"},
		query: []string{"limit", "orderBy", "orderDir", "last", "active", "verified", "type"},
	},
	"rebrandly.list_links": {
		path: "/links", listKey: "links", arrayKeys: []string{"links", "domains", "data", "items"},
		query: []string{"limit", "orderBy", "orderDir", "last", "domainId", "favourite", "status"},
	},
	"rebrandly.get_link": {path: "/links/", pathParam: "linkId"},
	"rebrandly.create_link": {
		method: http.MethodPost, path: "/links", require: []string{"workspaceId", "destination"},
		body: []string{"destination", "domainId", "slashtag", "title", "description"},
	},
	"rebrandly.update_link": {
		method: http.MethodPost, path: "/links/", pathParam: "linkId",
		body: []string{"destination", "slashtag", "title", "description"},
	},
	"rebrandly.delete_link": {method: http.MethodDelete, path: "/links/", pathParam: "linkId", delete: true},
}

func (e *rebrandlyExecutor) Execute(ctx context.Context, req contract.ExecuteRequest) (any, error) {
	route, ok := rebrandlyRoutes[req.ActionID]
	if !ok {
		return nil, contract.Errorf(contract.ErrActionNotFound, "Action %s is not supported.", req.ActionID)
	}
	auth, secret, err := providers.ResolveAPIKeySecret(req.Credentials, "Rebrandly", providers.APIKeyHeader("apikey", ""))
	if err != nil {
		return nil, err
	}
	input := req.Input
	if input == nil {
		input = map[string]any{}
	}
	for _, name := range route.require {
		if _, err := providers.ProviderInputString(input, name); err != nil {
			return nil, err
		}
	}
	path := route.path
	if route.pathParam != "" {
		id, err := providers.ProviderInputString(input, route.pathParam)
		if err != nil {
			return nil, err
		}
		path += providers.JSEncode(strings.TrimSpace(id))
	}
	query := url.Values{}
	for _, key := range route.query {
		if value, ok := input[key]; ok && value != nil {
			query.Set(key, providers.ProviderStringValue(value))
		}
	}
	target := e.baseURL + path
	if len(query) > 0 {
		target += "?" + query.Encode()
	}
	headers := map[string]string{auth.HeaderName: auth.HeaderValue}
	if workspaceID := providers.ProviderOptionalString(input, "workspaceId"); strings.TrimSpace(workspaceID) != "" {
		headers["Workspace"] = strings.TrimSpace(workspaceID)
	}
	method := route.method
	if method == "" {
		method = http.MethodGet
	}
	call := providers.ProviderCall{Method: method, URL: target, Headers: headers}
	if len(route.body) > 0 {
		body := map[string]any{}
		for _, key := range route.body {
			if value, ok := input[key]; ok {
				body[key] = value
			}
		}
		if req.ActionID == "rebrandly.update_link" && len(body) == 0 {
			return nil, contract.Errorf(contract.ErrInvalidInput, "At least one of destination, slashtag, title, or description is required.")
		}
		if len(body) > 0 {
			call.Body = body
			call.Headers["content-type"] = "application/json"
		}
	}

	raw, status, err := providers.DoProviderCall(ctx, e.client, call)
	if err != nil {
		return nil, providers.ProviderRedactAll(err, secret)
	}
	payload, parseErr := providers.ProviderJSONValue(raw)
	if status < 200 || status >= 300 {
		return nil, providers.ProviderRedactError(rebrandlyStatusError(status, payload), secret)
	}
	if parseErr != nil {
		return nil, providers.ProviderRedactError(parseErr, secret)
	}
	if route.delete {
		if payload == nil {
			return map[string]any{"deleted": map[string]any{"id": input["linkId"], "status": "deleted"}}, nil
		}
		object, _ := payload.(map[string]any)
		if object == nil {
			object = map[string]any{}
		}
		return map[string]any{"deleted": object}, nil
	}
	if route.listKey != "" {
		items, ok := payload.([]any)
		if !ok {
			if record, isObject := payload.(map[string]any); isObject {
				for _, key := range route.arrayKeys {
					if value, found := record[key].([]any); found {
						items, ok = value, true
						break
					}
				}
			}
		}
		if !ok {
			items = []any{}
		}
		return map[string]any{route.listKey: items}, nil
	}
	object, ok := payload.(map[string]any)
	if !ok {
		object = map[string]any{}
	}
	if req.ActionID == "rebrandly.get_account" {
		return map[string]any{"account": object}, nil
	}

	return map[string]any{"link": object}, nil
}

func rebrandlyStatusError(status int, payload any) error {
	message := ""
	if record, ok := payload.(map[string]any); ok {
		if errors, ok := record["errors"].([]any); ok && len(errors) > 0 {
			if first, ok := errors[0].(map[string]any); ok {
				message, _ = first["message"].(string)
			}
		}
		for _, key := range []string{"message", "code", "error"} {
			if message != "" {
				break
			}
			message, _ = record[key].(string)
		}
	}
	if message == "" {
		message = "Rebrandly request failed with HTTP " + strconv.Itoa(status) + "."
	}
	if status == http.StatusNotFound {
		status = http.StatusBadRequest
	}

	return providers.ProviderStatusError(status, message)
}
