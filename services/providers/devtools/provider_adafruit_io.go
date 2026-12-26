package devtools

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

const adafruitIOAPIBaseURL = "https://io.adafruit.com/api/v2"

// adafruitIOExecutor implements the Adafruit IO user, feed and feed data actions.
type adafruitIOExecutor struct {
	client  *http.Client
	baseURL string
}

func NewAdafruitIOExecutor() *adafruitIOExecutor {
	return &adafruitIOExecutor{client: http.DefaultClient, baseURL: adafruitIOAPIBaseURL}
}

func (e *adafruitIOExecutor) Execute(ctx context.Context, req contract.ExecuteRequest) (any, error) {
	switch req.ActionID {
	case "adafruit_io.get_current_user", "adafruit_io.list_feeds", "adafruit_io.get_feed",
		"adafruit_io.list_feed_data", "adafruit_io.create_feed_data":
	default:
		return nil, contract.Errorf(contract.ErrActionNotFound, "Action %s is not supported.", req.ActionID)
	}

	auth, err := providers.ResolveAPIKey(req.Credentials, "Adafruit IO", providers.APIKeyHeader("X-AIO-Key", ""))
	if err != nil {
		return nil, err
	}

	switch req.ActionID {
	case "adafruit_io.get_current_user":
		payload, err := e.request(ctx, auth, http.MethodGet, "/user", nil, nil)
		if err != nil {
			return nil, err
		}
		user, err := adafruitIOUser(payload)
		if err != nil {
			return nil, err
		}
		return map[string]any{"user": user}, nil
	case "adafruit_io.list_feeds":
		username, err := e.adafruitIOUsername(ctx, req.Input, auth)
		if err != nil {
			return nil, err
		}
		payload, err := e.request(ctx, auth, http.MethodGet, "/"+providers.JSEncode(username)+"/feeds", nil, nil)
		if err != nil {
			return nil, err
		}
		items, err := adafruitIOObjects(payload, "feeds")
		if err != nil {
			return nil, err
		}
		feeds := make([]any, 0, len(items))
		for _, item := range items {
			feed, err := adafruitIOFeed(item)
			if err != nil {
				return nil, err
			}
			feeds = append(feeds, feed)
		}
		return map[string]any{"feeds": feeds}, nil
	case "adafruit_io.get_feed":
		username, err := e.adafruitIOUsername(ctx, req.Input, auth)
		if err != nil {
			return nil, err
		}
		feedKey, err := providers.ProviderInputString(req.Input, "feedKey")
		if err != nil {
			return nil, err
		}
		payload, err := e.request(ctx, auth, http.MethodGet, "/"+providers.JSEncode(username)+"/feeds/"+providers.JSEncode(feedKey), nil, nil)
		if err != nil {
			return nil, err
		}
		feed, err := adafruitIOFeed(payload)
		if err != nil {
			return nil, err
		}
		return map[string]any{"feed": feed}, nil
	case "adafruit_io.list_feed_data":
		username, err := e.adafruitIOUsername(ctx, req.Input, auth)
		if err != nil {
			return nil, err
		}
		feedKey, err := providers.ProviderInputString(req.Input, "feedKey")
		if err != nil {
			return nil, err
		}
		payload, err := e.request(ctx, auth, http.MethodGet, "/"+providers.JSEncode(username)+"/feeds/"+providers.JSEncode(feedKey)+"/data", adafruitIOListDataQuery(req.Input), nil)
		if err != nil {
			return nil, err
		}
		items, err := adafruitIOObjects(payload, "data points")
		if err != nil {
			return nil, err
		}
		data := make([]any, 0, len(items))
		for _, item := range items {
			point, err := adafruitIODataPoint(item)
			if err != nil {
				return nil, err
			}
			data = append(data, point)
		}
		return map[string]any{"data": data}, nil
	default:
		return e.createFeedData(ctx, req, auth)
	}
}

func (e *adafruitIOExecutor) createFeedData(ctx context.Context, req contract.ExecuteRequest, auth providers.APIKeyAuth) (any, error) {
	username, err := e.adafruitIOUsername(ctx, req.Input, auth)
	if err != nil {
		return nil, err
	}
	feedKey, err := providers.ProviderInputString(req.Input, "feedKey")
	if err != nil {
		return nil, err
	}
	value, ok := req.Input["value"]
	if !ok || value == nil {
		return nil, contract.Errorf(contract.ErrInvalidInput, "value is required.")
	}
	switch value.(type) {
	case string, float64, bool:
	default:
		return nil, contract.Errorf(contract.ErrInvalidInput, "value must be a string, number or boolean.")
	}
	body := map[string]any{"value": providers.ProviderStringValue(value)}
	if createdAt, ok := req.Input["createdAt"].(string); ok {
		body["created_at"] = createdAt
	}
	for inputName, bodyName := range map[string]string{"lat": "lat", "lon": "lon", "ele": "ele", "epoch": "epoch"} {
		if number, ok := req.Input[inputName].(float64); ok {
			body[bodyName] = number
		}
	}

	payload, err := e.request(ctx, auth, http.MethodPost, "/"+providers.JSEncode(username)+"/feeds/"+providers.JSEncode(feedKey)+"/data", nil, body)
	if err != nil {
		return nil, err
	}
	point, err := adafruitIODataPoint(payload)
	if err != nil {
		return nil, err
	}

	return map[string]any{"data": point}, nil
}

