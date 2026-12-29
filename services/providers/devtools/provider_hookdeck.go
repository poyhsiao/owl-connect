package devtools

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
	hookdeckDefaultBaseURL = "https://api.hookdeck.com"
	hookdeckAPIPrefix      = "/2025-07-01"
)

type hookdeckExecutor struct {
	client  *http.Client
	baseURL string
}

func NewHookdeckExecutor() *hookdeckExecutor {
	return &hookdeckExecutor{client: http.DefaultClient, baseURL: hookdeckDefaultBaseURL}
}

func (e *hookdeckExecutor) Execute(ctx context.Context, req contract.ExecuteRequest) (any, error) {
	auth, secret, err := providers.ResolveAPIKeySecret(req.Credentials, "Hookdeck", providers.APIKeyHeader("Authorization", "Bearer "))
	if err != nil {
		return nil, err
	}

	action := strings.TrimPrefix(req.ActionID, "hookdeck.")
	parts := strings.SplitN(action, "_", 2)
	if len(parts) != 2 {
		return nil, contract.Errorf(contract.ErrActionNotFound, "Action %s is not supported.", req.ActionID)
	}
	verb, name := parts[0], parts[1]
	resource := strings.TrimSuffix(name, "s")
	if !(verb == "list" || verb == "get" || verb == "create" || verb == "update" || verb == "delete") {
		return nil, contract.Errorf(contract.ErrActionNotFound, "Action %s is not supported.", req.ActionID)
	}
	plural := resource + "s"
	path := "/" + plural
	key := plural
	switch resource {
	case "connection", "source", "destination":
	default:
		return nil, contract.Errorf(contract.ErrActionNotFound, "Action %s is not supported.", req.ActionID)
	}

	method := http.MethodGet
	query := url.Values{}
	var body any
	switch verb {
	case "get", "update", "delete":
		idField := resource + "Id"
		id, err := providers.ProviderInputString(req.Input, idField)
		if err != nil {
			return nil, err
		}
		path += "/" + providers.JSEncode(id)
		if verb == "update" {
			method = http.MethodPut
			body = hookdeckBody(resource, req.Input)
		} else if verb == "delete" {
			method = http.MethodDelete
		}
	case "create":
		method = http.MethodPost
		body = hookdeckBody(resource, req.Input)
	case "list":
		for _, field := range []string{"id", "name", "next", "prev", "orderBy", "dir", "sourceId", "destinationId", "fullName"} {
			if value := providers.ProviderOptionalString(req.Input, field); value != "" {
				upstream := map[string]string{"orderBy": "order_by", "sourceId": "source_id", "destinationId": "destination_id", "fullName": "full_name"}[field]
				if upstream == "" {
					upstream = field
				}
				query.Set(upstream, value)
			}
		}
		if value, ok, err := providers.OptionalBool(req.Input, "disabled"); err != nil {
			return nil, err
		} else if ok {
			query.Set("disabled", strconv.FormatBool(value))
		}
		if value, ok, err := providers.ProviderOptionalInt(req.Input, "limit"); err != nil {
			return nil, err
		} else if ok {
			query.Set("limit", providers.ProviderStringValue(float64(value)))
		}
	}

	target := strings.TrimRight(e.baseURL, "/") + hookdeckAPIPrefix + path
	if encoded := query.Encode(); encoded != "" {
		target += "?" + encoded
	}
	payload, err := providers.APIKeyCall(ctx, e.client, "Hookdeck", auth, secret, providers.ProviderCall{
		Method: method, URL: target, Body: body,
	})
	if err != nil {
		return nil, err
	}

	if verb == "delete" {
		object, _ := payload.(map[string]any)
		if object == nil {
			object = map[string]any{}
		}
		return map[string]any{"deleted": true, "raw": object}, nil
	}
	if verb == "list" {
		object, ok := payload.(map[string]any)
		if !ok {
			return nil, contract.Errorf(contract.ErrProviderRequest, "Hookdeck list response must be an object.")
		}
		models, _ := object["models"].([]any)
		if models == nil {
			models = []any{}
		}
		count := len(models)
		if value, ok := providers.ProviderInteger(object["count"]); ok {
			count = value
		}
		pagination := object["pagination"]
		if pagination == nil {
			pagination = map[string]any{}
		}
		return map[string]any{key: models, "count": count, "pagination": pagination, "raw": object}, nil
	}
	object, ok := payload.(map[string]any)
	if !ok {
		return nil, contract.Errorf(contract.ErrProviderRequest, "Hookdeck response must be an object.")
	}
	return map[string]any{resource: object, "raw": object}, nil
}

func hookdeckBody(resource string, input map[string]any) map[string]any {
	allowed := map[string][]string{
		"connection":  {"name", "description", "source_id", "destination_id", "source", "destination", "rules"},
		"source":      {"name", "description", "type", "config"},
		"destination": {"name", "description", "type", "config"},
	}[resource]
	body := map[string]any{}
	for _, key := range allowed {
		if value, exists := input[key]; exists && value != nil {
			body[key] = value
		}
	}

	return body
}
