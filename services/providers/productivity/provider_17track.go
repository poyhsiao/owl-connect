package productivity

import (
	"context"
	"encoding/json"
	"net/http"
	"strings"

	"app/services/contract"
	"app/services/providers"
)

const seventeenTrackBaseURL = "https://api.17track.net/track/v2.4"

const seventeenTrackMaxResponseBytes = 1 << 20

// seventeenTrackExecutor implements the 17TRACK tracking actions.
type seventeenTrackExecutor struct {
	client  *http.Client
	baseURL string
}

func New17TrackExecutor() *seventeenTrackExecutor {
	return &seventeenTrackExecutor{client: http.DefaultClient, baseURL: seventeenTrackBaseURL}
}

func (e *seventeenTrackExecutor) Execute(ctx context.Context, req contract.ExecuteRequest) (any, error) {
	auth, secret, err := providers.ResolveAPIKeySecret(req.Credentials, "17TRACK", providers.APIKeyHeader("17token", ""))
	if err != nil {
		return nil, err
	}

	switch req.ActionID {
	case "17track.register_trackings", "17track.get_tracking_details":
		trackings, err := seventeenTrackArrayInput(req.Input, "trackings")
		if err != nil {
			return nil, err
		}
		path := "register"
		if req.ActionID == "17track.get_tracking_details" {
			path = "gettrackinfo"
		}
		payload, err := e.request(ctx, path, trackings, auth, secret)
		if err != nil {
			return nil, err
		}
		return seventeenTrackNormalizeBatch(payload)
	case "17track.list_trackings":
		body := map[string]any{}
		for key, value := range req.Input {
			if key == "tracking_numbers" || value == nil {
				continue
			}
			body[key] = value
		}
		if numbers, ok := req.Input["tracking_numbers"].([]any); ok {
			parts := make([]string, 0, len(numbers))
			for _, number := range numbers {
				parts = append(parts, providers.ProviderStringValue(number))
			}
			body["number"] = strings.Join(parts, ",")
		}
		payload, err := e.request(ctx, "gettracklist", body, auth, secret)
		if err != nil {
			return nil, err
		}
		return seventeenTrackNormalizeList(payload)
	case "17track.get_quota":
		payload, err := e.request(ctx, "getquota", []any{}, auth, secret)
		if err != nil {
			return nil, err
		}
		return seventeenTrackNormalizeQuota(payload)
	default:
		return nil, contract.Errorf(contract.ErrActionNotFound, "Action %s is not supported.", req.ActionID)
	}
}

func seventeenTrackArrayInput(input map[string]any, name string) ([]any, error) {
	value, ok := input[name].([]any)
	if !ok {
		return nil, contract.Errorf(contract.ErrInvalidInput, "%s must be an array.", name)
	}

	return value, nil
}

func (e *seventeenTrackExecutor) request(ctx context.Context, path string, body any, auth providers.APIKeyAuth, secret string) (any, error) {
	raw, status, err := providers.DoProviderCall(ctx, e.client, providers.ProviderCall{
		Method:           http.MethodPost,
		URL:              e.baseURL + "/" + path,
		Body:             body,
		Headers:          map[string]string{"17token": auth.HeaderValue},
		MaxResponseBytes: seventeenTrackMaxResponseBytes,
	})
	if err != nil {
		return nil, providers.ProviderRedactError(err, secret)
	}

	var payload any
	text := strings.TrimSpace(string(raw))
	if text == "" {
		if status >= 200 && status < 300 {
			return nil, contract.Errorf(contract.ErrProviderRequest, "17TRACK returned an empty response.")
		}
	} else if err := json.Unmarshal(raw, &payload); err != nil {
		if status >= 200 && status < 300 {
			return nil, contract.Errorf(contract.ErrProviderRequest, "17TRACK returned a non-JSON response (%d).", status)
		}
		payload = text
	}

	if status < 200 || status >= 300 {
		return nil, providers.ProviderStatusError(status, seventeenTrackErrorMessage(payload))
	}
	if err := seventeenTrackAssertEnvelope(payload); err != nil {
		return nil, providers.ProviderRedactError(err, secret)
	}

	return payload, nil
}

func seventeenTrackAssertEnvelope(payload any) error {
	raw, err := seventeenTrackObject(payload, "body")
	if err != nil {
		return err
	}
	code, ok := raw["code"].(float64)
	if !ok {
		return contract.Errorf(contract.ErrProviderRequest, "17TRACK response is missing code.")
	}

	data, _ := raw["data"].(map[string]any)
	errors, _ := data["errors"].([]any)
	if code == 0 && len(errors) == 0 {
		return nil
	}

	first, _ := errors[0].(map[string]any)
	firstCode := code
	if value, ok := first["code"].(float64); ok {
		firstCode = value
	}
	message, _ := first["message"].(string)
	if message == "" {
		message = seventeenTrackErrorMessage(payload)
	}

	return seventeenTrackEmbeddedError(firstCode, message)
}

