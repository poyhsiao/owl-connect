package social

import (
	"context"
	"net/http"
	"net/url"
	"strconv"
	"strings"

	"app/services/contract"
	"app/services/providers"
)

const (
	v2exAPIBaseURL       = "https://www.v2ex.com/api/v2"
	v2exLegacyAPIBaseURL = "https://www.v2ex.com/api"
)

type v2exExecutor struct {
	client     *http.Client
	baseURL    string
	legacyBase string
}

func NewV2exExecutor() *v2exExecutor {
	return &v2exExecutor{client: http.DefaultClient, baseURL: v2exAPIBaseURL, legacyBase: v2exLegacyAPIBaseURL}
}

func (e *v2exExecutor) Execute(ctx context.Context, req contract.ExecuteRequest) (any, error) {
	secret, err := providers.ProviderAPIKey(req.Credentials, "V2EX", true)
	if err != nil {
		return nil, err
	}
	input := req.Input
	if input == nil {
		input = map[string]any{}
	}
	action := strings.TrimPrefix(req.ActionID, "v2ex.")

	if action == "list_hot_topics" || action == "list_latest_topics" {
		path := "/topics/hot.json"
		if action == "list_latest_topics" {
			path = "/topics/latest.json"
		}
		payload, _, err := v2exCall(ctx, e.client, e.legacyBase, http.MethodGet, path, nil, nil, "")
		if err != nil {
			return nil, providers.ProviderRedactError(err, secret)
		}
		items, ok := payload.([]any)
		if !ok {
			return nil, contract.Errorf(contract.ErrProviderRequest, "V2EX %s response must be an array.", path)
		}
		return map[string]any{"topics": items}, nil
	}

	method := http.MethodGet
	var path string
	query := url.Values{}
	var body map[string]any
	switch action {
	case "list_notifications":
		path = "/notifications"
		v2exPage(query, input)
	case "delete_notification":
		id, err := v2exRequiredString(input, "notification_id")
		if err != nil {
			return nil, err
		}
		method, path = http.MethodDelete, "/notifications/"+providers.JSEncode(id)
	case "get_current_member":
		path = "/member"
	case "get_current_token":
		path = "/token"
	case "create_token":
		method, path = http.MethodPost, "/tokens"
		body = providers.ProviderCompactMap(map[string]any{
			"scope": input["scope"], "expiration": input["expiration"],
		})
	case "get_node":
		name, err := v2exRequiredString(input, "node_name")
		if err != nil {
			return nil, err
		}
		path = "/nodes/" + providers.JSEncode(name)
	case "list_node_topics":
		name, err := v2exRequiredString(input, "node_name")
		if err != nil {
			return nil, err
		}
		path = "/nodes/" + providers.JSEncode(name) + "/topics"
		v2exPage(query, input)
	case "get_topic":
		id, err := v2exRequiredString(input, "topic_id")
		if err != nil {
			return nil, err
		}
		path = "/topics/" + providers.JSEncode(id)
	case "list_topic_replies":
		id, err := v2exRequiredString(input, "topic_id")
		if err != nil {
			return nil, err
		}
		path = "/topics/" + providers.JSEncode(id) + "/replies"
		v2exPage(query, input)
	case "set_topic_sticky":
		id, err := v2exRequiredString(input, "topic_id")
		if err != nil {
			return nil, err
		}
		method, path = http.MethodPost, "/topics/"+providers.JSEncode(id)+"/set-sticky"
		v2exPage(query, input)
	case "boost_topic":
		id, err := v2exRequiredString(input, "topic_id")
		if err != nil {
			return nil, err
		}
		method, path = http.MethodPost, "/topics/"+providers.JSEncode(id)+"/boost"
	default:
		return nil, contract.Errorf(contract.ErrActionNotFound, "Action %s is not supported.", req.ActionID)
	}

	payload, code, err := v2exCall(ctx, e.client, e.baseURL, method, path, query, body, secret)
	if err != nil {
		return nil, providers.ProviderRedactError(err, secret)
	}
	record, ok := payload.(map[string]any)
	if !ok {
		record = map[string]any{}
	}
	if record["success"] == false {
		message := providers.ProviderStringOrEmpty(record["message"])
		if message == "" {
			message = "V2EX request failed"
		}
		return nil, providers.ProviderRedactError(providers.ProviderStatusError(code, message), secret)
	}

	switch action {
	case "list_notifications":
		items, ok := record["result"].([]any)
		if !ok {
			return nil, contract.Errorf(contract.ErrProviderRequest, "V2EX notifications result must be an array.")
		}
		return map[string]any{"notifications": items, "total": v2exTotal(record, items)}, nil
	case "delete_notification", "set_topic_sticky", "boost_topic":
		if record["success"] != true && payload != nil {
			return nil, contract.Errorf(contract.ErrProviderRequest, "V2EX %s response missing success=true.", action)
		}
		return map[string]any{"success": true}, nil
	case "create_token":
		token, ok := record["result"].(map[string]any)
		if !ok {
			return nil, contract.Errorf(contract.ErrProviderRequest, "V2EX token creation result is invalid.")
		}
		value := providers.ProviderStringOrEmpty(token["token"])
		if value == "" {
			return nil, contract.Errorf(contract.ErrProviderRequest, "V2EX token creation response missing token.")
		}
		return map[string]any{"token": value}, nil
	case "list_node_topics", "list_topic_replies":
		items, ok := record["result"].([]any)
		if !ok {
			return nil, contract.Errorf(contract.ErrProviderRequest, "V2EX %s result must be an array.", action)
		}
		key := "topics"
		if action == "list_topic_replies" {
			key = "replies"
		}
		return map[string]any{key: items}, nil
	default:
		object, ok := record["result"].(map[string]any)
		if !ok {
			return nil, contract.Errorf(contract.ErrProviderRequest, "V2EX %s result must be an object.", action)
		}
		key := map[string]string{
			"get_current_member": "member", "get_current_token": "token",
			"get_node": "node", "get_topic": "topic",
		}[action]
		return map[string]any{key: object}, nil
	}
}

