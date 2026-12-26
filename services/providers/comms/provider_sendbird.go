package comms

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

const sendbirdAPIBaseURL = "https://api-%s.sendbird.com/v3"

type sendbirdRoute struct {
	method      string
	path        string
	forwardQ    bool
	forwardB    bool
	omitQ       []string
	omitB       []string
	queryKeys   []string
	bodyKeys    []string
	listQuery   []string
	emptyOK     bool
	special     bool
	messageList bool
}

var sendbirdRoutes = map[string]sendbirdRoute{
	"list_users":                            {path: "/users", forwardQ: true},
	"view_user":                             {path: "/users/{user_id}"},
	"create_user":                           {method: http.MethodPost, path: "/users", forwardB: true},
	"update_user":                           {method: http.MethodPut, path: "/users/{user_id}", forwardB: true, omitB: []string{"user_id"}},
	"delete_user":                           {method: http.MethodDelete, path: "/users/{user_id}", queryKeys: []string{"hard_delete"}, emptyOK: true},
	"issue_session_token":                   {method: http.MethodPost, path: "/users/{user_id}/token", forwardB: true, omitB: []string{"user_id"}},
	"revoke_all_session_tokens":             {method: http.MethodDelete, path: "/users/{user_id}/token", emptyOK: true},
	"get_number_of_unread_items":            {path: "/users/{user_id}/unread_item_count", listQuery: []string{"item_keys", "custom_types"}},
	"get_number_of_channels_by_join_status": {path: "/users/{user_id}/group_channel_count", special: true},
	"mark_all_user_messages_as_read":        {method: http.MethodPut, path: "/users/{user_id}/mark_as_read_all", forwardB: true, omitB: []string{"user_id"}, emptyOK: true},
	"leave_group_channels":                  {method: http.MethodPut, path: "/users/{user_id}/my_group_channels/leave", forwardB: true, omitB: []string{"user_id"}, emptyOK: true},
	"list_group_channels":                   {path: "/group_channels", forwardQ: true},
	"view_group_channel":                    {path: "/group_channels/{channel_url}", forwardQ: true, omitQ: []string{"channel_url"}},
	"create_channel":                        {method: http.MethodPost, path: "/group_channels", forwardB: true},
	"update_group_channel":                  {method: http.MethodPut, path: "/group_channels/{channel_url}", forwardB: true, omitB: []string{"channel_url"}},
	"delete_channel":                        {method: http.MethodDelete, path: "/group_channels/{channel_url}", emptyOK: true},
	"list_members_group_channel":            {path: "/group_channels/{channel_url}/members", forwardQ: true, omitQ: []string{"channel_url"}},
	"add_members_group_channel":             {method: http.MethodPost, path: "/group_channels/{channel_url}/invite", forwardB: true, omitB: []string{"channel_url"}},
	"list_group_channel_messages":           {path: "/group_channels/{channel_url}/messages", forwardQ: true, omitQ: []string{"channel_url"}, listQuery: []string{"sender_ids", "custom_types"}, messageList: true},
	"view_message":                          {path: "/group_channels/{channel_url}/messages/{message_id}", messageList: true},
	"send_message":                          {method: http.MethodPost, path: "/group_channels/{channel_url}/messages", forwardB: true, omitB: []string{"channel_url"}},
	"update_message":                        {method: http.MethodPut, path: "/group_channels/{channel_url}/messages/{message_id}", forwardB: true, omitB: []string{"channel_url", "message_id"}},
	"delete_message":                        {method: http.MethodDelete, path: "/group_channels/{channel_url}/messages/{message_id}", emptyOK: true},
	"list_banned_members":                   {path: "/group_channels/{channel_url}/ban", forwardQ: true, omitQ: []string{"channel_url"}},
	"ban_user_from_group_channel":           {method: http.MethodPost, path: "/group_channels/{channel_url}/ban", forwardB: true, omitB: []string{"channel_url"}, emptyOK: true},
	"unban_user":                            {method: http.MethodDelete, path: "/group_channels/{channel_url}/ban/{banned_user_id}", emptyOK: true},
	"mute_user":                             {method: http.MethodPost, path: "/group_channels/{channel_url}/mute", forwardB: true, omitB: []string{"channel_url"}, emptyOK: true},
	"unmute_user":                           {method: http.MethodDelete, path: "/group_channels/{channel_url}/mute/{muted_user_id}", emptyOK: true},
}

type sendbirdExecutor struct {
	client  *http.Client
	baseURL string
}

func NewSendbirdExecutor() *sendbirdExecutor {
	return &sendbirdExecutor{client: http.DefaultClient, baseURL: sendbirdAPIBaseURL}
}