func (e *adafruitIOExecutor) request(ctx context.Context, auth providers.APIKeyAuth, method, path string, query url.Values, body any) (any, error) {
	target := strings.TrimRight(e.baseURL, "/") + path
	if encoded := query.Encode(); encoded != "" {
		target += "?" + encoded
	}
	call := providers.ProviderCall{
		Method:  method,
		URL:     target,
		Headers: map[string]string{auth.HeaderName: auth.HeaderValue, "accept": "application/json"},
	}
	if body != nil {
		call.Body = body
	}

	raw, status, err := providers.DoProviderCall(ctx, e.client, call)
	if err != nil {
		return nil, providers.ProviderRedactError(err, auth.HeaderValue)
	}
	if status < 200 || status >= 300 {
		payload, _ := adafruitIOPayload(raw)
		message := providers.ProviderRedactKey(adafruitIOErrorMessage(payload, status), auth.HeaderValue)
		return nil, providers.ProviderStatusError(status, message)
	}
	payload, parseErr := adafruitIOPayload(raw)
	if parseErr != nil {
		return nil, parseErr
	}

	return payload, nil
}

func adafruitIOPayload(raw []byte) (any, error) {
	if len(strings.TrimSpace(string(raw))) == 0 {
		return nil, nil
	}
	var payload any
	if err := json.Unmarshal(raw, &payload); err != nil {
		return nil, contract.Errorf(contract.ErrProviderRequest, "Adafruit IO returned invalid JSON.")
	}

	return payload, nil
}

func adafruitIOErrorMessage(payload any, status int) string {
	if text, ok := payload.(string); ok && strings.TrimSpace(text) != "" {
		return strings.TrimSpace(text)
	}
	if record, ok := payload.(map[string]any); ok {
		if message, ok := record["message"].(string); ok && message != "" {
			return message
		}
		if message, ok := record["error"].(string); ok && message != "" {
			return message
		}
		if errors, ok := record["errors"].([]any); ok {
			for _, item := range errors {
				if message, ok := item.(string); ok && strings.TrimSpace(message) != "" {
					return strings.TrimSpace(message)
				}
			}
		}
	}

	return "Adafruit IO request failed with status " + strconv.Itoa(status)
}

func (e *adafruitIOExecutor) adafruitIOUsername(ctx context.Context, input map[string]any, auth providers.APIKeyAuth) (string, error) {
	if username := strings.TrimSpace(providers.ProviderOptionalString(input, "username")); username != "" {
		return username, nil
	}
	payload, err := e.request(ctx, auth, http.MethodGet, "/user", nil, nil)
	if err != nil {
		return "", err
	}
	user, err := adafruitIOUser(payload)
	if err != nil {
		return "", err
	}
	username, _ := user["username"].(string)
	if username = strings.TrimSpace(username); username == "" {
		return "", contract.Errorf(contract.ErrInvalidInput, "Adafruit IO username is required. Reconnect the account or pass username explicitly.")
	}

	return username, nil
}

func adafruitIOListDataQuery(input map[string]any) url.Values {
	query := url.Values{}
	if value := providers.ProviderOptionalString(input, "startTime"); value != "" {
		query.Set("start_time", value)
	}
	if value := providers.ProviderOptionalString(input, "endTime"); value != "" {
		query.Set("end_time", value)
	}
	if value, ok := input["limit"]; ok && value != nil {
		if text := providers.ProviderStringValue(value); text != "" {
			query.Set("limit", text)
		}
	}
	if include := adafruitIOIncludeFields(input["include"]); include != "" {
		query.Set("include", include)
	}

	return query
}

func adafruitIOIncludeFields(value any) string {
	items, ok := value.([]any)
	if !ok {
		return ""
	}
	fields := make([]string, 0, len(items))
	for _, item := range items {
		if text, ok := item.(string); ok {
			if trimmed := strings.TrimSpace(text); trimmed != "" {
				fields = append(fields, trimmed)
			}
		}
	}

	return strings.Join(fields, ",")
}

