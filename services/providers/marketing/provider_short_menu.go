package marketing

import (
	"context"
	"net/http"
	"strings"

	"app/services/contract"
	"app/services/providers"
)

const shortMenuBaseURL = "https://api.shortmenu.com"

type shortMenuExecutor struct {
	client  *http.Client
	baseURL string
}

func NewShortMenuExecutor() *shortMenuExecutor {
	return &shortMenuExecutor{client: http.DefaultClient, baseURL: shortMenuBaseURL}
}

func (e *shortMenuExecutor) Execute(ctx context.Context, req contract.ExecuteRequest) (any, error) {
	auth, secret, err := providers.ResolveAPIKeySecret(req.Credentials, "Short Menu", providers.APIKeyHeader("x-api-key", ""))
	if err != nil {
		return nil, err
	}
	input := req.Input
	if input == nil {
		input = map[string]any{}
	}
	method := http.MethodPost
	path := "/links"
	var body any
	switch req.ActionID {
	case "short_menu.create_link":
		destination, err := providers.ProviderInputString(input, "destinationUrl")
		if err != nil {
			return nil, err
		}
		domain, err := providers.ProviderInputString(input, "domain")
		if err != nil {
			return nil, err
		}
		tags, hasTags, err := shortMenuTags(input)
		if err != nil {
			return nil, err
		}
		payload := map[string]any{"destinationUrl": destination, "domain": domain}
		if slug := providers.ProviderOptionalString(input, "slug"); slug != "" {
			payload["slug"] = slug
		}
		if hasTags {
			payload["tags"] = tags
		}
		body = payload
	case "short_menu.update_link":
		id, err := providers.ProviderInputString(input, "id")
		if err != nil {
			return nil, err
		}
		method = http.MethodPut
		path = "/links/" + providers.JSEncode(id)
		payload := map[string]any{}
		if destination := providers.ProviderOptionalString(input, "destinationUrl"); destination != "" {
			payload["destinationUrl"] = destination
		}
		if tags, hasTags, err := shortMenuTags(input); err != nil {
			return nil, err
		} else if hasTags {
			payload["tags"] = tags
		}
		body = payload
	case "short_menu.delete_link":
		id, err := providers.ProviderInputString(input, "id")
		if err != nil {
			return nil, err
		}
		method = http.MethodDelete
		path = "/links/" + providers.JSEncode(id)
	default:
		return nil, contract.Errorf(contract.ErrActionNotFound, "Action %s is not supported.", req.ActionID)
	}
	headers := map[string]string{"x-api-key": auth.HeaderValue, "accept": "application/json"}
	if body != nil {
		headers["content-type"] = "application/json"
	}
	raw, status, err := providers.DoProviderCall(ctx, e.client, providers.ProviderCall{
		Method: method, URL: strings.TrimRight(e.baseURL, "/") + path, Headers: headers, Body: body,
	})
	if err != nil {
		return nil, providers.ProviderRedactError(err, secret)
	}
	payload, _ := providers.ProviderJSONValue(raw)
	if status < 200 || status >= 300 {
		return nil, providers.ProviderRedactError(shortMenuStatusError(status, payload), secret)
	}
	if req.ActionID == "short_menu.delete_link" {
		id, _ := providers.ProviderInputString(input, "id")
		return map[string]any{"id": id, "deleted": true}, nil
	}
	record, ok := payload.(map[string]any)
	if !ok {
		return nil, providers.ProviderRedactError(contract.Errorf(contract.ErrProviderRequest, "Short Menu returned an invalid link object."), secret)
	}
	return record, nil
}

func shortMenuTags(input map[string]any) ([]any, bool, error) {
	value, present := input["tags"]
	if !present || value == nil {
		return nil, false, nil
	}
	list, ok := value.([]any)
	if !ok {
		return nil, false, contract.Errorf(contract.ErrInvalidInput, "tags must be an array.")
	}
	out := []any{}
	for i, item := range list {
		entry, ok := item.(map[string]any)
		if !ok {
			return nil, false, contract.Errorf(contract.ErrInvalidInput, "tags[%d] must be an object.", i)
		}
		name, ok := entry["name"].(string)
		if !ok || name == "" {
			return nil, false, contract.Errorf(contract.ErrInvalidInput, "tags[%d].name is required.", i)
		}
		clean := map[string]any{"name": name}
		if id, ok := entry["id"].(string); ok && id != "" {
			clean["id"] = id
		}
		out = append(out, clean)
	}
	return out, true, nil
}

func shortMenuStatusError(status int, payload any) error {
	message := providers.ProviderErrorMessage(payload)
	if record, ok := payload.(map[string]any); ok {
		if text, ok := record["errorDescription"].(string); ok && text != "" {
			message = text
		}
		if status == http.StatusBadRequest && providers.ProviderStringValue(record["code"]) == "LINK_LIMIT_REACHED" {
			return &contract.RuntimeError{Code: "rate_limited", Status: http.StatusTooManyRequests, Message: message}
		}
	}
	if status == http.StatusTooManyRequests {
		return &contract.RuntimeError{Code: "rate_limited", Status: http.StatusTooManyRequests, Message: message}
	}
	if status == http.StatusBadRequest || status == http.StatusNotFound {
		return contract.Errorf(contract.ErrInvalidInput, "%s", message)
	}
	return providers.ProviderStatusError(status, message)
}
