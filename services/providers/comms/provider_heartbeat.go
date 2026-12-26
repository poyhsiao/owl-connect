package comms

import (
	"context"
	"fmt"
	"net/http"
	"net/url"
	"strings"

	"app/services/contract"
	"app/services/providers"
)

const heartbeatAPIBaseURL = "https://api.heartbeat.chat/v0"

type heartbeatExecutor struct {
	client  *http.Client
	baseURL string
}

func NewHeartbeatExecutor() *heartbeatExecutor {
	return &heartbeatExecutor{client: http.DefaultClient, baseURL: heartbeatAPIBaseURL}
}

func (e *heartbeatExecutor) Execute(ctx context.Context, req contract.ExecuteRequest) (any, error) {
	auth, secret, err := providers.ResolveAPIKeySecret(req.Credentials, "Heartbeat", providers.APIKeyHeader("Authorization", "Bearer "))
	if err != nil {
		return nil, err
	}

	path, query, collectionKey := "", url.Values{}, ""
	switch req.ActionID {
	case "heartbeat.list_users":
		path, collectionKey = "/users", "users"
	case "heartbeat.get_user":
		id, err := providers.ProviderInputString(req.Input, "userId")
		if err != nil {
			return nil, err
		}
		path = "/users/" + providers.JSEncode(id)
	case "heartbeat.find_users_by_email":
		email, err := providers.ProviderInputString(req.Input, "email")
		if err != nil {
			return nil, err
		}
		path, collectionKey = "/find/users", "users"
		query.Set("email", email)
	case "heartbeat.list_groups":
		path, collectionKey = "/groups", "groups"
	case "heartbeat.get_group":
		id, err := providers.ProviderInputString(req.Input, "groupId")
		if err != nil {
			return nil, err
		}
		path = "/groups/" + providers.JSEncode(id)
	case "heartbeat.list_channels":
		path, collectionKey = "/channels", "channels"
	case "heartbeat.list_events":
		path, collectionKey = "/events", "events"
		if groupID := providers.ProviderOptionalString(req.Input, "groupId"); groupID != "" {
			query.Set("groupID", groupID)
		}
	default:
		return nil, contract.Errorf(contract.ErrActionNotFound, "Action %s is not supported.", req.ActionID)
	}

	target := strings.TrimRight(e.baseURL, "/") + path
	if len(query) > 0 {
		target += "?" + query.Encode()
	}
	raw, status, err := providers.DoProviderCall(ctx, e.client, providers.ProviderCall{
		Method: http.MethodGet, URL: target,
		Headers: map[string]string{auth.HeaderName: auth.HeaderValue, "accept": "application/json"},
	})
	if err != nil {
		return nil, providers.ProviderRedactError(err, secret)
	}
	payload, parseErr := providers.ProviderJSONValue(raw)
	if status < 200 || status >= 300 {
		return nil, providers.ProviderStatusError(status, providers.ProviderRedactKey(heartbeatErrorMessage(payload, status), secret))
	}
	if parseErr != nil {
		return nil, parseErr
	}

	if collectionKey != "" {
		items, ok := payload.([]any)
		if !ok {
			return nil, contract.Errorf(contract.ErrProviderRequest, "Heartbeat response must be an array.")
		}
		return map[string]any{collectionKey: items}, nil
	}
	record, ok := payload.(map[string]any)
	if !ok {
		return nil, contract.Errorf(contract.ErrProviderRequest, "Heartbeat response must be an object.")
	}
	if req.ActionID == "heartbeat.get_user" {
		return map[string]any{"user": record}, nil
	}
	return map[string]any{"group": record}, nil
}

func heartbeatErrorMessage(payload any, status int) string {
	if record, ok := payload.(map[string]any); ok {
		for _, key := range []string{"message", "error", "detail"} {
			if text, ok := record[key].(string); ok && strings.TrimSpace(text) != "" {
				return strings.TrimSpace(text)
			}
		}
	}
	if text, ok := payload.(string); ok && strings.TrimSpace(text) != "" {
		return strings.TrimSpace(text)
	}

	return fmt.Sprintf("Heartbeat request failed with status %d", status)
}
