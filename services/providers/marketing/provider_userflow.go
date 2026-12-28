package marketing

import (
	"context"
	"net/http"
	"net/url"
	"strings"

	"app/services/contract"
	"app/services/providers"
)

const (
	userflowAPIBaseURL = "https://api.userflow.com"
	userflowAPIVersion = "2020-01-03"
)

type userflowExecutor struct {
	client  *http.Client
	baseURL string
}

func NewUserflowExecutor() *userflowExecutor {
	return &userflowExecutor{client: http.DefaultClient, baseURL: userflowAPIBaseURL}
}

func (e *userflowExecutor) Execute(ctx context.Context, req contract.ExecuteRequest) (any, error) {
	auth, secret, err := providers.ResolveAPIKeySecret(req.Credentials, "Userflow", providers.APIKeyHeader("Authorization", "Bearer "))
	if err != nil {
		return nil, err
	}
	input := req.Input
	if input == nil {
		input = map[string]any{}
	}

	method := http.MethodGet
	query := url.Values{}
	var path, wrapper, idField string
	var body map[string]any

	switch strings.TrimPrefix(req.ActionID, "userflow.") {
	case "list_users":
		path = "/users"
		for _, key := range []string{"limit", "starting_after", "ending_before", "email", "user_id", "order_by"} {
			if text := providers.ProviderQueryString(input[key]); text != "" {
				query.Set(key, text)
			}
		}
		userflowExpand(query, input["expand"])
	case "get_user":
		id, err := providers.ProviderInputString(input, "user_id")
		if err != nil {
			return nil, err
		}
		path, wrapper = "/users/"+providers.JSEncode(id), "user"
		userflowExpand(query, input["expand"])
	case "upsert_user":
		method, path, wrapper = http.MethodPost, "/users", "user"
		body = providers.ProviderCompactMap(input)
	case "delete_user":
		id, err := providers.ProviderInputString(input, "user_id")
		if err != nil {
			return nil, err
		}
		method, path, idField = http.MethodDelete, "/users/"+providers.JSEncode(id), "user_id"
	case "upsert_group":
		method, path, wrapper = http.MethodPost, "/groups", "group"
		body = providers.ProviderCompactMap(input)
	case "get_group":
		id, err := providers.ProviderInputString(input, "group_id")
		if err != nil {
			return nil, err
		}
		path, wrapper = "/groups/"+providers.JSEncode(id), "group"
		userflowExpand(query, input["expand"])
	case "delete_group":
		id, err := providers.ProviderInputString(input, "group_id")
		if err != nil {
			return nil, err
		}
		method, path, idField = http.MethodDelete, "/groups/"+providers.JSEncode(id), "group_id"
	case "track_event":
		method, path, wrapper = http.MethodPost, "/events", "event"
		body = providers.ProviderCompactMap(input)
	default:
		return nil, contract.Errorf(contract.ErrActionNotFound, "Action %s is not supported.", req.ActionID)
	}

	payload, err := providers.DoJSONAPIRequest(ctx, e.client, auth, secret, "Userflow", providers.JSONAPIRequest{
		Method:             method,
		BaseURL:            e.baseURL,
		Path:               path,
		Query:              query,
		Body:               body,
		Headers:            map[string]string{"userflow-version": userflowAPIVersion},
		ErrorMessageFields: []string{"message", "error"},
	})
	if err != nil {
		return nil, err
	}
	record, ok := payload.(map[string]any)
	if !ok {
		record = map[string]any{}
	}
	if idField != "" {
		return map[string]any{"deleted": true, idField: input[idField], "raw": record}, nil
	}
	if wrapper != "" {
		return map[string]any{wrapper: record}, nil
	}
	return record, nil
}

func userflowExpand(query url.Values, value any) {
	items, ok := value.([]any)
	if !ok {
		return
	}
	for _, item := range items {
		if text := providers.ProviderStringValue(item); text != "" {
			query.Add("expand[]", text)
		}
	}
}
