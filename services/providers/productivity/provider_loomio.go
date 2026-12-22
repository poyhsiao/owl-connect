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

const loomioBaseURL = "https://www.loomio.com/api/b2"

type loomioExecutor struct {
	client  *http.Client
	baseURL string
}

func NewLoomioExecutor() *loomioExecutor {
	return &loomioExecutor{client: http.DefaultClient, baseURL: loomioBaseURL}
}

func (e *loomioExecutor) Execute(ctx context.Context, req contract.ExecuteRequest) (any, error) {
	switch req.ActionID {
	case "loomio.list_polls", "loomio.get_poll":
	default:
		return nil, contract.Errorf(contract.ErrActionNotFound, "Action %s is not supported.", req.ActionID)
	}

	auth, err := providers.ResolveAPIKey(req.Credentials, "Loomio", providers.APIKeyQuery("api_key"))
	if err != nil {
		return nil, err
	}

	path := "/polls"
	query := url.Values{}
	query.Set(auth.QueryName, auth.QueryValue)
	if req.ActionID == "loomio.list_polls" {
		groupID, ok, err := providers.ProviderOptionalInt(req.Input, "groupId")
		if err != nil || !ok || groupID <= 0 {
			return nil, contract.Errorf(contract.ErrInvalidInput, "groupId must be a positive integer.")
		}
		query.Set("group_id", strconv.Itoa(groupID))
		if status := strings.TrimSpace(providers.ProviderOptionalString(req.Input, "status")); status != "" {
			query.Set("status", status)
		}
		if limit, ok, err := providers.ProviderOptionalInt(req.Input, "limit"); err != nil {
			return nil, err
		} else if ok {
			if limit <= 0 {
				return nil, contract.Errorf(contract.ErrInvalidInput, "limit must be a positive integer.")
			}
			query.Set("limit", strconv.Itoa(limit))
		}
		if offset, ok, err := providers.ProviderOptionalInt(req.Input, "offset"); err != nil {
			return nil, err
		} else if ok {
			if offset < 0 {
				return nil, contract.Errorf(contract.ErrInvalidInput, "offset must be a non-negative integer.")
			}
			query.Set("offset", strconv.Itoa(offset))
		}
	} else {
		pollIDOrKey, err := providers.ProviderInputString(req.Input, "pollIdOrKey")
		if err != nil {
			return nil, err
		}
		path += "/" + url.PathEscape(pollIDOrKey)
	}

	raw, status, err := providers.DoProviderCall(ctx, e.client, providers.ProviderCall{
		Method: http.MethodGet,
		URL:    e.baseURL + path + "?" + query.Encode(),
	})
	if err != nil {
		return nil, providers.ProviderRedactError(err, auth.QueryValue)
	}

	var payload any
	if text := strings.TrimSpace(string(raw)); text != "" {
		if err := json.Unmarshal(raw, &payload); err != nil {
			payload = text
		}
	}
	if status < 200 || status >= 300 {
		message := loomioErrorMessage(payload)
		if message == "" {
			message = "loomio request failed with status " + strconv.Itoa(status)
		}
		return nil, providers.ProviderStatusError(status, providers.ProviderRedactKey(message, auth.QueryValue))
	}

	if req.ActionID == "loomio.list_polls" {
		return loomioNormalizePollList(payload)
	}
	poll, err := loomioNormalizePollDetail(payload)
	if err != nil {
		return nil, err
	}

	return map[string]any{"poll": poll}, nil
}

func loomioErrorMessage(payload any) string {
	if text, ok := payload.(string); ok && strings.TrimSpace(text) != "" {
		trimmed := strings.TrimSpace(text)
		if len(trimmed) > 300 {
			trimmed = trimmed[:300]
		}
		return trimmed
	}
	record, ok := payload.(map[string]any)
	if !ok {
		return ""
	}
	if errors, ok := record["error"].([]any); ok {
		for _, value := range errors {
			if text, ok := value.(string); ok && strings.TrimSpace(text) != "" {
				return strings.TrimSpace(text)
			}
		}
	}
	for _, key := range []string{"message", "error", "detail"} {
		if text, ok := record[key].(string); ok && strings.TrimSpace(text) != "" {
			return strings.TrimSpace(text)
		}
	}

	return ""
}

