package productivity

import (
	"context"
	"net/http"
	"strings"

	"app/services/contract"
	"app/services/providers"
)

const eventeeBaseURL = "https://api.eventee.com/public/v1"

type eventeeExecutor struct {
	client  *http.Client
	baseURL string
}

func NewEventeeExecutor() *eventeeExecutor {
	return &eventeeExecutor{client: http.DefaultClient, baseURL: eventeeBaseURL}
}

var eventeeActions = map[string]string{
	"eventee.get_event_content":  "/content",
	"eventee.list_reviews":       "/reviews",
	"eventee.list_groups":        "/groups",
	"eventee.list_participants":  "/participants",
	"eventee.list_registrations": "/registrations",
}

func (e *eventeeExecutor) Execute(ctx context.Context, req contract.ExecuteRequest) (any, error) {
	path, ok := eventeeActions[req.ActionID]
	if !ok {
		return nil, contract.Errorf(contract.ErrActionNotFound, "Action %s is not supported.", req.ActionID)
	}
	auth, secret, err := providers.ResolveAPIKeySecret(req.Credentials, "Eventee", providers.APIKeyHeader("Authorization", "Bearer "))
	if err != nil {
		return nil, err
	}
	raw, status, err := providers.DoProviderCall(ctx, e.client, providers.ProviderCall{
		Method:  http.MethodGet,
		URL:     strings.TrimRight(e.baseURL, "/") + path,
		Headers: map[string]string{auth.HeaderName: auth.HeaderValue},
	})
	if err != nil {
		return nil, providers.ProviderRedactError(err, secret)
	}
	if status < 200 || status >= 300 {
		return nil, providers.ProviderRedactError(providers.ProviderStatusError(status, eventeeErrorMessage(raw)), secret)
	}
	value, err := providers.ProviderJSONValue(raw)
	if err != nil {
		return nil, providers.ProviderRedactError(contract.Errorf(contract.ErrProviderRequest, "Eventee returned invalid JSON."), secret)
	}
	key := strings.TrimPrefix(req.ActionID, "eventee.")
	if key == "get_event_content" {
		object, _ := value.(map[string]any)
		if object == nil {
			return nil, contract.Errorf(contract.ErrProviderRequest, "Eventee returned an invalid content payload.")
		}
		content := map[string]any{}
		for _, field := range []string{"halls", "lectures", "workshops", "pauses", "speakers", "tracks"} {
			items, _ := object[field].([]any)
			if items == nil {
				items = []any{}
			}
			content[field] = items
		}
		return map[string]any{"content": content}, nil
	}
	if key == "list_registrations" {
		if items, ok := value.([]any); ok {
			return map[string]any{"registrations": items}, nil
		}
		return map[string]any{"registrations": []any{value}}, nil
	}
	items, _ := value.([]any)
	if items == nil {
		return nil, contract.Errorf(contract.ErrProviderRequest, "Eventee returned an invalid array payload.")
	}
	return map[string]any{key[strings.Index(key, "_")+1:]: items}, nil
}

func eventeeErrorMessage(raw []byte) string {
	object, err := providers.ProviderJSONObject(raw, "")
	if err != nil {
		return ""
	}
	for _, key := range []string{"message", "error", "detail"} {
		if message := providers.ProviderOptionalString(object, key); message != "" {
			return message
		}
	}
	return ""
}
