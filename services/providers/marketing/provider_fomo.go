package marketing

import (
	"context"
	"math"
	"net/http"
	"net/url"
	"strconv"
	"strings"

	"app/services/contract"
	"app/services/providers"
)

const fomoBaseURL = "https://api.fomo.com/api/v1"

var fomoEventBodyKeys = []string{
	"event_type_id", "event_type_tag", "url", "first_name", "email_address", "ip_address",
	"city", "province", "country", "title", "external_id", "image_url", "created_at",
	"custom_event_fields_attributes",
}

var fomoEventNullableKeys = []string{
	"event_type_tag", "url", "first_name", "email_address", "ip_address", "city", "province",
	"country", "title", "external_id", "image_url", "message", "link", "created_at",
}

type fomoExecutor struct {
	client  *http.Client
	baseURL string
}

func NewFomoExecutor() *fomoExecutor {
	return &fomoExecutor{client: http.DefaultClient, baseURL: fomoBaseURL}
}

func (e *fomoExecutor) Execute(ctx context.Context, req contract.ExecuteRequest) (any, error) {
	auth, secret, err := providers.ResolveAPIKeySecret(req.Credentials, "Fomo", providers.APIKeyHeader("Authorization", "Token "))
	if err != nil {
		return nil, err
	}

	var method, path string
	var body any
	query := url.Values{}
	page, perPage := fomoPositiveInt(req.Input, "page"), fomoPositiveInt(req.Input, "per_page")
	switch req.ActionID {
	case "fomo.list_events":
		if _, ok, err := providers.ProviderOptionalInt(req.Input, "page"); err != nil || (ok && page == 0) {
			return nil, contract.Errorf(contract.ErrInvalidInput, "page must be a positive integer.")
		}
		if _, ok, err := providers.ProviderOptionalInt(req.Input, "per_page"); err != nil || (ok && perPage == 0) {
			return nil, contract.Errorf(contract.ErrInvalidInput, "per_page must be a positive integer.")
		}
		path = "/applications/me/events"
		query.Set("show_meta", "true")
		if page > 0 {
			query.Set("page", strconv.Itoa(page))
		}
		if perPage > 0 {
			query.Set("per_page", strconv.Itoa(perPage))
		}
		for _, key := range []string{"order_by", "order_direction"} {
			if value := providers.ProviderOptionalString(req.Input, key); value != "" {
				query.Set(key, value)
			}
		}
	case "fomo.get_event", "fomo.delete_event":
		id, err := fomoEventID(req.Input["id"])
		if err != nil {
			return nil, err
		}
		path = "/applications/me/events/" + providers.JSEncode(id)
		if req.ActionID == "fomo.delete_event" {
			method = http.MethodDelete
		}
	case "fomo.create_event":
		if err := fomoValidateCreate(req.Input); err != nil {
			return nil, err
		}
		method, path, body = http.MethodPost, "/applications/me/events", map[string]any{"event": fomoEventBody(req.Input)}
	case "fomo.update_event":
		id, err := fomoEventID(req.Input["id"])
		if err != nil {
			return nil, err
		}
		if req.Input["event_type_id"] != nil && req.Input["event_type_tag"] != nil {
			return nil, contract.Errorf(contract.ErrInvalidInput, "Only one of event_type_id or event_type_tag can be provided.")
		}
		method, path, body = http.MethodPatch, "/applications/me/events/"+providers.JSEncode(id), map[string]any{"event": fomoEventBody(req.Input)}
	default:
		return nil, contract.Errorf(contract.ErrActionNotFound, "Action %s is not supported.", req.ActionID)
	}
	if method == "" {
		method = http.MethodGet
	}
	target := strings.TrimRight(e.baseURL, "/") + path
	if encoded := query.Encode(); encoded != "" {
		target += "?" + encoded
	}

	raw, status, err := providers.DoProviderCall(ctx, e.client, providers.ProviderCall{
		Method:  method,
		URL:     target,
		Headers: map[string]string{"Authorization": auth.HeaderValue},
		Body:    body,
	})
	if err != nil {
		return nil, providers.ProviderRedactError(err, secret)
	}
	payload, decodeErr := providers.ProviderJSONValue(raw)
	if status < 200 || status >= 300 {
		message := fomoErrorMessage(payload)
		if message == "" {
			message = "Fomo API request failed with status " + strconv.Itoa(status)
		}
		return nil, providers.ProviderStatusError(status, providers.ProviderRedactKey(message, secret))
	}
	if decodeErr != nil {
		return nil, providers.ProviderRedactError(decodeErr, secret)
	}
	if payload == nil {
		payload = map[string]any{}
	}

	switch req.ActionID {
	case "fomo.list_events":
		return fomoNormalizeEventList(payload, page, perPage), nil
	case "fomo.create_event", "fomo.update_event", "fomo.get_event":
		object, ok := payload.(map[string]any)
		if !ok {
			return nil, contract.Errorf(contract.ErrProviderRequest, "Fomo returned an invalid event payload.")
		}
		event := object
		if nested, ok := object["event"].(map[string]any); ok {
			event = nested
		}
		return map[string]any{"event": fomoNormalizeEvent(event)}, nil
	default:
		object, _ := payload.(map[string]any)
		return map[string]any{"message": fomoNullableString(object["message"]), "raw": object}, nil
	}
}

