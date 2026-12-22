package geo

import (
	"context"
	"encoding/json"
	"fmt"
	"math"
	"net/http"
	"net/url"
	"strconv"
	"strings"

	"app/services/contract"
	"app/services/providers"
)

const (
	stormglassBaseURL = "https://api.stormglass.io"

	stormglassWeatherPath      = "/v2/weather/point"
	stormglassTideExtremesPath = "/v2/tide/extremes/point"
	stormglassTideSeaLevelPath = "/v2/tide/sea-level/point"
)

// StormglassExecutor implements the Stormglass weather and tide point reads.
type StormglassExecutor struct {
	Client  *http.Client
	BaseURL string
}

func NewStormglassExecutor() *StormglassExecutor {
	return &StormglassExecutor{}
}

func (e *StormglassExecutor) baseURL() string {
	if e.BaseURL != "" {
		return e.BaseURL
	}

	return stormglassBaseURL
}

func (e *StormglassExecutor) client() *http.Client {
	if e.Client != nil {
		return e.Client
	}

	return http.DefaultClient
}

func (e *StormglassExecutor) Execute(ctx context.Context, req contract.ExecuteRequest) (any, error) {
	switch req.ActionID {
	case "stormglass_io.get_weather_point", "stormglass_io.get_tide_extremes", "stormglass_io.get_tide_sea_level":
	default:
		return nil, contract.Errorf(contract.ErrActionNotFound, "Action %s is not supported.", req.ActionID)
	}

	auth, err := providers.ResolveAPIKey(req.Credentials, "Stormglass", providers.APIKeyHeader("Authorization", ""))
	if err != nil {
		return nil, err
	}

	query, err := stormglassQuery(req.Input, req.ActionID == "stormglass_io.get_weather_point")
	if err != nil {
		return nil, err
	}

	path := stormglassTideSeaLevelPath
	field, source := "seaLevels", "data"
	switch req.ActionID {
	case "stormglass_io.get_weather_point":
		path, field, source = stormglassWeatherPath, "hours", "hours"
	case "stormglass_io.get_tide_extremes":
		path, field = stormglassTideExtremesPath, "extremes"
	}

	payload, err := e.request(ctx, auth, path, query)
	if err != nil {
		return nil, err
	}
	items, err := stormglassObjectArray(payload[source], source)
	if err != nil {
		return nil, err
	}

	return map[string]any{field: items, "meta": stormglassMeta(payload["meta"])}, nil
}

func (e *StormglassExecutor) request(ctx context.Context, auth providers.APIKeyAuth, path string, query url.Values) (map[string]any, error) {
	endpoint := e.baseURL() + path
	if encoded := query.Encode(); encoded != "" {
		endpoint += "?" + encoded
	}

	raw, status, err := providers.DoProviderCall(ctx, e.client(), providers.ProviderCall{
		Method:  http.MethodGet,
		URL:     endpoint,
		Headers: map[string]string{auth.HeaderName: auth.HeaderValue},
	})
	if err != nil {
		return nil, err
	}

	var payload any
	if len(raw) > 0 {
		if err := json.Unmarshal(raw, &payload); err != nil {
			return nil, contract.Errorf(contract.ErrProviderRequest, "Stormglass returned invalid JSON")
		}
	}
	if status < 200 || status >= 300 {
		return nil, stormglassStatusError(status, stormglassErrorMessage(payload))
	}
	record, ok := payload.(map[string]any)
	if !ok {
		return nil, contract.Errorf(contract.ErrProviderRequest, "Stormglass response missing object")
	}

	return record, nil
}

func stormglassQuery(input map[string]any, weather bool) (url.Values, error) {
	query := url.Values{}
	for _, field := range []string{"lat", "lng"} {
		number, ok, err := providers.ProviderOptionalNumber(input, field)
		if err != nil {
			return nil, err
		}
		if !ok {
			return nil, contract.Errorf(contract.ErrInvalidInput, "%s is required", field)
		}
		query.Set(field, strconv.FormatFloat(number, 'f', -1, 64))
	}
	if weather {
		params, err := stormglassStringArray(input["params"], "params", true)
		if err != nil {
			return nil, err
		}
		query.Set("params", strings.Join(params, ","))
		sources, err := stormglassStringArray(input["source"], "source", false)
		if err != nil {
			return nil, err
		}
		if len(sources) > 0 {
			query.Set("source", strings.Join(sources, ","))
		}
	}
	for _, field := range []string{"start", "end"} {
		value, err := stormglassTimeValue(input[field])
		if err != nil {
			return nil, err
		}
		if value != "" {
			query.Set(field, value)
		}
	}
	if !weather {
		if datum := strings.TrimSpace(providers.ProviderOptionalString(input, "datum")); datum != "" {
			query.Set("datum", datum)
		}
	}

	return query, nil
}

func stormglassStringArray(value any, name string, required bool) ([]string, error) {
	if value == nil && !required {
		return nil, nil
	}
	items, ok := value.([]any)
	if !ok || len(items) == 0 {
		return nil, contract.Errorf(contract.ErrInvalidInput, "%s is required", name)
	}
	values := make([]string, 0, len(items))
	for index, item := range items {
		text, ok := item.(string)
		if !ok || strings.TrimSpace(text) == "" {
			return nil, contract.Errorf(contract.ErrInvalidInput, "%s[%d] must be a string", name, index)
		}
		values = append(values, strings.TrimSpace(text))
	}

	return values, nil
}

func stormglassTimeValue(value any) (string, error) {
	if value == nil {
		return "", nil
	}
	if number, ok := value.(float64); ok {
		if number == math.Trunc(number) {
			return strconv.FormatInt(int64(number), 10), nil
		}
	}
	if text, ok := value.(string); ok && text != "" {
		return text, nil
	}

	return "", contract.Errorf(contract.ErrInvalidInput, "time value must be a non-empty string or integer")
}

func stormglassObjectArray(value any, field string) ([]any, error) {
	items, ok := value.([]any)
	if !ok {
		return nil, contract.Errorf(contract.ErrProviderRequest, "%s must be an array", field)
	}
	records := make([]any, 0, len(items))
	for _, item := range items {
		record, ok := item.(map[string]any)
		if !ok {
			return nil, contract.Errorf(contract.ErrProviderRequest, "%s must be an array of objects", field)
		}
		records = append(records, record)
	}

	return records, nil
}

func stormglassMeta(value any) map[string]any {
	record, ok := value.(map[string]any)
	if !ok {
		return map[string]any{}
	}

	return record
}

func stormglassStatusError(status int, message string) error {
	if message == "" {
		message = fmt.Sprintf("Stormglass request failed with %d", status)
	}

	switch status {
	case http.StatusPaymentRequired:
		return providers.ProviderStatusError(http.StatusTooManyRequests, message)
	case http.StatusForbidden:
		return providers.ProviderStatusError(http.StatusUnauthorized, message)
	case http.StatusNotFound, http.StatusMethodNotAllowed, http.StatusGone:
		return providers.ProviderStatusError(status, message)
	case http.StatusUnprocessableEntity:
		return providers.ProviderStatusError(http.StatusBadRequest, message)
	default:
		return providers.ProviderStatusError(status, message)
	}
}

func stormglassErrorMessage(payload any) string {
	record, _ := payload.(map[string]any)
	for _, field := range []string{"message", "error", "detail"} {
		if text, ok := record[field].(string); ok && text != "" {
			return text
		}
	}

	return ""
}
