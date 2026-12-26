package marketing

import (
	"context"
	"net/http"
	"net/url"
	"strings"

	"app/services/contract"
	"app/services/providers"
)

const loopsDefaultBaseURL = "https://app.loops.so/api/v1"

// loopsExecutor implements the Loops contact, property, list, and event actions.
type loopsExecutor struct {
	client  *http.Client
	baseURL string
}

func NewLoopsExecutor() *loopsExecutor {
	return &loopsExecutor{client: http.DefaultClient, baseURL: loopsDefaultBaseURL}
}

func (e *loopsExecutor) Execute(ctx context.Context, req contract.ExecuteRequest) (any, error) {
	auth, secret, err := providers.ResolveAPIKeySecret(req.Credentials, "Loops", providers.APIKeyHeader("Authorization", "Bearer "))
	if err != nil {
		return nil, err
	}

	method, path, query, body, headers, err := loopsRequestSpec(req.ActionID, req.Input)
	if err != nil {
		return nil, err
	}
	target := e.baseURL + path
	if len(query) > 0 {
		target += "?" + query.Encode()
	}
	headers[auth.HeaderName] = auth.HeaderValue
	if body != nil {
		headers["content-type"] = "application/json"
	}
	raw, status, err := providers.DoProviderCall(ctx, e.client, providers.ProviderCall{
		Method: method, URL: target, Body: body, Headers: headers,
	})
	if err != nil {
		return nil, providers.ProviderRedactError(err, secret)
	}
	if status < 200 || status >= 300 {
		return nil, providers.ProviderRedactError(providers.ProviderStatusError(status, loopsErrorMessage(raw, status)), secret)
	}
	if len(strings.TrimSpace(string(raw))) == 0 {
		return map[string]any{}, nil
	}
	value, err := providers.ProviderJSONValue(raw)
	if err != nil {
		return nil, err
	}
	if _, ok := value.(map[string]any); !ok {
		return nil, contract.Errorf(contract.ErrProviderRequest, "Loops returned a non-object JSON response.")
	}

	return value, nil
}

func loopsRequestSpec(action string, input map[string]any) (string, string, url.Values, any, map[string]string, error) {
	query := url.Values{}
	headers := map[string]string{}
	switch action {
	case "loops.create_contact":
		if _, err := providers.ProviderInputString(input, "email"); err != nil {
			return "", "", nil, nil, nil, err
		}
		return http.MethodPost, "/contacts/create", query, loopsMergeContact(input), headers, nil
	case "loops.update_contact":
		if loopsIdentifierCount(input) != 1 {
			return "", "", nil, nil, nil, contract.Errorf(contract.ErrInvalidInput, "provide exactly one of email or userId.")
		}
		return http.MethodPut, "/contacts/update", query, loopsMergeContact(input), headers, nil
	case "loops.find_contact":
		if loopsIdentifierCount(input) != 1 {
			return "", "", nil, nil, nil, contract.Errorf(contract.ErrInvalidInput, "provide exactly one of email or userId.")
		}
		for _, key := range []string{"email", "userId"} {
			if text := providers.ProviderOptionalString(input, key); text != "" {
				query.Set(key, text)
			}
		}
		return http.MethodGet, "/contacts/find", query, nil, headers, nil
	case "loops.delete_contact":
		if loopsIdentifierCount(input) != 1 {
			return "", "", nil, nil, nil, contract.Errorf(contract.ErrInvalidInput, "provide exactly one of email or userId.")
		}
		body := map[string]any{}
		for _, key := range []string{"email", "userId"} {
			if text := providers.ProviderOptionalString(input, key); text != "" {
				body[key] = text
			}
		}
		return http.MethodPost, "/contacts/delete", query, body, headers, nil
	case "loops.create_contact_property":
		if _, err := providers.ProviderInputString(input, "name"); err != nil {
			return "", "", nil, nil, nil, err
		}
		if propType := providers.ProviderOptionalString(input, "type"); propType != "" {
			switch propType {
			case "string", "number", "boolean", "date":
			default:
				return "", "", nil, nil, nil, contract.Errorf(contract.ErrInvalidInput, "type must be string, number, boolean, or date.")
			}
		}
		body := loopsPick(input, "name", "type")
		return http.MethodPost, "/contacts/properties", query, body, headers, nil
	case "loops.list_contact_properties":
		if list := providers.ProviderOptionalString(input, "list"); list != "" {
			if list != "all" && list != "custom" {
				return "", "", nil, nil, nil, contract.Errorf(contract.ErrInvalidInput, "list must be all or custom.")
			}
			query.Set("list", list)
		}
		return http.MethodGet, "/contacts/properties", query, nil, headers, nil
	case "loops.list_mailing_lists":
		return http.MethodGet, "/lists", query, nil, headers, nil
	case "loops.send_event":
		if _, err := providers.ProviderInputString(input, "eventName"); err != nil {
			return "", "", nil, nil, nil, err
		}
		body := loopsMergeEvent(input)
		if key := providers.ProviderOptionalString(input, "idempotencyKey"); key != "" {
			headers["idempotency-key"] = key
		}
		return http.MethodPost, "/events/send", query, body, headers, nil
	default:
		return "", "", nil, nil, nil, contract.Errorf(contract.ErrActionNotFound, "Action %s is not supported.", action)
	}
}

func loopsIdentifierCount(input map[string]any) int {
	count := 0
	for _, key := range []string{"email", "userId"} {
		if providers.ProviderOptionalString(input, key) != "" {
			count++
		}
	}

	return count
}

func loopsPick(input map[string]any, keys ...string) map[string]any {
	out := make(map[string]any, len(keys))
	for _, key := range keys {
		if value, present := input[key]; present && value != nil {
			out[key] = value
		}
	}

	return out
}

func loopsMergeContact(input map[string]any) map[string]any {
	body := loopsPick(input, "email", "userId", "firstName", "lastName", "source", "subscribed", "userGroup", "mailingLists")
	return loopsMergeNested(body, input, "customProperties")
}

func loopsMergeEvent(input map[string]any) map[string]any {
	body := loopsPick(input, "eventName", "email", "userId")
	body = loopsMergeNested(body, input, "eventProperties")
	return loopsMergeNested(body, input, "contactProperties")
}

func loopsMergeNested(base, input map[string]any, nestedKey string) map[string]any {
	reserved := map[string]bool{
		"customProperties": true, "eventProperties": true, "contactProperties": true, "idempotencyKey": true,
	}
	for key := range base {
		reserved[key] = true
	}
	for key, value := range input {
		if !reserved[key] {
			base[key] = value
		}
	}
	if nested, ok := input[nestedKey].(map[string]any); ok {
		for key, value := range nested {
			base[key] = value
		}
	}

	return base
}

func loopsErrorMessage(raw []byte, status int) string {
	object, err := providers.ProviderJSONObject(raw, "Loops")
	if err != nil {
		return strings.TrimSpace(string(raw))
	}
	for _, key := range []string{"message", "error"} {
		if text := providers.ProviderStringOrEmpty(object[key]); text != "" {
			return text
		}
	}

	return http.StatusText(status)
}
