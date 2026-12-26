package productivity

import (
	"context"
	"fmt"
	"net/http"
	"net/url"
	"strconv"
	"strings"

	"app/services/contract"
	"app/services/providers"
)

const dailybotDefaultBaseURL = "https://api.dailybot.com"

type dailybotExecutor struct {
	client  *http.Client
	baseURL string
}

func NewDailybotExecutor() *dailybotExecutor {
	return &dailybotExecutor{client: http.DefaultClient, baseURL: dailybotDefaultBaseURL}
}

func (e *dailybotExecutor) Execute(ctx context.Context, req contract.ExecuteRequest) (any, error) {
	method := http.MethodGet
	path := ""
	query := url.Values{}
	body := map[string]any{}
	field := ""
	listField := ""
	switch req.ActionID {
	case "dailybot.get_me":
		path, field = "/v1/me/", "profile"
	case "dailybot.get_organization":
		path, field = "/v1/organization/", "organization"
	case "dailybot.list_users":
		path, listField = "/v1/users/", "users"
		if value, ok := req.Input["is_active"].(bool); ok {
			query.Set("is_active", strconv.FormatBool(value))
		}
		dailybotOptionalQuery(query, req.Input, "role")
		if err := dailybotPageQuery(query, req.Input); err != nil {
			return nil, err
		}
	case "dailybot.get_user":
		id, err := dailybotSegment(req.Input, "user_uuid")
		if err != nil {
			return nil, err
		}
		path, field = "/v1/users/"+providers.JSEncode(id)+"/", "user"
	case "dailybot.list_teams":
		path, listField = "/v1/teams/", "teams"
		if err := dailybotPageQuery(query, req.Input); err != nil {
			return nil, err
		}
	case "dailybot.get_team":
		id, err := dailybotSegment(req.Input, "team_id")
		if err != nil {
			return nil, err
		}
		path, field = "/v1/teams/"+providers.JSEncode(id)+"/", "team"
	case "dailybot.list_team_members":
		id, err := dailybotSegment(req.Input, "team_id")
		if err != nil {
			return nil, err
		}
		path, listField = "/v1/teams/"+providers.JSEncode(id)+"/members/", "members"
	case "dailybot.send_message":
		method, path, field = http.MethodPost, "/v1/messaging/send-message/", "delivery"
		targetType, err := providers.ProviderInputString(req.Input, "target_type")
		if err != nil {
			return nil, err
		}
		if !dailybotOneOf(targetType, "user", "team", "channel") {
			return nil, contract.Errorf(contract.ErrInvalidInput, "target_type must be user, team or channel.")
		}
		body["target_type"] = targetType
		body["target_uuid"], err = providers.ProviderInputString(req.Input, "target_uuid")
		if err != nil {
			return nil, err
		}
		body["message"], err = providers.ProviderInputString(req.Input, "message")
		if err != nil {
			return nil, err
		}
		if platform, ok := req.Input["platform"].(string); ok && platform != "" {
			if !dailybotOneOf(platform, "slack", "msteams", "discord", "google_chat") {
				return nil, contract.Errorf(contract.ErrInvalidInput, "platform must be slack, msteams, discord or google_chat.")
			}
			body["platform"] = platform
		}
	case "dailybot.send_email":
		method, path, field = http.MethodPost, "/v1/messaging/send-email/", "delivery"
		for _, key := range []string{"user_uuid", "subject", "body"} {
			value, err := providers.ProviderInputString(req.Input, key)
			if err != nil {
				return nil, err
			}
			body[key] = value
		}
	case "dailybot.open_conversation":
		method, path, field = http.MethodPost, "/v1/messaging/open-conversation/", "conversation"
		id, err := providers.ProviderInputString(req.Input, "user_uuid")
		if err != nil {
			return nil, err
		}
		body["user_uuid"] = id
		if value, ok := req.Input["initial_message"].(string); ok && value != "" {
			body["initial_message"] = value
		}
	default:
		return nil, contract.Errorf(contract.ErrActionNotFound, "Action %s is not supported.", req.ActionID)
	}

	auth, secret, err := providers.ResolveAPIKeySecret(req.Credentials, "Dailybot", providers.APIKeyHeader("X-API-KEY", ""))
	if err != nil {
		return nil, err
	}
	call := providers.ProviderCall{
		Method:  method,
		URL:     strings.TrimRight(e.baseURL, "/") + path + dailybotQuerySuffix(query),
		Headers: map[string]string{auth.HeaderName: auth.HeaderValue},
	}
	if len(body) > 0 {
		call.Body = body
	}
	raw, status, err := providers.DoProviderCall(ctx, e.client, call)
	if err != nil {
		return nil, providers.ProviderRedactError(err, secret)
	}
	payload, err := providers.ProviderJSONValue(raw)
	if err != nil {
		return nil, providers.ProviderStatusError(http.StatusBadGateway, "Dailybot returned invalid JSON")
	}
	if status < 200 || status >= 300 {
		return nil, providers.ProviderStatusError(status, providers.ProviderRedactKey(dailybotErrorMessage(payload, status), secret))
	}
	record, _ := payload.(map[string]any)
	if record == nil {
		record = map[string]any{}
	}
	if listField != "" {
		count, _, _ := providers.ProviderOptionalInt(record, "count")
		items, _ := record["results"].([]any)
		if items == nil {
			items = []any{}
		}
		return map[string]any{
			"count":   float64(count),
			listField: dailybotObjects(items),
		}, nil
	}
	return map[string]any{field: record}, nil
}

