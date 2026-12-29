package comms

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

const dailyDefaultBaseURL = "https://api.daily.co/v1"

type dailyExecutor struct {
	client  *http.Client
	baseURL string
}

func NewDailyExecutor() *dailyExecutor {
	return &dailyExecutor{client: http.DefaultClient, baseURL: dailyDefaultBaseURL}
}

func (e *dailyExecutor) Execute(ctx context.Context, req contract.ExecuteRequest) (any, error) {
	method := http.MethodGet
	path := "/"
	query := url.Values{}
	body := map[string]any{}
	switch req.ActionID {
	case "daily.get_domain_config":
	case "daily.list_rooms":
		path = "/rooms"
		if value, ok, err := providers.ProviderOptionalInt(req.Input, "limit"); err != nil {
			return nil, err
		} else if ok {
			query.Set("limit", strconv.Itoa(value))
		}
		for _, field := range []string{"starting_after", "ending_before"} {
			if value, ok := req.Input[field].(string); ok && strings.TrimSpace(value) != "" {
				query.Set(field, value)
			}
		}
	case "daily.create_room":
		method, path = http.MethodPost, "/rooms"
		if name, ok := req.Input["name"].(string); ok && strings.TrimSpace(name) != "" {
			body["name"] = name
		}
		if err := dailyPrivacy(req.Input, body); err != nil {
			return nil, err
		}
		if properties, ok := req.Input["properties"].(map[string]any); ok {
			body["properties"] = properties
		}
	case "daily.get_room", "daily.update_room", "daily.delete_room":
		roomName, err := dailyRoomName(req.Input)
		if err != nil {
			return nil, err
		}
		path = "/rooms/" + providers.JSEncode(roomName)
		switch req.ActionID {
		case "daily.update_room":
			method = http.MethodPost
			if err := dailyPrivacy(req.Input, body); err != nil {
				return nil, err
			}
			if properties, ok := req.Input["properties"].(map[string]any); ok {
				body["properties"] = properties
			}
		case "daily.delete_room":
			method = http.MethodDelete
		}
	case "daily.create_meeting_token":
		method, path = http.MethodPost, "/meeting-tokens"
		properties, ok := req.Input["properties"].(map[string]any)
		if !ok {
			return nil, contract.Errorf(contract.ErrInvalidInput, "properties must be an object.")
		}
		body["properties"] = properties
	default:
		return nil, contract.Errorf(contract.ErrActionNotFound, "Action %s is not supported.", req.ActionID)
	}

	auth, secret, err := providers.ResolveAPIKeySecret(req.Credentials, "Daily", providers.APIKeyHeader("Authorization", "Bearer "))
	if err != nil {
		return nil, err
	}
	call := providers.ProviderCall{
		Method:  method,
		URL:     strings.TrimRight(e.baseURL, "/") + path + dailyQuerySuffix(query),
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
		return nil, providers.ProviderStatusError(http.StatusBadGateway, "Daily returned malformed JSON")
	}
	record, ok := payload.(map[string]any)
	if !ok {
		return nil, providers.ProviderStatusError(http.StatusBadGateway, "Daily response must be an object")
	}
	if status < 200 || status >= 300 {
		return nil, providers.ProviderStatusError(status, providers.ProviderRedactKey(dailyErrorMessage(record, status), secret))
	}

	switch req.ActionID {
	case "daily.get_domain_config":
		return map[string]any{"domain": record}, nil
	case "daily.list_rooms":
		items, _ := record["data"].([]any)
		if items == nil {
			return nil, providers.ProviderStatusError(http.StatusBadGateway, "Daily data must be an array")
		}
		result := map[string]any{"rooms": items, "raw": record}
		if count, ok, err := providers.ProviderOptionalInt(record, "total_count"); err == nil && ok {
			result["total_count"] = float64(count)
		}
		return result, nil
	case "daily.delete_room":
		deleted, ok := record["deleted"].(bool)
		if !ok {
			return nil, providers.ProviderStatusError(http.StatusBadGateway, "Daily delete room response missing deleted")
		}
		name, _ := record["name"].(string)
		if name == "" {
			name, _ = req.Input["room_name"].(string)
		}
		return map[string]any{"deleted": deleted, "name": name}, nil
	case "daily.create_meeting_token":
		token, ok := record["token"].(string)
		if !ok || strings.TrimSpace(token) == "" {
			return nil, providers.ProviderStatusError(http.StatusBadGateway, "Daily token is missing")
		}
		return map[string]any{"token": token}, nil
	default:
		return map[string]any{"room": record}, nil
	}
}

func dailyRoomName(input map[string]any) (string, error) {
	name, err := providers.ProviderInputString(input, "room_name")
	if err != nil {
		return "", err
	}
	if name == "." || name == ".." {
		return "", contract.Errorf(contract.ErrInvalidInput, "room_name cannot be a dot segment.")
	}
	return name, nil
}

func dailyPrivacy(input, body map[string]any) error {
	if value, ok := input["privacy"]; ok && value != nil {
		text, ok := value.(string)
		if !ok || (text != "public" && text != "private") {
			return contract.Errorf(contract.ErrInvalidInput, "privacy must be public or private.")
		}
		body["privacy"] = text
	}
	return nil
}

func dailyQuerySuffix(query url.Values) string {
	if len(query) == 0 {
		return ""
	}
	return "?" + query.Encode()
}

func dailyErrorMessage(record map[string]any, status int) string {
	for _, key := range []string{"info", "error"} {
		if text, ok := record[key].(string); ok && strings.TrimSpace(text) != "" {
			return strings.TrimSpace(text)
		}
	}
	return fmt.Sprintf("Daily request failed with HTTP %d", status)
}
