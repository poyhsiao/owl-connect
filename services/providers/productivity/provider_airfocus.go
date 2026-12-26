package productivity

import (
	"context"
	"encoding/json"
	"net/http"
	"net/url"
	"strconv"
	"strings"

	"app/services/contract"
	"app/services/providers"
)

const airfocusBaseURL = "https://app.airfocus.com/api"

type airfocusExecutor struct {
	client  *http.Client
	baseURL string
}

func NewAirfocusExecutor() *airfocusExecutor {
	return &airfocusExecutor{client: http.DefaultClient, baseURL: airfocusBaseURL}
}

func (e *airfocusExecutor) Execute(ctx context.Context, req contract.ExecuteRequest) (any, error) {
	auth, secret, err := providers.ResolveAPIKeySecret(req.Credentials, "airfocus", providers.APIKeyHeader("Authorization", "Bearer "))
	if err != nil {
		return nil, err
	}

	switch req.ActionID {
	case "airfocus.get_profile":
		profile, err := e.requestObject(ctx, auth, secret, http.MethodGet, "/profile", nil, false)
		if err != nil {
			return nil, err
		}
		return map[string]any{"profile": profile}, nil
	case "airfocus.search_workspaces":
		payload, err := e.requestObject(ctx, auth, secret, http.MethodPost, "/workspaces/search", airfocusPick(req.Input, "archived", "filter", "sort"), false)
		if err != nil {
			return nil, err
		}
		return airfocusSearchPage(payload, "workspaces"), nil
	case "airfocus.get_workspace":
		workspaceID, err := providers.ProviderInputString(req.Input, "workspaceId")
		if err != nil {
			return nil, err
		}
		workspace, err := e.requestObject(ctx, auth, secret, http.MethodGet, "/workspaces/"+url.PathEscape(workspaceID), nil, false)
		if err != nil {
			return nil, err
		}
		return map[string]any{"workspace": workspace}, nil
	case "airfocus.search_items":
		workspaceID, err := providers.ProviderInputString(req.Input, "workspaceId")
		if err != nil {
			return nil, err
		}
		payload, err := e.requestObject(ctx, auth, secret, http.MethodPost, "/workspaces/"+url.PathEscape(workspaceID)+"/items/search", airfocusPick(req.Input, "archived", "filter", "sort"), false)
		if err != nil {
			return nil, err
		}
		return airfocusSearchPage(payload, "items"), nil
	case "airfocus.get_item":
		workspaceID, itemID, err := airfocusItemPath(req.Input)
		if err != nil {
			return nil, err
		}
		item, err := e.requestObject(ctx, auth, secret, http.MethodGet, airfocusItemURL(workspaceID, itemID), nil, false)
		if err != nil {
			return nil, err
		}
		return map[string]any{"item": item}, nil
	case "airfocus.create_item":
		workspaceID, err := providers.ProviderInputString(req.Input, "workspaceId")
		if err != nil {
			return nil, err
		}
		if _, err := providers.ProviderInputString(req.Input, "name"); err != nil {
			return nil, err
		}
		item, err := e.requestObject(ctx, auth, secret, http.MethodPost, "/workspaces/"+url.PathEscape(workspaceID)+"/items", airfocusItemBody(req.Input), false)
		if err != nil {
			return nil, err
		}
		return map[string]any{"item": item}, nil
	case "airfocus.update_item":
		workspaceID, itemID, err := airfocusItemPath(req.Input)
		if err != nil {
			return nil, err
		}
		item, err := e.requestObject(ctx, auth, secret, http.MethodPut, airfocusItemURL(workspaceID, itemID), airfocusItemBody(req.Input), false)
		if err != nil {
			return nil, err
		}
		return map[string]any{"item": item}, nil
	case "airfocus.delete_item":
		workspaceID, itemID, err := airfocusItemPath(req.Input)
		if err != nil {
			return nil, err
		}
		if _, err := e.request(ctx, auth, secret, http.MethodDelete, airfocusItemURL(workspaceID, itemID), nil, false); err != nil {
			return nil, err
		}
		return map[string]any{"deleted": true, "itemId": itemID}, nil
	default:
		return nil, contract.Errorf(contract.ErrActionNotFound, "Action %s is not supported.", req.ActionID)
	}
}

