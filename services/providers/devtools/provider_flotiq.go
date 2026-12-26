package devtools

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/url"
	"strconv"
	"strings"

	"app/services/contract"
	"app/services/providers"
)

const flotiqBaseURL = "https://api.flotiq.com"

type flotiqExecutor struct {
	client  *http.Client
	baseURL string
}

func NewFlotiqExecutor() *flotiqExecutor {
	return &flotiqExecutor{client: http.DefaultClient, baseURL: flotiqBaseURL}
}

func (e *flotiqExecutor) Execute(ctx context.Context, req contract.ExecuteRequest) (any, error) {
	switch req.ActionID {
	case "flotiq.get_content_type", "flotiq.list_content_objects", "flotiq.create_content_object",
		"flotiq.delete_content_object", "flotiq.update_content_object", "flotiq.get_content_object":
	default:
		return nil, contract.Errorf(contract.ErrActionNotFound, "Action %s is not supported.", req.ActionID)
	}
	auth, secret, err := providers.ResolveAPIKeySecret(req.Credentials, "Flotiq", providers.APIKeyHeader("X-AUTH-TOKEN", ""))
	if err != nil {
		return nil, err
	}

	contentType, err := flotiqPathSegment(req.Input, "contentType")
	if err != nil {
		return nil, err
	}
	var method, path string
	var body any
	query := url.Values{}
	headers := map[string]string{"X-AUTH-TOKEN": auth.HeaderValue}
	switch req.ActionID {
	case "flotiq.get_content_type":
		path = "/api/v1/internal/contenttype/" + contentType
		flotiqScalars(query, req.Input, "resolveRef", "strictSchema")
	case "flotiq.list_content_objects":
		path = "/api/v1/content/" + contentType
		flotiqScalars(query, req.Input, "page", "limit", "order_by", "order_direction", "empty_first", "hydrate")
		if value, ok, err := providers.ProviderOptionalInt(req.Input, "page"); err != nil || (ok && value < 1) {
			return nil, contract.Errorf(contract.ErrInvalidInput, "page must be a positive integer.")
		}
		if value, ok, err := providers.ProviderOptionalInt(req.Input, "limit"); err != nil || (ok && (value < 1 || value > 1000)) {
			return nil, contract.Errorf(contract.ErrInvalidInput, "limit must be between 1 and 1000.")
		}
		if value := providers.ProviderOptionalString(req.Input, "order_direction"); value != "" && value != "asc" && value != "desc" {
			return nil, contract.Errorf(contract.ErrInvalidInput, "order_direction must be asc or desc.")
		}
		if value, ok, err := providers.ProviderOptionalInt(req.Input, "hydrate"); err != nil || (ok && (value < 0 || value > 2)) {
			return nil, contract.Errorf(contract.ErrInvalidInput, "hydrate must be between 0 and 2.")
		}
		if filters, ok := req.Input["filters"]; ok && filters != nil {
			raw, err := json.Marshal(filters)
			if err != nil {
				return nil, contract.Errorf(contract.ErrInvalidInput, "filters must be JSON serializable.")
			}
			query.Set("filters", string(raw))
		}
		if req.Input["preview"] == true {
			headers["X-MODE"] = "preview"
		}
	case "flotiq.create_content_object":
		method, path = http.MethodPost, "/api/v1/content/"+contentType
		body, err = flotiqContent(req.Input)
		if err != nil {
			return nil, err
		}
	default:
		id, err := flotiqPathSegment(req.Input, "id")
		if err != nil {
			return nil, err
		}
		path = "/api/v1/content/" + contentType + "/" + id
		switch req.ActionID {
		case "flotiq.delete_content_object":
			method = http.MethodDelete
		case "flotiq.update_content_object":
			method = http.MethodPatch
			if value := providers.ProviderOptionalString(req.Input, "method"); value != "" {
				if value != "PATCH" && value != "PUT" {
					return nil, contract.Errorf(contract.ErrInvalidInput, "method must be PATCH or PUT.")
				}
				method = value
			}
			body, err = flotiqContent(req.Input)
			if err != nil {
				return nil, err
			}
		case "flotiq.get_content_object":
			flotiqScalars(query, req.Input, "hydrate")
			if value, ok, err := providers.ProviderOptionalInt(req.Input, "hydrate"); err != nil || (ok && (value < 0 || value > 2)) {
				return nil, contract.Errorf(contract.ErrInvalidInput, "hydrate must be between 0 and 2.")
			}
			if req.Input["preview"] == true {
				headers["X-MODE"] = "preview"
			}
		default:
			return nil, contract.Errorf(contract.ErrActionNotFound, "Action %s is not supported.", req.ActionID)
		}
	}
	if method == "" {
		method = http.MethodGet
	}
	target := strings.TrimRight(e.baseURL, "/") + path
	if encoded := query.Encode(); encoded != "" {
		target += "?" + encoded
	}
	raw, status, err := providers.DoProviderCall(ctx, e.client, providers.ProviderCall{
		Method:  method,
		URL:     target,
		Headers: headers,
		Body:    body,
	})
	if err != nil {
		return nil, providers.ProviderRedactError(err, secret)
	}
	payload, decodeErr := providers.ProviderJSONValue(raw)
	if status < 200 || status >= 300 {
		message := flotiqErrorMessage(payload)
		if message == "" {
			message = "Flotiq request failed (" + strconv.Itoa(status) + ")"
		}
		return nil, providers.ProviderStatusError(status, providers.ProviderRedactKey(message, secret))
	}
	if decodeErr != nil {
		return nil, providers.ProviderRedactError(decodeErr, secret)
	}
	if payload == nil {
		payload = map[string]any{}
	}
	object, ok := payload.(map[string]any)
	if !ok {
		return nil, contract.Errorf(contract.ErrProviderRequest, "Flotiq returned a non-object JSON response.")
	}
	switch req.ActionID {
	case "flotiq.get_content_type":
		return map[string]any{"contentType": object}, nil
	case "flotiq.create_content_object", "flotiq.update_content_object", "flotiq.get_content_object":
		return map[string]any{"object": object}, nil
	case "flotiq.delete_content_object":
		return map[string]any{"deleted": true}, nil
	default:
		return object, nil
	}
}

func flotiqPathSegment(input map[string]any, field string) (string, error) {
	value, err := providers.ProviderInputString(input, field)
	if err != nil {
		return "", err
	}
	if value == "." || value == ".." {
		return "", contract.Errorf(contract.ErrInvalidInput, "%s cannot be a dot segment.", field)
	}

	return providers.JSEncode(value), nil
}

func flotiqContent(input map[string]any) (any, error) {
	content, ok := input["content"].(map[string]any)
	if !ok {
		return nil, contract.Errorf(contract.ErrInvalidInput, "content must be an object.")
	}

	return content, nil
}

func flotiqScalars(query url.Values, input map[string]any, keys ...string) {
	for _, key := range keys {
		if value := input[key]; value != nil {
			query.Set(key, fmt.Sprint(value))
		}
	}
}

func flotiqErrorMessage(payload any) string {
	object, ok := payload.(map[string]any)
	if !ok {
		return ""
	}
	if message, ok := object["message"].(string); ok && message != "" {
		return message
	}
	messages := make([]string, 0)
	for field, value := range object {
		list, ok := value.([]any)
		if !ok {
			continue
		}
		for _, item := range list {
			if message, ok := item.(string); ok && message != "" {
				messages = append(messages, field+": "+message)
			}
		}
	}

	return strings.Join(messages, "; ")
}