func adafruitIOUser(payload any) (map[string]any, error) {
	record, err := adafruitIORecord(payload, "user")
	if err != nil {
		return nil, err
	}
	username, err := adafruitIORequiredString(record["username"], "username")
	if err != nil {
		return nil, err
	}

	return map[string]any{
		"id":        adafruitIOOptionalNumber(record["id"]),
		"username":  username,
		"name":      adafruitIOOptionalString(record["name"]),
		"color":     adafruitIOOptionalString(record["color"]),
		"timeZone":  adafruitIOOptionalString(record["time_zone"]),
		"createdAt": adafruitIOOptionalString(record["created_at"]),
		"updatedAt": adafruitIOOptionalString(record["updated_at"]),
		"raw":       record,
	}, nil
}

func adafruitIOFeed(payload any) (map[string]any, error) {
	record, err := adafruitIORecord(payload, "feed")
	if err != nil {
		return nil, err
	}
	key, err := adafruitIORequiredString(record["key"], "feed key")
	if err != nil {
		return nil, err
	}

	return map[string]any{
		"id":          adafruitIOOptionalNumber(record["id"]),
		"key":         key,
		"name":        adafruitIOOptionalString(record["name"]),
		"description": adafruitIOOptionalString(record["description"]),
		"unitType":    adafruitIOOptionalString(record["unit_type"]),
		"unitSymbol":  adafruitIOOptionalString(record["unit_symbol"]),
		"visibility":  adafruitIOOptionalString(record["visibility"]),
		"lastValue":   adafruitIOOptionalString(record["last_value"]),
		"status":      adafruitIOOptionalString(record["status"]),
		"history":     adafruitIOOptionalBoolean(record["history"]),
		"enabled":     adafruitIOOptionalBoolean(record["enabled"]),
		"createdAt":   adafruitIOOptionalString(record["created_at"]),
		"updatedAt":   adafruitIOOptionalString(record["updated_at"]),
		"raw":         record,
	}, nil
}

func adafruitIODataPoint(payload any) (map[string]any, error) {
	record, err := adafruitIORecord(payload, "data point")
	if err != nil {
		return nil, err
	}

	return map[string]any{
		"id":           adafruitIOStringOrNumber(record["id"]),
		"value":        adafruitIOStringOrNumber(record["value"]),
		"feedId":       adafruitIOOptionalNumber(record["feed_id"]),
		"groupId":      adafruitIOOptionalNumber(record["group_id"]),
		"expiration":   adafruitIOOptionalString(record["expiration"]),
		"lat":          adafruitIOOptionalNumber(record["lat"]),
		"lon":          adafruitIOOptionalNumber(record["lon"]),
		"ele":          adafruitIOOptionalNumber(record["ele"]),
		"completedAt":  adafruitIOOptionalString(record["completed_at"]),
		"createdAt":    adafruitIOOptionalString(record["created_at"]),
		"updatedAt":    adafruitIOOptionalString(record["updated_at"]),
		"createdEpoch": adafruitIOOptionalNumber(record["created_epoch"]),
		"raw":          record,
	}, nil
}

func adafruitIOObjects(payload any, label string) ([]any, error) {
	items, ok := payload.([]any)
	if !ok {
		return nil, contract.Errorf(contract.ErrProviderRequest, "Adafruit IO returned an invalid %s payload.", label)
	}
	records := make([]any, 0, len(items))
	for _, item := range items {
		record, ok := item.(map[string]any)
		if !ok {
			return nil, contract.Errorf(contract.ErrProviderRequest, "Adafruit IO returned an invalid %s payload.", label)
		}
		records = append(records, record)
	}

	return records, nil
}

func adafruitIORecord(payload any, label string) (map[string]any, error) {
	record, ok := payload.(map[string]any)
	if !ok {
		return nil, contract.Errorf(contract.ErrProviderRequest, "Adafruit IO returned an invalid %s payload.", label)
	}

	return record, nil
}

func adafruitIORequiredString(value any, field string) (string, error) {
	text, ok := value.(string)
	if !ok || strings.TrimSpace(text) == "" {
		return "", contract.Errorf(contract.ErrProviderRequest, "Adafruit IO response is missing %s.", field)
	}

	return text, nil
}

func adafruitIOOptionalString(value any) any {
	if text, ok := value.(string); ok {
		return text
	}

	return nil
}

func adafruitIOOptionalNumber(value any) any {
	if number, ok := value.(float64); ok {
		return number
	}

	return nil
}

func adafruitIOOptionalBoolean(value any) any {
	if boolean, ok := value.(bool); ok {
		return boolean
	}

	return nil
}

func adafruitIOStringOrNumber(value any) any {
	switch typed := value.(type) {
	case string:
		return typed
	case float64:
		return strconv.FormatFloat(typed, 'f', -1, 64)
	default:
		return nil
	}
}
