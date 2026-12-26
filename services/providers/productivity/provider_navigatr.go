package productivity

import (
	"context"
	"net/http"
	"net/url"
	"strconv"
	"strings"

	"app/services/contract"
	"app/services/providers"
)

const navigatrAPIBaseURL = "https://api.navigatr.app/v1"

var navigatrActionNames = map[string]bool{
	"navigatr.get_badge":              true,
	"navigatr.get_badge_assertion":    true,
	"navigatr.issue_badge":            true,
	"navigatr.list_badge_assertions":  true,
	"navigatr.list_badges":            true,
	"navigatr.revoke_badge_assertion": true,
	"navigatr.verify_badge_assertion": true,
}

type navigatrExecutor struct {
	client  *http.Client
	baseURL string
}

func NewNavigatrExecutor() *navigatrExecutor {
	return &navigatrExecutor{client: http.DefaultClient, baseURL: navigatrAPIBaseURL}
}

func (e *navigatrExecutor) Execute(ctx context.Context, req contract.ExecuteRequest) (any, error) {
	if !navigatrActionNames[req.ActionID] {
		return nil, contract.Errorf(contract.ErrActionNotFound, "Action %s is not supported.", req.ActionID)
	}
	auth, secret, err := providers.ResolveAPIKeySecret(req.Credentials, "Navigatr", providers.APIKeyHeader("X-Access-Token", ""))
	if err != nil {
		return nil, err
	}

	method, path, query, body, list, err := navigatrRequestSpec(req.ActionID, req.Input)
	if err != nil {
		return nil, err
	}
	target := e.baseURL + path
	if len(query) > 0 {
		target += "?" + query.Encode()
	}
	raw, status, err := providers.DoProviderCall(ctx, e.client, providers.ProviderCall{
		Method:  method,
		URL:     target,
		Headers: map[string]string{"x-access-token": auth.HeaderValue},
		Body:    body,
	})
	if err != nil {
		return nil, providers.ProviderRedactError(err, secret)
	}
	payload, err := providers.ProviderJSONValue(raw)
	if err != nil {
		return nil, providers.ProviderRedactError(err, secret)
	}
	if status < 200 || status >= 300 {
		message := navigatrErrorMessage(payload, status)
		return nil, providers.ProviderRedactError(
			providers.ProviderStatusError(status, providers.ProviderRedactKey(message, secret)), secret)
	}
	if list {
		if items, ok := payload.([]any); ok {
			return map[string]any{"items": items}, nil
		}
		record, ok := payload.(map[string]any)
		if !ok {
			return nil, contract.Errorf(contract.ErrProviderRequest, "Navigatr list response must be an object or array.")
		}
		if _, ok := record["items"].([]any); !ok {
			return nil, contract.Errorf(contract.ErrProviderRequest, "Navigatr list response is missing items.")
		}
		return record, nil
	}
	if record, ok := payload.(map[string]any); ok {
		return record, nil
	}
	return nil, contract.Errorf(contract.ErrProviderRequest, "Navigatr response must be an object.")
}

func navigatrRequestSpec(action string, input map[string]any) (method, path string, query url.Values, body any, list bool, err error) {
	fields := map[string]any{}
	for key, value := range input {
		if key != "badge_id" && key != "badge_assertion_id" && value != nil {
			fields[key] = value
		}
	}
	query = url.Values{}
	switch action {
	case "navigatr.list_badges":
		path, list = "/badge/", true
	case "navigatr.get_badge":
		id, err := providers.ProviderInputString(input, "badge_id")
		if err != nil {
			return "", "", nil, nil, false, err
		}
		path = "/badge/" + providers.JSEncode(id)
	case "navigatr.issue_badge":
		id, err := providers.ProviderInputString(input, "badge_id")
		if err != nil {
			return "", "", nil, nil, false, err
		}
		if _, err := providers.ProviderInputString(input, "provider_id"); err != nil {
			return "", "", nil, nil, false, err
		}
		method, path, body = http.MethodPut, "/badge/"+providers.JSEncode(id)+"/issue", fields
	case "navigatr.list_badge_assertions":
		id, err := providers.ProviderInputString(input, "badge_id")
		if err != nil {
			return "", "", nil, nil, false, err
		}
		path, list = "/badge/"+providers.JSEncode(id)+"/assertions", true
	case "navigatr.get_badge_assertion", "navigatr.verify_badge_assertion", "navigatr.revoke_badge_assertion":
		id, err := providers.ProviderInputString(input, "badge_assertion_id")
		if err != nil {
			return "", "", nil, nil, false, err
		}
		switch action {
		case "navigatr.get_badge_assertion":
			path = "/badge_assertion/" + providers.JSEncode(id)
		case "navigatr.verify_badge_assertion":
			path = "/badge_assertion/" + providers.JSEncode(id) + "/verify"
		case "navigatr.revoke_badge_assertion":
			method, path = http.MethodPut, "/badge_assertion/"+providers.JSEncode(id)+"/revoke"
		}
	default:
		return "", "", nil, nil, false, contract.Errorf(contract.ErrActionNotFound, "Action %s is not supported.", action)
	}
	for key, value := range fields {
		if body != nil {
			continue
		}
		switch v := value.(type) {
		case string:
			query.Set(key, v)
		case bool:
			query.Set(key, strconv.FormatBool(v))
		case float64:
			query.Set(key, strconv.FormatFloat(v, 'f', -1, 64))
		case int:
			query.Set(key, strconv.Itoa(v))
		}
	}
	return method, path, query, body, list, nil
}

func navigatrErrorMessage(payload any, status int) string {
	record, ok := payload.(map[string]any)
	if ok {
		if detail, ok := record["detail"].(string); ok && strings.TrimSpace(detail) != "" {
			return detail
		}
		if details, ok := record["detail"].([]any); ok {
			messages := []string{}
			for _, item := range details {
				if entry, ok := item.(map[string]any); ok {
					if msg, ok := entry["msg"].(string); ok && strings.TrimSpace(msg) != "" {
						messages = append(messages, msg)
					}
				}
			}
			if len(messages) > 0 {
				return strings.Join(messages, "; ")
			}
		}
	}
	return "Navigatr request failed (" + strconv.Itoa(status) + ")"
}
