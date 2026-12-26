package ai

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

const happyScribeAPIBaseURL = "https://www.happyscribe.com/api/v1"

type happyScribeExecutor struct {
	client  *http.Client
	baseURL string
}

func NewHappyScribeExecutor() *happyScribeExecutor {
	return &happyScribeExecutor{client: http.DefaultClient, baseURL: happyScribeAPIBaseURL}
}

func (e *happyScribeExecutor) Execute(ctx context.Context, req contract.ExecuteRequest) (any, error) {
	auth, secret, err := providers.ResolveAPIKeySecret(req.Credentials, "Happy Scribe", providers.APIKeyHeader("Authorization", "Bearer "))
	if err != nil {
		return nil, err
	}

	method, path := http.MethodGet, ""
	query := url.Values{}
	var body any
	input := req.Input
	switch req.ActionID {
	case "happy_scribe.list_organizations":
		path = "/organizations"
	case "happy_scribe.create_transcription_order":
		method, path = http.MethodPost, "/orders"
		order := map[string]any{}
		for key, inputKey := range map[string]string{"url": "mediaUrl", "language": "language", "service": "service"} {
			value, err := providers.ProviderInputString(input, inputKey)
			if err != nil {
				return nil, err
			}
			order[key] = value
		}
		happyScribeOptionalFields(order, input, map[string]string{
			"organizationId": "organization_id", "name": "name", "folder": "folder",
			"confirm": "confirm", "isSubtitle": "is_subtitle", "webhookUrl": "webhook_url",
		})
		if tags := happyScribeStringList(input["tags"]); len(tags) > 0 {
			order["tags"] = tags
		}
		body = map[string]any{"order": order}
	case "happy_scribe.create_translation_order":
		method, path = http.MethodPost, "/orders/translation"
		sourceID, err := providers.ProviderInputString(input, "sourceTranscriptionId")
		if err != nil {
			return nil, err
		}
		targets := happyScribeStringList(input["targetLanguages"])
		if len(targets) == 0 {
			return nil, contract.Errorf(contract.ErrInvalidInput, "targetLanguages must be a non-empty string array.")
		}
		service, err := providers.ProviderInputString(input, "service")
		if err != nil {
			return nil, err
		}
		order := map[string]any{"source_transcription_id": sourceID, "target_languages": targets, "service": service}
		happyScribeOptionalFields(order, input, map[string]string{"confirm": "confirm", "webhookUrl": "webhook_url"})
		body = map[string]any{"order": order}
	case "happy_scribe.get_order", "happy_scribe.confirm_order":
		id, err := providers.ProviderInputString(input, "orderId")
		if err != nil {
			return nil, err
		}
		path = "/orders/" + providers.JSEncode(id)
		if req.ActionID == "happy_scribe.confirm_order" {
			method = http.MethodPost
			path += "/confirm"
		}
	case "happy_scribe.list_transcriptions":
		path = "/transcriptions"
		orgID, err := happyScribeRequiredInt(input, "organizationId")
		if err != nil {
			return nil, err
		}
		query.Set("organization_id", strconv.Itoa(orgID))
		for inputKey, queryKey := range map[string]string{
			"page": "page", "perPage": "per_page", "folderId": "folder_id",
		} {
			if text := happyScribeScalar(input[inputKey]); text != "" {
				query.Set(queryKey, text)
			}
		}
		if tags := happyScribeStringList(input["tags"]); len(tags) > 0 {
			query.Set("tags", strings.Join(tags, ","))
		}
	case "happy_scribe.get_transcription", "happy_scribe.update_transcription", "happy_scribe.delete_transcription":
		id, err := providers.ProviderInputString(input, "transcriptionId")
		if err != nil {
			return nil, err
		}
		path = "/transcriptions/" + providers.JSEncode(id)
		switch req.ActionID {
		case "happy_scribe.update_transcription":
			method = http.MethodPatch
			transcription := map[string]any{}
			happyScribeOptionalFields(transcription, input, map[string]string{
				"organizationId": "organization_id", "name": "name",
				"sharingEnabled": "sharing_enabled", "folderId": "folder_id",
			})
			body = map[string]any{"transcription": transcription}
		case "happy_scribe.delete_transcription":
			method = http.MethodDelete
			if permanent, ok := input["permanent"].(bool); ok {
				query.Set("permanent", strconv.FormatBool(permanent))
			}
		}
	case "happy_scribe.create_export":
		method, path = http.MethodPost, "/exports"
		ids := happyScribeStringList(input["transcriptionIds"])
		if len(ids) == 0 {
			return nil, contract.Errorf(contract.ErrInvalidInput, "transcriptionIds must be a non-empty string array.")
		}
		format, err := providers.ProviderInputString(input, "format")
		if err != nil {
			return nil, err
		}
		export := map[string]any{"transcription_ids": ids, "format": format}
		happyScribeOptionalFields(export, input, map[string]string{
			"showTimestamps": "show_timestamps", "showSpeakers": "show_speakers",
			"showComments": "show_comments", "showHighlights": "show_highlights",
		})
		body = map[string]any{"export": export}
	case "happy_scribe.get_export":
		id, err := providers.ProviderInputString(input, "exportId")
		if err != nil {
			return nil, err
		}
		path = "/exports/" + providers.JSEncode(id)
	default:
		return nil, contract.Errorf(contract.ErrActionNotFound, "Action %s is not supported.", req.ActionID)
	}

	target := strings.TrimRight(e.baseURL, "/") + path
	if len(query) > 0 {
		target += "?" + query.Encode()
	}
	headers := map[string]string{auth.HeaderName: auth.HeaderValue, "accept": "application/json"}
	if body != nil {
		headers["content-type"] = "application/json"
	}
	raw, status, err := providers.DoProviderCall(ctx, e.client, providers.ProviderCall{
		Method: method, URL: target, Body: body, Headers: headers,
	})
	if err != nil {
		return nil, providers.ProviderRedactError(err, secret)
	}
	payload, parseErr := providers.ProviderJSONValue(raw)
	if status < 200 || status >= 300 {
		return nil, providers.ProviderStatusError(status, providers.ProviderRedactKey(happyScribeErrorMessage(payload, status), secret))
	}
	if parseErr != nil {
		return nil, parseErr
	}

	return happyScribeShape(req.ActionID, payload, input)
}

