package marketing

import (
	"context"
	"net/http"
	"net/url"
	"strings"

	"app/services/contract"
	"app/services/providers"
)

const shortenRestBaseURL = "https://api.shorten.rest"

type shortenRestExecutor struct {
	client  *http.Client
	baseURL string
}

func NewShortenRestExecutor() *shortenRestExecutor {
	return &shortenRestExecutor{client: http.DefaultClient, baseURL: shortenRestBaseURL}
}

func (e *shortenRestExecutor) Execute(ctx context.Context, req contract.ExecuteRequest) (any, error) {
	auth, secret, err := providers.ResolveAPIKeySecret(req.Credentials, "Shorten.REST", providers.APIKeyHeader("x-api-key", ""))
	if err != nil {
		return nil, err
	}
	input := req.Input
	if input == nil {
		input = map[string]any{}
	}
	method := http.MethodGet
	path := "/aliases"
	query := url.Values{}
	var body any
	switch req.ActionID {
	case "shorten_rest.create_alias", "shorten_rest.update_alias", "shorten_rest.get_alias", "shorten_rest.delete_alias":
		if req.ActionID == "shorten_rest.create_alias" {
			method = http.MethodPost
		} else if req.ActionID == "shorten_rest.update_alias" {
			method = http.MethodPut
		} else if req.ActionID == "shorten_rest.delete_alias" {
			method = http.MethodDelete
		}
		shortenRestSetQuery(query, "domainName", input["domainName"])
		shortenRestSetQuery(query, "aliasName", input["aliasName"])
		if method == http.MethodPost || method == http.MethodPut {
			payload := map[string]any{}
			if list, ok := input["destinations"].([]any); ok {
				items := []any{}
				for _, item := range list {
					entry, _ := item.(map[string]any)
					items = append(items, providers.ProviderCompactMap(map[string]any{
						"url": entry["url"], "country": entry["country"], "os": entry["os"],
					}))
				}
				payload["destinations"] = items
			}
			if list, ok := input["metatags"].([]any); ok {
				items := []any{}
				for _, item := range list {
					entry, _ := item.(map[string]any)
					items = append(items, providers.ProviderCompactMap(map[string]any{
						"name": entry["name"], "content": entry["content"],
					}))
				}
				payload["metatags"] = items
			}
			if list, ok := input["snippets"].([]any); ok {
				items := []any{}
				for _, item := range list {
					entry, _ := item.(map[string]any)
					items = append(items, providers.ProviderCompactMap(map[string]any{
						"id": entry["id"], "parameters": entry["parameters"],
					}))
				}
				payload["snippets"] = items
			}
			body = payload
		}
	case "shorten_rest.list_aliases":
		path = "/aliases/all"
		shortenRestListQuery(query, input, true)
	case "shorten_rest.list_clicks":
		path = "/clicks"
		shortenRestListQuery(query, input, false)
	default:
		return nil, contract.Errorf(contract.ErrActionNotFound, "Action %s is not supported.", req.ActionID)
	}
	target := strings.TrimRight(e.baseURL, "/") + path
	if len(query) > 0 {
		target += "?" + query.Encode()
	}
	headers := map[string]string{"x-api-key": auth.HeaderValue, "accept": "application/json"}
	if body != nil {
		headers["content-type"] = "application/json"
	}
	raw, status, err := providers.DoProviderCall(ctx, e.client, providers.ProviderCall{
		Method: method, URL: target, Headers: headers, Body: body,
	})
	if err != nil {
		return nil, providers.ProviderRedactError(err, secret)
	}
	payload, _ := providers.ProviderJSONValue(raw)
	if status < 200 || status >= 300 {
		return nil, providers.ProviderRedactError(shortenRestStatusError(status, payload), secret)
	}
	if req.ActionID == "shorten_rest.update_alias" || req.ActionID == "shorten_rest.delete_alias" {
		return map[string]any{"success": true}, nil
	}
	if req.ActionID == "shorten_rest.get_alias" {
		if payload == nil {
			return map[string]any{"alias": nil}, nil
		}
		return map[string]any{"alias": payload}, nil
	}
	if record, ok := payload.(map[string]any); ok {
		return record, nil
	}
	return nil, contract.Errorf(contract.ErrProviderRequest, "Shorten.REST returned an invalid JSON payload.")
}

func shortenRestSetQuery(query url.Values, key string, value any) {
	if value == nil {
		return
	}
	if text := providers.ProviderStringValue(value); text != "" {
		query.Set(key, text)
	}
}

func shortenRestListQuery(query url.Values, input map[string]any, withDomain bool) {
	if withDomain {
		shortenRestSetQuery(query, "domainName", input["domainName"])
	}
	shortenRestSetQuery(query, "continueFrom", input["continueFrom"])
	shortenRestSetQuery(query, "limit", input["limit"])
}

func shortenRestStatusError(status int, payload any) error {
	message := providers.ProviderErrorMessage(payload)
	if status == http.StatusTooManyRequests {
		return &contract.RuntimeError{Code: "rate_limited", Status: http.StatusTooManyRequests, Message: message}
	}
	if status == http.StatusBadRequest || status == http.StatusNotFound || status == http.StatusConflict || status == http.StatusUnprocessableEntity {
		return contract.Errorf(contract.ErrInvalidInput, "%s", message)
	}
	return providers.ProviderStatusError(status, message)
}
