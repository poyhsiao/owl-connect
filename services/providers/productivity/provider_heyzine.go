package productivity

import (
	"context"
	"net/http"
	"net/url"
	"strings"

	"app/services/contract"
	"app/services/providers"
)

const heyzineDefaultBaseURL = "https://heyzine.com"

type heyzineExecutor struct {
	client  *http.Client
	baseURL string
}

func NewHeyzineExecutor() *heyzineExecutor {
	return &heyzineExecutor{client: http.DefaultClient, baseURL: heyzineDefaultBaseURL}
}

func (e *heyzineExecutor) Execute(ctx context.Context, req contract.ExecuteRequest) (any, error) {
	action := strings.TrimPrefix(req.ActionID, "heyzine.")
	auth, secret, err := providers.ResolveAPIKeySecret(req.Credentials, "Heyzine", providers.APIKeyHeader("Authorization", "Bearer "))
	if err != nil {
		return nil, err
	}

	method := http.MethodGet
	var path string
	query := url.Values{}
	var body any
	switch action {
	case "list_flipbooks":
		path = "/api1/flipbook-list"
	case "get_flipbook":
		path = "/api1/flipbook-get"
		id, err := providers.ProviderInputString(req.Input, "id")
		if err != nil {
			return nil, err
		}
		query.Set("id", id)
	case "delete_flipbook":
		method, path = http.MethodPost, "/api1/flipbook-delete"
		id, err := providers.ProviderInputString(req.Input, "id")
		if err != nil {
			return nil, err
		}
		body = map[string]any{"id": id}
	case "list_bookshelves":
		path = "/api1/bookshelf-list"
	case "list_bookshelf_flipbooks":
		path = "/api1/bookshelf-get"
		id, err := providers.ProviderInputString(req.Input, "id")
		if err != nil {
			return nil, err
		}
		query.Set("id", id)
	case "add_flipbook_to_bookshelf":
		method, path = http.MethodPost, "/api1/bookshelf-add"
		id, err := providers.ProviderInputString(req.Input, "id")
		if err != nil {
			return nil, err
		}
		flipbookID, err := providers.ProviderInputString(req.Input, "flipbook_id")
		if err != nil {
			return nil, err
		}
		payload := map[string]any{"id": id, "flipbook_id": flipbookID}
		if position, ok, err := providers.ProviderOptionalInt(req.Input, "position"); err != nil {
			return nil, err
		} else if ok {
			payload["position"] = position
		}
		body = payload
	case "remove_flipbook_from_bookshelf":
		method, path = http.MethodPost, "/api1/bookshelf-remove"
		id, err := providers.ProviderInputString(req.Input, "id")
		if err != nil {
			return nil, err
		}
		flipbookID, err := providers.ProviderInputString(req.Input, "flipbook_id")
		if err != nil {
			return nil, err
		}
		body = map[string]any{"id": id, "flipbook_id": flipbookID}
	case "set_flipbook_social_data", "set_bookshelf_social_data":
		method = http.MethodPost
		if action == "set_flipbook_social_data" {
			path = "/api1/flipbook-social"
		} else {
			path = "/api1/bookshelf-social"
		}
		id, err := providers.ProviderInputString(req.Input, "id")
		if err != nil {
			return nil, err
		}
		payload := map[string]any{"id": id}
		hasData := false
		for _, key := range []string{"title", "description", "thumbnail"} {
			if value := providers.ProviderOptionalString(req.Input, key); value != "" {
				payload[key] = value
				hasData = true
			}
		}
		if !hasData {
			return nil, contract.Errorf(contract.ErrInvalidInput, "At least one of title, description, or thumbnail is required.")
		}
		body = payload
	default:
		return nil, contract.Errorf(contract.ErrActionNotFound, "Action %s is not supported.", req.ActionID)
	}

	target := strings.TrimRight(e.baseURL, "/") + path
	if encoded := query.Encode(); encoded != "" {
		target += "?" + encoded
	}
	raw, status, err := providers.DoProviderCall(ctx, e.client, providers.ProviderCall{
		Method: method, URL: target, Body: body,
		Headers: map[string]string{auth.HeaderName: auth.HeaderValue},
	})
	if err != nil {
		return nil, providers.ProviderRedactError(err, secret)
	}
	payload, err := providers.ProviderJSONValue(raw)
	if err != nil {
		return nil, providers.ProviderRedactError(err, secret)
	}
	if record, ok := payload.(map[string]any); ok && record["success"] == false {
		status := http.StatusBadRequest
		if code, ok := providers.ProviderInteger(record["code"]); ok && code >= 400 {
			status = code
		}
		message := providers.APIKeyErrorMessage(raw, status)
		return nil, providers.ProviderRedactError(heyzineStatusError(status, message), secret)
	}
	if status < 200 || status >= 300 {
		return nil, providers.ProviderRedactError(heyzineStatusError(status, providers.APIKeyErrorMessage(raw, status)), secret)
	}

	switch action {
	case "list_flipbooks", "list_bookshelves", "list_bookshelf_flipbooks":
		items, ok := payload.([]any)
		if !ok {
			return nil, contract.Errorf(contract.ErrProviderRequest, "Heyzine response must be an array.")
		}
		key := map[string]string{
			"list_flipbooks":           "flipbooks",
			"list_bookshelves":         "bookshelves",
			"list_bookshelf_flipbooks": "flipbooks",
		}[action]
		return map[string]any{key: items}, nil
	case "get_flipbook":
		record, ok := payload.(map[string]any)
		if !ok {
			return nil, contract.Errorf(contract.ErrProviderRequest, "Heyzine flipbook response must be an object.")
		}
		return map[string]any{"flipbook": record}, nil
	default:
		record, ok := payload.(map[string]any)
		if !ok {
			return nil, contract.Errorf(contract.ErrProviderRequest, "Heyzine operation response must be an object.")
		}
		return record, nil
	}
}

func heyzineStatusError(status int, message string) error {
	if status == http.StatusTooManyRequests {
		return providers.ProviderStatusError(http.StatusTooManyRequests, message)
	}

	return providers.ProviderStatusError(status, message)
}