func happyScribeShape(actionID string, payload any, input map[string]any) (any, error) {
	switch actionID {
	case "happy_scribe.list_organizations":
		items := []any{}
		if record, ok := payload.(map[string]any); ok {
			if list, ok := record["organizations"].([]any); ok {
				items = list
			}
		} else if list, ok := payload.([]any); ok {
			items = list
		}
		return map[string]any{"organizations": items, "raw": payload}, nil
	case "happy_scribe.list_transcriptions":
		items := []any{}
		if record, ok := payload.(map[string]any); ok {
			if list, ok := record["results"].([]any); ok {
				items = list
			}
		} else if list, ok := payload.([]any); ok {
			items = list
		}
		return map[string]any{"transcriptions": items, "raw": payload}, nil
	case "happy_scribe.confirm_order":
		return map[string]any{"confirmed": true, "orderId": input["orderId"]}, nil
	case "happy_scribe.delete_transcription":
		return map[string]any{"deleted": true, "transcriptionId": input["transcriptionId"]}, nil
	default:
		key := strings.TrimPrefix(actionID, "happy_scribe.")
		switch {
		case strings.Contains(key, "order"):
			return map[string]any{"order": payload}, nil
		case strings.Contains(key, "export"):
			return map[string]any{"export": payload}, nil
		case key == "get_transcription" || key == "update_transcription":
			return map[string]any{"transcription": payload}, nil
		default:
			return payload, nil
		}
	}
}

func happyScribeOptionalFields(dst, input map[string]any, fields map[string]string) {
	for inputKey, dstKey := range fields {
		if value, ok := input[inputKey]; ok && value != nil {
			dst[dstKey] = value
		}
	}
}

func happyScribeStringList(value any) []string {
	items, ok := value.([]any)
	if !ok {
		return nil
	}
	values := make([]string, 0, len(items))
	for _, item := range items {
		if text, ok := item.(string); ok && strings.TrimSpace(text) != "" {
			values = append(values, strings.TrimSpace(text))
		}
	}

	return values
}

func happyScribeRequiredInt(input map[string]any, key string) (int, error) {
	value, ok := input[key]
	if !ok || value == nil {
		return 0, contract.Errorf(contract.ErrInvalidInput, "%s must be an integer.", key)
	}
	switch typed := value.(type) {
	case int:
		return typed, nil
	case float64:
		if typed == float64(int64(typed)) {
			return int(typed), nil
		}
	}

	return 0, contract.Errorf(contract.ErrInvalidInput, "%s must be an integer.", key)
}

func happyScribeScalar(value any) string {
	switch typed := value.(type) {
	case nil:
		return ""
	case string:
		return typed
	case int:
		return strconv.Itoa(typed)
	case float64:
		return strconv.FormatFloat(typed, 'f', -1, 64)
	case bool:
		return strconv.FormatBool(typed)
	default:
		return ""
	}
}

func happyScribeErrorMessage(payload any, status int) string {
	if record, ok := payload.(map[string]any); ok {
		for _, key := range []string{"error", "message", "detail"} {
			if text, ok := record[key].(string); ok && text != "" {
				return text
			}
		}
	}

	return fmt.Sprintf("Happy Scribe request failed with status %d", status)
}