func (e *sendbirdExecutor) Execute(ctx context.Context, req contract.ExecuteRequest) (any, error) {
	action := strings.TrimPrefix(req.ActionID, "sendbird.")
	route, ok := sendbirdRoutes[action]
	if !ok {
		return nil, contract.Errorf(contract.ErrActionNotFound, "Action %s is not supported.", req.ActionID)
	}
	var credential struct {
		APIKey        string `json:"apiKey"`
		ApplicationID string `json:"applicationId"`
	}
	if err := json.Unmarshal([]byte(req.Credentials), &credential); err != nil ||
		strings.TrimSpace(credential.APIKey) == "" || !sendbirdSafeAppID(credential.ApplicationID) {
		return nil, contract.Errorf(contract.ErrCredentialInvalid, "The Sendbird Connection credential needs an apiKey and a valid applicationId.")
	}
	secret := credential.APIKey
	baseURL := e.baseURL
	if strings.Contains(baseURL, "%s") {
		baseURL = strings.ReplaceAll(baseURL, "%s", credential.ApplicationID)
	}
	input := req.Input
	if input == nil {
		input = map[string]any{}
	}
	if route.special {
		return e.channelCounts(ctx, baseURL, secret, input)
	}
	path := route.path
	for _, key := range []string{"user_id", "channel_url", "message_id", "banned_user_id", "muted_user_id"} {
		placeholder := "{" + key + "}"
		if !strings.Contains(path, placeholder) {
			continue
		}
		value := strings.TrimSpace(providers.ProviderStringValue(input[key]))
		if value == "" {
			return nil, contract.Errorf(contract.ErrInvalidInput, "%s is required.", key)
		}
		path = strings.ReplaceAll(path, placeholder, providers.JSEncode(value))
	}
	query := sendbirdQuery(input, route)
	headers := map[string]string{"Api-Token": secret, "accept": "application/json"}
	method := route.method
	if method == "" {
		method = http.MethodGet
	}
	var body any
	if route.forwardB || len(route.bodyKeys) > 0 {
		omit := sendbirdOmit(route.omitB)
		payload := map[string]any{}
		if route.forwardB {
			for key, value := range input {
				if !omit[key] && value != nil {
					payload[key] = value
				}
			}
		} else {
			for _, key := range route.bodyKeys {
				if value, ok := input[key]; ok && value != nil {
					payload[key] = value
				}
			}
		}
		if len(payload) > 0 {
			body = payload
			headers["content-type"] = "application/json"
		}
	}
	target := strings.TrimRight(baseURL, "/") + "/" + strings.TrimLeft(path, "/")
	if len(query) > 0 {
		target += "?" + query.Encode()
	}
	raw, status, err := providers.DoProviderCall(ctx, e.client, providers.ProviderCall{
		Method: method, URL: target, Headers: headers, Body: body,
	})
	if err != nil {
		return nil, providers.ProviderRedactError(err, secret)
	}
	payload, parseErr := providers.ProviderJSONValue(raw)
	if status < 200 || status >= 300 {
		message := providers.ProviderJSONErrorMessage(raw, "message", "error", "code", "detail")
		if message == "" {
			message = "sendbird request failed."
		}
		return nil, providers.ProviderRedactError(sendbirdStatusError(status, message), secret)
	}
	if parseErr != nil || payload == nil {
		if route.emptyOK && parseErr == nil {
			return map[string]any{"success": true}, nil
		}
		return nil, providers.ProviderRedactError(providers.ProviderStatusError(http.StatusBadGateway, "sendbird response body is empty or invalid"), secret)
	}
	return payload, nil
}