func fomoPositiveInt(input map[string]any, key string) int {
	value, ok, err := providers.ProviderOptionalInt(input, key)
	if err != nil || !ok || value < 1 {
		return 0
	}

	return value
}

func fomoEventID(value any) (string, error) {
	switch typed := value.(type) {
	case float64:
		if !math.IsNaN(typed) && !math.IsInf(typed, 0) {
			return strconv.FormatFloat(typed, 'f', -1, 64), nil
		}
	case int:
		return strconv.Itoa(typed), nil
	case string:
		if strings.TrimSpace(typed) != "" {
			return strings.TrimSpace(typed), nil
		}
	}

	return "", contract.Errorf(contract.ErrInvalidInput, "id is required.")
}

func fomoValidateCreate(input map[string]any) error {
	hasID := input["event_type_id"] != nil
	hasTag := input["event_type_tag"] != nil
	if hasID == hasTag {
		return contract.Errorf(contract.ErrInvalidInput, "Exactly one of event_type_id or event_type_tag is required.")
	}

	return nil
}

func fomoEventBody(input map[string]any) map[string]any {
	body := map[string]any{}
	for _, key := range fomoEventBodyKeys {
		if value := input[key]; value != nil {
			body[key] = value
		}
	}

	return body
}

func fomoNormalizeEvent(event map[string]any) map[string]any {
	out := map[string]any{
		"id":                               fomoIDValue(event["id"]),
		"event_type_id":                    fomoIDValue(event["event_type_id"]),
		"created_at_to_seconds_from_epoch": nil,
		"custom_event_fields_attributes":   []any{},
		"raw":                              event,
	}
	for _, key := range fomoEventNullableKeys {
		out[key] = fomoNullableString(event[key])
	}
	if value, ok := event["created_at_to_seconds_from_epoch"].(float64); ok {
		out["created_at_to_seconds_from_epoch"] = value
	}
	if list, ok := event["custom_event_fields_attributes"].([]any); ok {
		fields := make([]any, 0, len(list))
		for _, item := range list {
			if object, ok := item.(map[string]any); ok {
				fields = append(fields, object)
			}
		}
		out["custom_event_fields_attributes"] = fields
	}

	return out
}

func fomoNormalizeEventList(payload any, page, perPage int) map[string]any {
	var raw map[string]any
	var events []any
	if list, ok := payload.([]any); ok {
		events = list
		raw = map[string]any{"events": list}
	} else if object, ok := payload.(map[string]any); ok {
		raw = object
		if list, ok := object["events"].([]any); ok {
			events = list
		}
	} else {
		return map[string]any{"events": []any{}, "meta": map[string]any{"per_page": perPage, "page": 1, "total_count": 0, "total_pages": 1}, "raw": map[string]any{}}
	}
	normalized := make([]any, 0, len(events))
	for _, item := range events {
		if object, ok := item.(map[string]any); ok {
			normalized = append(normalized, fomoNormalizeEvent(object))
		}
	}
	meta := map[string]any{}
	if object, ok := raw["meta"].(map[string]any); ok {
		meta = object
	}
	count := len(normalized)
	pPer := fomoMetaInt(meta["per_page"], perPage, count)
	pPage := fomoMetaInt(meta["page"], page, 1)
	total := fomoMetaInt(meta["total_count"], 0, count)
	pages := fomoMetaInt(meta["total_pages"], 0, 1)
	if meta["total_pages"] == nil && pPer > 0 {
		pages = int(math.Ceil(float64(total) / float64(pPer)))
	}

	return map[string]any{
		"events": normalized,
		"meta":   map[string]any{"per_page": pPer, "page": pPage, "total_count": total, "total_pages": pages},
		"raw":    raw,
	}
}

func fomoMetaInt(value any, fallback, defaultValue int) int {
	if number, ok := value.(float64); ok && number == math.Trunc(number) {
		return int(number)
	}
	if fallback > 0 {
		return fallback
	}

	return defaultValue
}

func fomoIDValue(value any) any {
	if number, ok := value.(float64); ok {
		return number
	}
	if text := fomoNullableString(value); text != nil {
		return text
	}

	return nil
}

func fomoNullableString(value any) any {
	if text, ok := value.(string); ok && strings.TrimSpace(text) != "" {
		return text
	}

	return nil
}

func fomoErrorMessage(payload any) string {
	object, ok := payload.(map[string]any)
	if !ok {
		return ""
	}
	for _, key := range []string{"error", "message", "errors"} {
		if text, ok := object[key].(string); ok && strings.TrimSpace(text) != "" {
			return text
		}
	}

	return ""
}