// QueryIdentity reads the token profile to prove the personal access token.
func (e *airfocusExecutor) QueryIdentity(ctx context.Context, credential string) (string, error) {
	auth, secret, err := providers.ResolveAPIKeySecret(credential, "airfocus", providers.APIKeyHeader("Authorization", "Bearer "))
	if err != nil {
		return "", err
	}
	profile, err := e.requestObject(ctx, auth, secret, http.MethodGet, "/profile", nil, true)
	if err != nil {
		return "", err
	}
	if email, ok := profile["email"].(string); ok && email != "" {
		return email, nil
	}
	if name, ok := profile["fullName"].(string); ok && name != "" {
		return name, nil
	}

	return "airfocus-api-key", nil
}

func (e *airfocusExecutor) requestObject(ctx context.Context, auth providers.APIKeyAuth, secret, method, path string, body map[string]any, validate bool) (map[string]any, error) {
	payload, err := e.request(ctx, auth, secret, method, path, body, validate)
	if err != nil {
		return nil, err
	}
	record, ok := payload.(map[string]any)
	if !ok {
		return nil, contract.Errorf(contract.ErrProviderRequest, "airfocus response must be a JSON object")
	}

	return record, nil
}

func (e *airfocusExecutor) request(ctx context.Context, auth providers.APIKeyAuth, secret, method, path string, body map[string]any, validate bool) (any, error) {
	var bodyValue any
	if body != nil {
		bodyValue = body
	}
	raw, status, err := providers.DoProviderCall(ctx, e.client, providers.ProviderCall{
		Method:  method,
		URL:     strings.TrimRight(e.baseURL, "/") + path,
		Body:    bodyValue,
		Headers: map[string]string{"accept": "application/json", auth.HeaderName: auth.HeaderValue},
	})
	if err != nil {
		return nil, providers.ProviderRedactError(err, secret)
	}

	var payload any
	if text := strings.TrimSpace(string(raw)); text != "" {
		if err := json.Unmarshal(raw, &payload); err != nil {
			payload = text
		}
	}
	if status < 200 || status >= 300 {
		message := airfocusErrorMessage(payload)
		if message == "" {
			message = "airfocus request failed with status " + strconv.Itoa(status)
		}
		message = providers.ProviderRedactKey(message, secret)
		if status == http.StatusUnauthorized && validate {
			return nil, contract.Errorf(contract.ErrCredentialInvalid, "%s", message)
		}
		return nil, providers.ProviderStatusError(status, message)
	}

	return payload, nil
}

func airfocusErrorMessage(payload any) string {
	if text, ok := payload.(string); ok && strings.TrimSpace(text) != "" {
		return strings.TrimSpace(text)
	}
	record, ok := payload.(map[string]any)
	if !ok {
		return ""
	}
	for _, field := range []string{"message", "error"} {
		if message, ok := record[field].(string); ok && message != "" {
			return message
		}
	}

	return ""
}

func airfocusSearchPage(payload map[string]any, key string) map[string]any {
	items := make([]any, 0)
	if raw, ok := payload["items"].([]any); ok {
		for _, item := range raw {
			if _, ok := item.(map[string]any); ok {
				items = append(items, item)
			}
		}
	}
	total := len(items)
	if value, ok := payload["totalItems"].(float64); ok {
		total = int(value)
	}

	return map[string]any{key: items, "totalItems": total}
}

func airfocusItemPath(input map[string]any) (string, string, error) {
	workspaceID, err := providers.ProviderInputString(input, "workspaceId")
	if err != nil {
		return "", "", err
	}
	itemID, err := providers.ProviderInputString(input, "itemId")
	if err != nil {
		return "", "", err
	}

	return workspaceID, itemID, nil
}

func airfocusItemURL(workspaceID, itemID string) string {
	return "/workspaces/" + url.PathEscape(workspaceID) + "/items/" + url.PathEscape(itemID)
}

func airfocusItemBody(input map[string]any) map[string]any {
	return airfocusPick(input, "name", "description", "statusId", "archived", "assigneeUserIds", "assigneeUserGroupIds", "fields", "order")
}

func airfocusPick(input map[string]any, keys ...string) map[string]any {
	output := make(map[string]any, len(keys))
	for _, key := range keys {
		if value, ok := input[key]; ok {
			output[key] = value
		}
	}

	return output
}