func seventeenTrackEmbeddedError(code float64, message string) error {
	detail := message
	if detail == "" {
		detail = "17TRACK API returned error " + providers.ProviderStringValue(code)
	}
	switch code {
	case -18010001, -18010002, -18010004, -18010005:
		return providers.ProviderStatusError(http.StatusUnauthorized, detail)
	case -18019907, -18019908:
		return providers.ProviderStatusError(http.StatusTooManyRequests, detail)
	case -18010003, -18019815, -18019816, -18019817:
		return contract.Errorf(contract.ErrProviderRequest, "%s", detail)
	default:
		return contract.Errorf(contract.ErrInvalidInput, "%s", detail)
	}
}

func seventeenTrackErrorMessage(payload any) string {
	if text, ok := payload.(string); ok && strings.TrimSpace(text) != "" {
		return text
	}
	raw, _ := payload.(map[string]any)
	data, _ := raw["data"].(map[string]any)
	errors, _ := data["errors"].([]any)
	if len(errors) > 0 {
		if first, ok := errors[0].(map[string]any); ok {
			if message, ok := first["message"].(string); ok && message != "" {
				return message
			}
		}
	}
	for _, key := range []string{"message", "error"} {
		if message, ok := raw[key].(string); ok && message != "" {
			return message
		}
	}

	return ""
}

func seventeenTrackNormalizeBatch(payload any) (map[string]any, error) {
	raw, err := seventeenTrackObject(payload, "body")
	if err != nil {
		return nil, err
	}
	data, err := seventeenTrackObject(raw["data"], "data")
	if err != nil {
		return nil, err
	}
	accepted, err := seventeenTrackObjectArray(data["accepted"], "accepted")
	if err != nil {
		return nil, err
	}
	rejected, err := seventeenTrackObjectArray(data["rejected"], "rejected")
	if err != nil {
		return nil, err
	}

	return map[string]any{"accepted": accepted, "rejected": rejected}, nil
}

func seventeenTrackNormalizeList(payload any) (map[string]any, error) {
	raw, err := seventeenTrackObject(payload, "body")
	if err != nil {
		return nil, err
	}
	data, err := seventeenTrackObject(raw["data"], "data")
	if err != nil {
		return nil, err
	}
	page, err := seventeenTrackObject(raw["page"], "page")
	if err != nil {
		return nil, err
	}
	trackings, err := seventeenTrackObjectArray(data["accepted"], "accepted")
	if err != nil {
		return nil, err
	}
	pagination := map[string]any{}
	for output, field := range map[string]string{
		"totalItems": "data_total",
		"totalPages": "page_total",
		"pageNumber": "page_no",
		"pageSize":   "page_size",
	} {
		number, err := seventeenTrackNumber(page[field], "page."+field)
		if err != nil {
			return nil, err
		}
		pagination[output] = number
	}

	return map[string]any{"trackings": trackings, "pagination": pagination}, nil
}

func seventeenTrackNormalizeQuota(payload any) (map[string]any, error) {
	raw, err := seventeenTrackObject(payload, "body")
	if err != nil {
		return nil, err
	}
	data, err := seventeenTrackObject(raw["data"], "data")
	if err != nil {
		return nil, err
	}
	out := map[string]any{}
	for output, field := range map[string]string{
		"total":              "quota_total",
		"used":               "quota_used",
		"remaining":          "quota_remain",
		"todayUsed":          "today_used",
		"dailyLimit":         "max_track_daily",
		"freeEmailQuota":     "free_email_quota",
		"freeEmailQuotaUsed": "free_email_quotaused",
	} {
		value := data[field]
		if field == "free_email_quotaused" && value == nil {
			value = data["free_email_quota_used"]
		}
		number, err := seventeenTrackNumber(value, "data."+field)
		if err != nil {
			return nil, err
		}
		out[output] = number
	}

	return out, nil
}

func seventeenTrackObject(value any, label string) (map[string]any, error) {
	object, ok := value.(map[string]any)
	if !ok {
		return nil, contract.Errorf(contract.ErrProviderRequest, "17TRACK response field %s is not an object.", label)
	}

	return object, nil
}

func seventeenTrackObjectArray(value any, label string) ([]any, error) {
	items, ok := value.([]any)
	if !ok {
		return nil, contract.Errorf(contract.ErrProviderRequest, "17TRACK response field %s is not an array.", label)
	}
	objects := make([]any, 0, len(items))
	for _, item := range items {
		object, err := seventeenTrackObject(item, label+" item")
		if err != nil {
			return nil, err
		}
		objects = append(objects, object)
	}

	return objects, nil
}

func seventeenTrackNumber(value any, label string) (float64, error) {
	number, ok := value.(float64)
	if !ok {
		return 0, contract.Errorf(contract.ErrProviderRequest, "17TRACK response field %s is not a number.", label)
	}

	return number, nil
}
