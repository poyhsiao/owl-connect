package devtools

import (
	"context"
	"net/http"
	"net/url"
	"strconv"

	"app/services/contract"
	"app/services/providers"
)

const startonAPIBaseURL = "https://api.starton.com"

type startonExecutor struct {
	client  *http.Client
	baseURL string
}

func NewStartonExecutor() *startonExecutor {
	return &startonExecutor{client: http.DefaultClient, baseURL: startonAPIBaseURL}
}

func (e *startonExecutor) Execute(ctx context.Context, req contract.ExecuteRequest) (any, error) {
	apiKey, err := providers.ProviderAPIKey(req.Credentials, "Starton", true)
	if err != nil {
		return nil, err
	}
	input := req.Input
	if input == nil {
		input = map[string]any{}
	}
	method, path := http.MethodGet, ""
	query, body := url.Values{}, map[string]any{}
	switch req.ActionID {
	case "starton.list_pins":
		path = "/v3/ipfs/pin"
		for _, field := range []string{"cid", "name", "status"} {
			if value := providers.ProviderOptionalString(input, field); value != "" {
				query.Set(field, value)
			}
		}
		if value, ok, err := providers.ProviderOptionalBool(input, "includeDirectoryContent"); err != nil {
			return nil, err
		} else if ok {
			query.Set("includeDirectoryContent", strconv.FormatBool(value))
		}
		for _, field := range []string{"limit", "page"} {
			if value, ok, err := providers.ProviderOptionalInt(input, field); err != nil {
				return nil, err
			} else if ok {
				query.Set(field, strconv.Itoa(value))
			}
		}
	case "starton.get_pin", "starton.delete_pin":
		id, err := providers.ProviderInputString(input, "id")
		if err != nil {
			return nil, err
		}
		path = "/v3/ipfs/pin/" + url.PathEscape(id)
		if req.ActionID == "starton.delete_pin" {
			method = http.MethodDelete
		} else if value, ok, err := providers.ProviderOptionalBool(input, "includeDirectoryContent"); err != nil {
			return nil, err
		} else if ok {
			query.Set("includeDirectoryContent", strconv.FormatBool(value))
		}
	case "starton.create_json_pin":
		method, path = http.MethodPost, "/v3/ipfs/json"
		name, err := providers.ProviderInputString(input, "name")
		if err != nil {
			return nil, err
		}
		content, ok, err := providers.ProviderOptionalObject(input, "content")
		if err != nil || !ok {
			return nil, contract.Errorf(contract.ErrInvalidInput, "content must be an object.")
		}
		body["name"], body["content"] = name, content
		if metadata, ok, err := providers.ProviderOptionalObject(input, "metadata"); err != nil {
			return nil, err
		} else if ok {
			body["metadata"] = metadata
		}
	case "starton.pin_existing_file":
		method, path = http.MethodPost, "/v3/ipfs/pin"
		cid, err := providers.ProviderInputString(input, "cid")
		if err != nil {
			return nil, err
		}
		body["cid"] = cid
		for _, field := range []string{"name", "metadata"} {
			if value := input[field]; value != nil {
				body[field] = value
			}
		}
	default:
		return nil, contract.Errorf(contract.ErrActionNotFound, "Action %s is not supported.", req.ActionID)
	}

	endpoint := e.baseURL + path
	if len(query) > 0 {
		endpoint += "?" + query.Encode()
	}
	headers := map[string]string{"x-api-key": apiKey, "accept": "application/json"}
	if method == http.MethodPost {
		headers["content-type"] = "application/json"
	}
	var payload any
	if len(body) > 0 {
		payload = body
	}
	raw, status, err := providers.DoProviderCall(ctx, e.client, providers.ProviderCall{
		Method: method, URL: endpoint, Body: payload, Headers: headers,
	})
	if err != nil {
		return nil, providers.ProviderRedactError(err, apiKey)
	}
	if status < 200 || status >= 300 {
		message := providers.ProviderJSONErrorMessage(raw, "message", "errorCode")
		if message == "" {
			message = "Starton request failed with " + strconv.Itoa(status) + "."
		}
		return nil, providers.ProviderRedactError(providers.ProviderStatusError(status, message), apiKey)
	}
	value, err := providers.ProviderJSONValue(raw)
	if err != nil {
		return nil, err
	}
	switch req.ActionID {
	case "starton.list_pins":
		root, ok := value.(map[string]any)
		if !ok {
			return nil, contract.Errorf(contract.ErrProviderRequest, "Starton list pins response must be an object.")
		}
		items, _ := root["items"].([]any)
		return map[string]any{"pins": startonPins(items), "pagination": root["meta"]}, nil
	case "starton.get_pin", "starton.create_json_pin", "starton.pin_existing_file":
		record, ok := value.(map[string]any)
		if !ok {
			return nil, contract.Errorf(contract.ErrProviderRequest, "Starton pin response must be an object.")
		}
		return map[string]any{"pin": record}, nil
	case "starton.delete_pin":
		deleted, _ := value.(bool)
		return map[string]any{"deleted": deleted || value == nil}, nil
	}
	return value, nil
}

func startonPins(items []any) []any {
	out := make([]any, 0, len(items))
	for _, item := range items {
		if record, ok := item.(map[string]any); ok {
			out = append(out, record)
		}
	}
	return out
}