func loomioNormalizePollList(payload any) (any, error) {
	record, err := loomioObjectPayload(payload, "loomio poll list")
	if err != nil {
		return nil, err
	}
	items, ok := record["polls"].([]any)
	if !ok {
		return nil, contract.Errorf(contract.ErrProviderRequest, "loomio poll list polls must be an array.")
	}
	polls := make([]any, 0, len(items))
	for _, item := range items {
		poll, err := loomioNormalizePollBase(item)
		if err != nil {
			return nil, err
		}
		polls = append(polls, poll)
	}
	meta, _ := record["meta"].(map[string]any)
	total := len(polls)
	if value, ok := loomioInteger(meta["total"]); ok {
		total = value
	}
	var rawMeta any
	if meta != nil {
		rawMeta = meta
	}

	return map[string]any{"polls": polls, "total": total, "rawMeta": rawMeta}, nil
}

func loomioNormalizePollDetail(payload any) (map[string]any, error) {
	record, err := loomioObjectPayload(payload, "loomio poll detail")
	if err != nil {
		return nil, err
	}
	poll, err := loomioNormalizePollBase(record)
	if err != nil {
		return nil, err
	}
	poll["status"] = loomioNullableString(record, "status")
	poll["details"] = loomioNullableString(record, "details")
	poll["options"] = loomioNormalizeOptions(record["options"])

	return poll, nil
}

func loomioNormalizePollBase(payload any) (map[string]any, error) {
	record, err := loomioObjectPayload(payload, "loomio poll summary")
	if err != nil {
		return nil, err
	}
	id, ok := loomioInteger(record["id"])
	if !ok || id <= 0 {
		return nil, contract.Errorf(contract.ErrProviderRequest, "Loomio poll id must be a positive integer.")
	}

	return map[string]any{
		"id":             id,
		"key":            loomioNullableString(record, "key"),
		"title":          loomioNullableString(record, "title"),
		"pollType":       loomioNullableString(record, "poll_type", "pollType"),
		"groupId":        loomioNullableInteger(record, "group_id", "groupId"),
		"authorId":       loomioNullableInteger(record, "author_id", "authorId"),
		"discussionId":   loomioNullableInteger(record, "discussion_id", "discussionId"),
		"createdAt":      loomioNullableString(record, "created_at", "createdAt"),
		"closingAt":      loomioNullableString(record, "closing_at", "closingAt"),
		"closedAt":       loomioNullableString(record, "closed_at", "closedAt"),
		"currentOutcome": loomioNullableObject(record, "current_outcome", "currentOutcome"),
		"raw":            record,
	}, nil
}

func loomioNormalizeOptions(value any) []any {
	items, ok := value.([]any)
	if !ok {
		return []any{}
	}
	options := make([]any, 0, len(items))
	for _, item := range items {
		record, ok := item.(map[string]any)
		if !ok {
			continue
		}
		id, ok := loomioInteger(record["id"])
		if !ok || id <= 0 {
			continue
		}
		options = append(options, map[string]any{
			"id":       id,
			"name":     loomioNullableString(record, "name"),
			"priority": loomioNullableInteger(record, "priority"),
			"icon":     loomioNullableString(record, "icon"),
			"color":    loomioNullableString(record, "color"),
			"prompt":   loomioNullableString(record, "prompt"),
			"meaning":  loomioNullableString(record, "meaning"),
			"raw":      record,
		})
	}

	return options
}

func loomioObjectPayload(payload any, label string) (map[string]any, error) {
	record, ok := payload.(map[string]any)
	if !ok {
		return nil, contract.Errorf(contract.ErrProviderRequest, "%s response must be a JSON object.", label)
	}

	return record, nil
}

func loomioNullableString(record map[string]any, keys ...string) any {
	for _, key := range keys {
		value, present := record[key]
		if !present {
			continue
		}
		if value == nil {
			return nil
		}
		if text, ok := value.(string); ok {
			return text
		}
	}

	return nil
}

func loomioNullableInteger(record map[string]any, keys ...string) any {
	for _, key := range keys {
		value, present := record[key]
		if !present {
			continue
		}
		if parsed, ok := loomioInteger(value); ok {
			return parsed
		}
		if value == nil {
			return nil
		}
	}

	return nil
}

func loomioNullableObject(record map[string]any, keys ...string) any {
	for _, key := range keys {
		value, present := record[key]
		if !present {
			continue
		}
		if value == nil {
			return nil
		}
		if object, ok := value.(map[string]any); ok {
			return object
		}
	}

	return nil
}

func loomioInteger(value any) (int, bool) {
	switch typed := value.(type) {
	case float64:
		if typed == float64(int64(typed)) {
			return int(typed), true
		}
	case int:
		return typed, true
	case string:
		if strings.TrimSpace(typed) == "" {
			return 0, false
		}
		parsed, err := strconv.Atoi(strings.TrimSpace(typed))
		if err == nil {
			return parsed, true
		}
	}

	return 0, false
}