func dailybotSegment(input map[string]any, name string) (string, error) {
	value, err := providers.ProviderInputString(input, name)
	if err != nil {
		return "", err
	}
	if value == "." || value == ".." {
		return "", contract.Errorf(contract.ErrInvalidInput, "%s cannot be a dot segment.", name)
	}
	return value, nil
}

func dailybotOptionalQuery(query url.Values, input map[string]any, fields ...string) {
	for _, field := range fields {
		if value, ok := input[field].(string); ok && strings.TrimSpace(value) != "" {
			if field == "role" && !dailybotOneOf(value, "admin", "member") {
				continue
			}
			query.Set(field, value)
		}
	}
}

func dailybotPageQuery(query url.Values, input map[string]any) error {
	for _, field := range []string{"limit", "offset"} {
		value, ok, err := providers.ProviderOptionalInt(input, field)
		if err != nil {
			return err
		}
		if ok {
			if value < 0 {
				return contract.Errorf(contract.ErrInvalidInput, "%s must be a non-negative integer.", field)
			}
			query.Set(field, strconv.Itoa(value))
		}
	}
	return nil
}

func dailybotQuerySuffix(query url.Values) string {
	if len(query) == 0 {
		return ""
	}
	return "?" + query.Encode()
}

func dailybotOneOf(value string, allowed ...string) bool {
	for _, candidate := range allowed {
		if value == candidate {
			return true
		}
	}
	return false
}

func dailybotObjects(items []any) []any {
	result := make([]any, 0, len(items))
	for _, item := range items {
		if record, ok := item.(map[string]any); ok {
			result = append(result, record)
		} else {
			result = append(result, map[string]any{})
		}
	}
	return result
}

func dailybotErrorMessage(payload any, status int) string {
	if record, ok := payload.(map[string]any); ok {
		for _, key := range []string{"detail", "message"} {
			if text, ok := record[key].(string); ok && strings.TrimSpace(text) != "" {
				return strings.TrimSpace(text)
			}
		}
		if errors, ok := record["errors"].([]any); ok && len(errors) > 0 {
			if text, ok := errors[0].(string); ok && strings.TrimSpace(text) != "" {
				return strings.TrimSpace(text)
			}
			if entry, ok := errors[0].(map[string]any); ok {
				if text, ok := entry["message"].(string); ok && strings.TrimSpace(text) != "" {
					return strings.TrimSpace(text)
				}
			}
		}
	}
	return fmt.Sprintf("Dailybot request failed with status %d", status)
}