func (e *sendbirdExecutor) channelCounts(ctx context.Context, baseURL, secret string, input map[string]any) (any, error) {
	userID, err := providers.ProviderInputString(input, "user_id")
	if err != nil {
		return nil, err
	}
	filterQuery := func(state string) url.Values {
		query := url.Values{}
		query.Set("state", state)
		for _, key := range []string{"super_mode", "public_mode", "hidden_mode", "unread_filter", "distinct_mode"} {
			if value := providers.ProviderOptionalString(input, key); value != "" {
				query.Set(key, value)
			}
		}
		if values, err := sendbirdCSVString(input["custom_types"]); err == nil && values != "" {
			query.Set("custom_types", values)
		}
		return query
	}
	readCount := func(state string) (int, error) {
		target := strings.TrimRight(baseURL, "/") + "/users/" + providers.JSEncode(userID) + "/group_channel_count?" + filterQuery(state).Encode()
		raw, status, err := providers.DoProviderCall(ctx, e.client, providers.ProviderCall{
			Method: http.MethodGet, URL: target, Headers: map[string]string{"Api-Token": secret, "accept": "application/json"},
		})
		if err != nil {
			return 0, providers.ProviderRedactError(err, secret)
		}
		payload, parseErr := providers.ProviderJSONValue(raw)
		if status < 200 || status >= 300 {
			message := providers.ProviderJSONErrorMessage(raw, "message", "error", "code", "detail")
			if message == "" {
				message = "sendbird request failed."
			}
			return 0, providers.ProviderRedactError(sendbirdStatusError(status, message), secret)
		}
		record, ok := payload.(map[string]any)
		if parseErr != nil || !ok {
			return 0, providers.ProviderRedactError(providers.ProviderStatusError(http.StatusBadGateway, "sendbird response missing group_channel_count"), secret)
		}
		count, valid := providers.ProviderInteger(record["group_channel_count"])
		if !valid || count < 0 {
			return 0, providers.ProviderRedactError(providers.ProviderStatusError(http.StatusBadGateway, "sendbird response missing group_channel_count"), secret)
		}
		return count, nil
	}
	state := providers.ProviderOptionalString(input, "state")
	if state != "" {
		count, err := readCount(state)
		if err != nil {
			return nil, err
		}
		return map[string]any{
			"total":                 count,
			"joined":                boolCount(state == "joined_only", count),
			"invited":               boolCount(state == "invited_only" || state == "invited_by_friend" || state == "invited_by_non_friend", count),
			"invited_by_friend":     boolCount(state == "invited_by_friend", count),
			"invited_by_non_friend": boolCount(state == "invited_by_non_friend", count),
		}, nil
	}
	states := []string{"joined_only", "invited_only", "invited_by_friend", "invited_by_non_friend"}
	counts := make([]int, len(states))
	for i, name := range states {
		count, err := readCount(name)
		if err != nil {
			return nil, err
		}
		counts[i] = count
	}
	return map[string]any{
		"total":                 counts[0] + counts[1],
		"joined":                counts[0],
		"invited":               counts[1],
		"invited_by_friend":     counts[2],
		"invited_by_non_friend": counts[3],
	}, nil
}

func boolCount(ok bool, count int) int {
	if ok {
		return count
	}
	return 0
}

func sendbirdQuery(input map[string]any, route sendbirdRoute) url.Values {
	query := url.Values{}
	omit := sendbirdOmit(route.omitQ)
	if route.forwardQ {
		for key, value := range input {
			if omit[key] || value == nil {
				continue
			}
			if text, ok := sendbirdQueryValue(value); ok {
				query.Set(key, text)
			}
		}
	}
	for _, key := range route.queryKeys {
		if value, ok := input[key]; ok && value != nil {
			if text, ok := sendbirdQueryValue(value); ok {
				query.Set(key, text)
			}
		}
	}
	for _, key := range route.listQuery {
		if text, err := sendbirdCSVString(input[key]); err == nil && text != "" {
			query.Set(key, text)
		}
	}
	if route.messageList {
		if value, ok := input["with_sorted_metaarray"].(bool); ok {
			query.Set("with_sorted_metaarray", strconv.FormatBool(value))
		}
	}
	return query
}

func sendbirdQueryValue(value any) (string, bool) {
	switch typed := value.(type) {
	case string:
		return typed, true
	case bool:
		return strconv.FormatBool(typed), true
	case float64:
		return strconv.FormatFloat(typed, 'f', -1, 64), true
	case int:
		return strconv.Itoa(typed), true
	case []any:
		items := make([]string, 0, len(typed))
		for _, item := range typed {
			if text, ok := sendbirdQueryValue(item); ok {
				items = append(items, text)
			}
		}
		if len(items) == 0 {
			return "", false
		}
		return strings.Join(items, ","), true
	default:
		return "", false
	}
}

func sendbirdCSVString(value any) (string, error) {
	if text, ok := value.(string); ok {
		return strings.TrimSpace(text), nil
	}
	items, ok := value.([]any)
	if !ok {
		return "", contract.Errorf(contract.ErrInvalidInput, "must be an array")
	}
	values := make([]string, 0, len(items))
	for _, item := range items {
		text := strings.TrimSpace(providers.ProviderStringValue(item))
		if text != "" {
			values = append(values, text)
		}
	}
	if len(values) == 0 {
		return "", contract.Errorf(contract.ErrInvalidInput, "must not be empty")
	}
	return strings.Join(values, ","), nil
}

func sendbirdOmit(keys []string) map[string]bool {
	out := make(map[string]bool, len(keys))
	for _, key := range keys {
		out[key] = true
	}
	return out
}

func sendbirdSafeAppID(value string) bool {
	if value == "" {
		return false
	}
	for _, r := range value {
		if !((r >= 'a' && r <= 'z') || (r >= 'A' && r <= 'Z') || (r >= '0' && r <= '9') || r == '-') {
			return false
		}
	}
	return true
}

func sendbirdStatusError(status int, message string) error {
	if status == http.StatusTooManyRequests {
		return &contract.RuntimeError{Code: "rate_limited", Status: status, Message: message}
	}
	return providers.ProviderStatusError(status, message)
}
