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

const monicaCrmAPIBaseURL = "https://app.monicahq.com/api"

type monicaCrmExecutor struct {
	client  *http.Client
	baseURL string
}

func NewMonicaCrmExecutor() *monicaCrmExecutor {
	return &monicaCrmExecutor{client: http.DefaultClient, baseURL: monicaCrmAPIBaseURL}
}

func (e *monicaCrmExecutor) Execute(ctx context.Context, req contract.ExecuteRequest) (any, error) {
	auth, secret, err := providers.ResolveAPIKeySecret(req.Credentials, "Monica CRM", providers.APIKeyHeader("Authorization", "Bearer "))
	if err != nil {
		return nil, err
	}

	method, path, query, body, err := monicaCrmBuildRequest(req.ActionID, req.Input)
	if err != nil {
		return nil, err
	}

	requestURL := e.baseURL + path
	if len(query) > 0 {
		requestURL += "?" + query.Encode()
	}
	call := providers.ProviderCall{
		Method:  method,
		URL:     requestURL,
		Headers: map[string]string{auth.HeaderName: auth.HeaderValue},
	}
	if body != nil {
		call.Body = body
	}
	raw, status, err := providers.DoProviderCall(ctx, e.client, call)
	if err != nil {
		return nil, providers.ProviderRedactError(err, secret)
	}
	payload, err := providers.ProviderJSONValue(raw)
	if err != nil {
		return nil, providers.ProviderRedactError(err, secret)
	}
	if status < 200 || status >= 300 {
		return nil, providers.ProviderRedactError(providers.ProviderStatusError(status, monicaCrmErrorMessage(payload)), secret)
	}

	return payload, nil
}

func monicaCrmBuildRequest(action string, input map[string]any) (string, string, url.Values, map[string]any, error) {
	query := url.Values{}
	switch action {
	case "monica_crm.list_contacts":
		for inputKey, param := range map[string]string{"page": "page", "limit": "limit", "query": "query", "sort": "sort"} {
			if value := monicaCrmQueryValue(input[inputKey]); value != "" {
				query.Set(param, value)
			}
		}
		return http.MethodGet, "/contacts", query, nil, nil
	case "monica_crm.get_contact":
		id, err := monicaCrmIDString(input["contactId"], "contactId")
		if err != nil {
			return "", "", nil, nil, err
		}
		return http.MethodGet, "/contacts/" + providers.JSEncode(id), nil, nil, nil
	case "monica_crm.list_notes":
		path := "/notes"
		if id, ok := input["contactId"]; ok && id != nil {
			text, err := monicaCrmIDString(id, "contactId")
			if err != nil {
				return "", "", nil, nil, err
			}
			path = "/contacts/" + providers.JSEncode(text) + "/notes"
		}
		for _, key := range []string{"page", "limit"} {
			if value := monicaCrmQueryValue(input[key]); value != "" {
				query.Set(key, value)
			}
		}
		return http.MethodGet, path, query, nil, nil
	case "monica_crm.get_note", "monica_crm.delete_note":
		id, err := monicaCrmIDString(input["noteId"], "noteId")
		if err != nil {
			return "", "", nil, nil, err
		}
		method := http.MethodGet
		if action == "monica_crm.delete_note" {
			method = http.MethodDelete
		}
		return method, "/notes/" + providers.JSEncode(id), nil, nil, nil
	case "monica_crm.create_note", "monica_crm.update_note":
		if _, err := providers.ProviderInputString(input, "body"); err != nil {
			return "", "", nil, nil, err
		}
		if _, err := monicaCrmIDString(input["contactId"], "contactId"); err != nil {
			return "", "", nil, nil, err
		}
		body := map[string]any{"body": input["body"], "contact_id": input["contactId"]}
		if favorite, ok := input["isFavorited"].(bool); ok && favorite {
			body["is_favorited"] = 1
		} else {
			body["is_favorited"] = 0
		}
		method, path := http.MethodPost, "/notes"
		if action == "monica_crm.update_note" {
			noteID, err := monicaCrmIDString(input["noteId"], "noteId")
			if err != nil {
				return "", "", nil, nil, err
			}
			method, path = http.MethodPut, "/notes/"+providers.JSEncode(noteID)
		}
		return method, path, nil, body, nil
	default:
		return "", "", nil, nil, contract.Errorf(contract.ErrActionNotFound, "Action %s is not supported.", action)
	}
}

func monicaCrmIDString(value any, field string) (string, error) {
	switch typed := value.(type) {
	case string:
		if strings.TrimSpace(typed) != "" {
			return typed, nil
		}
	case int:
		return strconv.Itoa(typed), nil
	case float64:
		return strconv.FormatFloat(typed, 'f', -1, 64), nil
	}

	return "", contract.Errorf(contract.ErrInvalidInput, "%s must be provided.", field)
}

func monicaCrmQueryValue(value any) string {
	switch typed := value.(type) {
	case string:
		return strings.TrimSpace(typed)
	case int:
		return strconv.Itoa(typed)
	case float64:
		return strconv.FormatFloat(typed, 'f', -1, 64)
	default:
		return ""
	}
}

func monicaCrmErrorMessage(payload any) string {
	if object, ok := payload.(map[string]any); ok {
		if message, ok := object["message"].(string); ok && strings.TrimSpace(message) != "" {
			return strings.TrimSpace(message)
		}
		if nested, ok := object["error"].(map[string]any); ok {
			if message, ok := nested["message"].(string); ok && strings.TrimSpace(message) != "" {
				return strings.TrimSpace(message)
			}
		}
	}
	if text, ok := payload.(string); ok {
		return strings.TrimSpace(text)
	}

	return ""
}