func v2exCall(ctx context.Context, client *http.Client, baseURL, method, path string, query url.Values, body map[string]any, secret string) (any, int, error) {
	target := strings.TrimRight(baseURL, "/") + path
	if len(query) > 0 {
		target += "?" + query.Encode()
	}
	headers := map[string]string{"accept": "application/json"}
	if secret != "" {
		headers["authorization"] = "Bearer " + secret
	}
	raw, status, err := providers.DoProviderCall(ctx, client, providers.ProviderCall{
		Method: method, URL: target, Body: body, Headers: headers,
	})
	if err != nil {
		return nil, status, err
	}
	if status < 200 || status >= 300 {
		message := providers.ProviderRESTMessage(raw)
		if message == "" {
			message = "V2EX request failed"
		}
		return nil, status, providers.ProviderStatusError(status, message)
	}
	payload, err := providers.ProviderJSONValue(raw)
	if err != nil {
		return nil, status, err
	}
	return payload, status, nil
}

func v2exRequiredString(input map[string]any, name string) (string, error) {
	value := input[name]
	if number, ok := providers.ProviderInteger(value); ok && number > 0 {
		return strconv.Itoa(number), nil
	}
	return providers.ProviderInputString(input, name)
}

func v2exPage(query url.Values, input map[string]any) {
	if text := providers.ProviderQueryString(input["p"]); text != "" {
		query.Set("p", text)
	}
}

func v2exTotal(record map[string]any, items []any) int {
	message := providers.ProviderStringOrEmpty(record["message"])
	if idx := strings.IndexByte(message, '/'); idx >= 0 {
		if parsed, err := strconv.Atoi(strings.TrimSpace(message[idx+1:])); err == nil && parsed >= 0 {
			return parsed
		}
	}
	return len(items)
}
