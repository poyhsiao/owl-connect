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
	"unicode/utf8"

	"app/services/contract"
	"app/services/providers"
)

const accuweatherDefaultBaseURL = "https://dataservice.accuweather.com"

var (
	accuweatherDailyDurations  = []string{"1day", "5day", "7day", "10day", "15day"}
	accuweatherHourlyDurations = []string{"1hour", "12hour", "24hour", "72hour", "120hour"}
)

// accuweatherExecutor implements the AccuWeather location, condition and
// forecast actions.
type accuweatherExecutor struct {
	client  *http.Client
	baseURL string
}

func NewAccuweatherExecutor() *accuweatherExecutor {
	return &accuweatherExecutor{client: http.DefaultClient, baseURL: accuweatherDefaultBaseURL}
}

func (e *accuweatherExecutor) Execute(ctx context.Context, req contract.ExecuteRequest) (any, error) {
	auth, err := providers.ResolveAPIKey(req.Credentials, "AccuWeather", providers.APIKeyHeader("Authorization", "Bearer "))
	if err != nil {
		return nil, err
	}

	switch req.ActionID {
	case "accuweather.search_locations":
		return e.searchLocations(ctx, req.Input, auth)
	case "accuweather.get_location_by_geoposition":
		return e.getLocationByGeoposition(ctx, req.Input, auth)
	case "accuweather.get_current_conditions":
		return e.getCurrentConditions(ctx, req.Input, auth)
	case "accuweather.get_daily_forecast":
		return e.getDailyForecast(ctx, req.Input, auth)
	case "accuweather.get_hourly_forecast":
		return e.getHourlyForecast(ctx, req.Input, auth)
	default:
		return nil, contract.Errorf(contract.ErrActionNotFound, "Action %s is not supported.", req.ActionID)
	}
}

func (e *accuweatherExecutor) searchLocations(ctx context.Context, input map[string]any, auth providers.APIKeyAuth) (any, error) {
	query, err := providers.ProviderInputString(input, "query")
	if err != nil {
		return nil, err
	}
	language, err := accuweatherLanguage(input)
	if err != nil {
		return nil, err
	}
	details, err := accuweatherOptionalBoolParam(input, "details")
	if err != nil {
		return nil, err
	}
	offset, hasOffset, err := providers.ProviderOptionalInt(input, "offset")
	if err != nil {
		return nil, err
	}
	if hasOffset && offset < 0 {
		return nil, contract.Errorf(contract.ErrInvalidInput, "offset must be a non-negative integer.")
	}
	alias, hasAlias, err := providers.ProviderOptionalInt(input, "alias")
	if err != nil {
		return nil, err
	}
	if hasAlias && (alias < 0 || alias > 2) {
		return nil, contract.Errorf(contract.ErrInvalidInput, "alias must be between 0 and 2.")
	}

	params := url.Values{"q": {query}}
	accuweatherSetString(params, "language", language)
	accuweatherSetString(params, "details", details)
	if hasOffset {
		params.Set("offset", strconv.Itoa(offset))
	}
	if hasAlias {
		params.Set("alias", strconv.Itoa(alias))
	}

	payload, err := e.getJSON(ctx, "/locations/v1/cities/search", params, auth)
	if err != nil {
		return nil, err
	}
	items, err := accuweatherArray(payload, "AccuWeather location search response")
	if err != nil {
		return nil, err
	}
	locations := make([]any, 0, len(items))
	for _, item := range items {
		location, err := accuweatherNormalizeLocation(item)
		if err != nil {
			return nil, err
		}
		locations = append(locations, location)
	}

	return map[string]any{"locations": locations, "raw": payload}, nil
}

func (e *accuweatherExecutor) getLocationByGeoposition(ctx context.Context, input map[string]any, auth providers.APIKeyAuth) (any, error) {
	latitude, err := accuweatherRequiredNumber(input, "latitude", -90, 90)
	if err != nil {
		return nil, err
	}
	longitude, err := accuweatherRequiredNumber(input, "longitude", -180, 180)
	if err != nil {
		return nil, err
	}
	language, err := accuweatherLanguage(input)
	if err != nil {
		return nil, err
	}
	details, err := accuweatherOptionalBoolParam(input, "details")
	if err != nil {
		return nil, err
	}
	topLevel, err := accuweatherOptionalBoolParam(input, "topLevel")
	if err != nil {
		return nil, err
	}

	params := url.Values{"q": {fmt.Sprintf("%s,%s", strconv.FormatFloat(latitude, 'f', -1, 64), strconv.FormatFloat(longitude, 'f', -1, 64))}}
	accuweatherSetString(params, "language", language)
	accuweatherSetString(params, "details", details)
	accuweatherSetString(params, "toplevel", topLevel)

	payload, err := e.getJSON(ctx, "/locations/v1/cities/geoposition/search", params, auth)
	if err != nil {
		return nil, err
	}
	record, err := accuweatherObject(payload, "AccuWeather location")
	if err != nil {
		return nil, err
	}
	location, err := accuweatherNormalizeLocation(record)
	if err != nil {
		return nil, err
	}

	return map[string]any{"location": location, "raw": payload}, nil
}

func (e *accuweatherExecutor) getCurrentConditions(ctx context.Context, input map[string]any, auth providers.APIKeyAuth) (any, error) {
	locationKey, err := providers.ProviderInputString(input, "locationKey")
	if err != nil {
		return nil, err
	}
	language, err := accuweatherLanguage(input)
	if err != nil {
		return nil, err
	}
	details, err := accuweatherOptionalBoolParam(input, "details")
	if err != nil {
		return nil, err
	}

	params := url.Values{}
	accuweatherSetString(params, "language", language)
	accuweatherSetString(params, "details", details)

	payload, err := e.getJSON(ctx, "/currentconditions/v1/"+url.PathEscape(strings.TrimSpace(locationKey)), params, auth)
	if err != nil {
		return nil, err
	}
	items, err := accuweatherArray(payload, "AccuWeather current conditions response")
	if err != nil {
		return nil, err
	}
	conditions := make([]any, 0, len(items))
	for _, item := range items {
		condition, err := accuweatherNormalizeCondition(item)
		if err != nil {
			return nil, err
		}
		conditions = append(conditions, condition)
	}

	return map[string]any{"conditions": conditions, "raw": payload}, nil
}

func (e *accuweatherExecutor) getDailyForecast(ctx context.Context, input map[string]any, auth providers.APIKeyAuth) (any, error) {
	locationKey, duration, params, err := accuweatherForecastInput(input, accuweatherDailyDurations)
	if err != nil {
		return nil, err
	}

	payload, err := e.getJSON(ctx, "/forecasts/v1/daily/"+duration+"/"+url.PathEscape(locationKey), params, auth)
	if err != nil {
		return nil, err
	}
	record, err := accuweatherObject(payload, "AccuWeather daily forecast response")
	if err != nil {
		return nil, err
	}
	forecasts, err := accuweatherArray(record["DailyForecasts"], "AccuWeather DailyForecasts")
	if err != nil {
		return nil, err
	}

	return map[string]any{
		"headline":       accuweatherOptionalObject(record["Headline"]),
		"dailyForecasts": forecasts,
		"raw":            payload,
	}, nil
}

func (e *accuweatherExecutor) getHourlyForecast(ctx context.Context, input map[string]any, auth providers.APIKeyAuth) (any, error) {
	locationKey, duration, params, err := accuweatherForecastInput(input, accuweatherHourlyDurations)
	if err != nil {
		return nil, err
	}

	payload, err := e.getJSON(ctx, "/forecasts/v1/hourly/"+duration+"/"+url.PathEscape(locationKey), params, auth)
	if err != nil {
		return nil, err
	}
	forecasts, err := accuweatherArray(payload, "AccuWeather hourly forecast response")
	if err != nil {
		return nil, err
	}

	return map[string]any{"forecasts": forecasts, "raw": payload}, nil
}

func accuweatherForecastInput(input map[string]any, durations []string) (string, string, url.Values, error) {
	locationKey, err := providers.ProviderInputString(input, "locationKey")
	if err != nil {
		return "", "", nil, err
	}
	duration, err := accuweatherDuration(input, durations)
	if err != nil {
		return "", "", nil, err
	}
	language, err := accuweatherLanguage(input)
	if err != nil {
		return "", "", nil, err
	}
	details, err := accuweatherOptionalBoolParam(input, "details")
	if err != nil {
		return "", "", nil, err
	}
	metric, err := accuweatherOptionalBoolParam(input, "metric")
	if err != nil {
		return "", "", nil, err
	}

	params := url.Values{}
	accuweatherSetString(params, "language", language)
	accuweatherSetString(params, "details", details)
	accuweatherSetString(params, "metric", metric)

	return strings.TrimSpace(locationKey), duration, params, nil
}

func accuweatherDuration(input map[string]any, allowed []string) (string, error) {
	duration, err := providers.ProviderInputString(input, "duration")
	if err != nil {
		return "", err
	}
	for _, candidate := range allowed {
		if duration == candidate {
			return duration, nil
		}
	}

	return "", contract.Errorf(contract.ErrInvalidInput, "duration must be one of %s.", strings.Join(allowed, ", "))
}

func accuweatherLanguage(input map[string]any) (string, error) {
	language := providers.ProviderOptionalString(input, "language")
	if language != "" && utf8.RuneCountInString(language) < 2 {
		return "", contract.Errorf(contract.ErrInvalidInput, "language must be at least 2 characters.")
	}

	return language, nil
}

func accuweatherOptionalBoolParam(input map[string]any, name string) (string, error) {
	switch value := input[name].(type) {
	case nil:
		return "", nil
	case bool:
		return strconv.FormatBool(value), nil
	default:
		return "", contract.Errorf(contract.ErrInvalidInput, "%s must be a boolean.", name)
	}
}

func accuweatherRequiredNumber(input map[string]any, name string, minimum, maximum float64) (float64, error) {
	value, ok, err := providers.ProviderOptionalNumber(input, name)
	if err != nil {
		return 0, err
	}
	if !ok {
		return 0, contract.Errorf(contract.ErrInvalidInput, "%s must be a number.", name)
	}
	if value < minimum || value > maximum {
		return 0, contract.Errorf(contract.ErrInvalidInput, "%s must be between %g and %g.", name, minimum, maximum)
	}

	return value, nil
}

func accuweatherSetString(params url.Values, name, value string) {
	if value != "" {
		params.Set(name, value)
	}
}

func (e *accuweatherExecutor) getJSON(ctx context.Context, path string, params url.Values, auth providers.APIKeyAuth) (any, error) {
	target := strings.TrimRight(e.baseURL, "/") + path
	if encoded := params.Encode(); encoded != "" {
		target += "?" + encoded
	}
	headers := map[string]string{auth.HeaderName: auth.HeaderValue}

	raw, status, err := providers.DoProviderCall(ctx, e.client, providers.ProviderCall{Method: http.MethodGet, URL: target, Headers: headers})
	if err != nil {
		return nil, err
	}
	if status < 200 || status >= 300 {
		return nil, accuweatherStatusError(raw, status)
	}

	return providers.ProviderJSONValue(raw)
}

// accuweatherStatusError mirrors the upstream provider's mapping: throttling
// and blocked pools become rate_limited, rejected keys and client mistakes
// stay provider_error, and everything else follows the shared convention.
func accuweatherStatusError(raw []byte, status int) error {
	payload := accuweatherPayload(raw)
	message := accuweatherErrorMessage(payload, status)

	switch status {
	case http.StatusForbidden, http.StatusTooManyRequests:
		return providers.ProviderStatusError(http.StatusTooManyRequests, message)
	case http.StatusUnauthorized:
		return providers.ProviderStatusError(http.StatusUnauthorized, message)
	case http.StatusBadRequest, http.StatusNotFound:
		return providers.ProviderStatusError(http.StatusBadRequest, message)
	default:
		return providers.ProviderStatusError(status, message)
	}
}

func accuweatherPayload(raw []byte) any {
	text := strings.TrimSpace(string(raw))
	if text == "" {
		return nil
	}
	var payload any
	if err := json.Unmarshal([]byte(text), &payload); err != nil {
		return text
	}

	return payload
}

func accuweatherErrorMessage(payload any, status int) string {
	if record, ok := payload.(map[string]any); ok {
		for _, field := range []string{"Message", "message"} {
			if text, _ := record[field].(string); strings.TrimSpace(text) != "" {
				return text
			}
		}
	}
	if text := strings.TrimSpace(http.StatusText(status)); text != "" {
		return text
	}

	return fmt.Sprintf("AccuWeather request failed with HTTP %d.", status)
}

func accuweatherNormalizeLocation(value any) (map[string]any, error) {
	record, err := accuweatherObject(value, "AccuWeather location")
	if err != nil {
		return nil, err
	}
	key, err := accuweatherString(record, "Key")
	if err != nil {
		return nil, err
	}
	localizedName, err := accuweatherString(record, "LocalizedName")
	if err != nil {
		return nil, err
	}
	englishName, err := accuweatherString(record, "EnglishName")
	if err != nil {
		return nil, err
	}
	typeName, err := accuweatherString(record, "Type")
	if err != nil {
		return nil, err
	}
	rank, err := accuweatherInteger(record, "Rank")
	if err != nil {
		return nil, err
	}

	return map[string]any{
		"key":                key,
		"localizedName":      localizedName,
		"englishName":        englishName,
		"type":               typeName,
		"rank":               rank,
		"country":            accuweatherOptionalObject(record["Country"]),
		"administrativeArea": accuweatherOptionalObject(record["AdministrativeArea"]),
		"raw":                record,
	}, nil
}

func accuweatherNormalizeCondition(value any) (map[string]any, error) {
	record, err := accuweatherObject(value, "AccuWeather current condition")
	if err != nil {
		return nil, err
	}
	observedAt, err := accuweatherString(record, "LocalObservationDateTime")
	if err != nil {
		return nil, err
	}
	weatherText, err := accuweatherString(record, "WeatherText")
	if err != nil {
		return nil, err
	}
	weatherIcon, err := accuweatherInteger(record, "WeatherIcon")
	if err != nil {
		return nil, err
	}
	hasPrecipitation, err := accuweatherBoolean(record, "HasPrecipitation")
	if err != nil {
		return nil, err
	}
	var precipitationType any
	if record["PrecipitationType"] != nil {
		precipitationType, err = accuweatherString(record, "PrecipitationType")
		if err != nil {
			return nil, err
		}
	}
	isDayTime, err := accuweatherBoolean(record, "IsDayTime")
	if err != nil {
		return nil, err
	}
	mobileLink, err := accuweatherString(record, "MobileLink")
	if err != nil {
		return nil, err
	}
	link, err := accuweatherString(record, "Link")
	if err != nil {
		return nil, err
	}

	return map[string]any{
		"localObservationDateTime": observedAt,
		"weatherText":              weatherText,
		"weatherIcon":              weatherIcon,
		"hasPrecipitation":         hasPrecipitation,
		"precipitationType":        precipitationType,
		"isDayTime":                isDayTime,
		"temperature":              accuweatherOptionalObject(record["Temperature"]),
		"mobileLink":               mobileLink,
		"link":                     link,
		"raw":                      record,
	}, nil
}

func accuweatherObject(value any, label string) (map[string]any, error) {
	record, ok := value.(map[string]any)
	if !ok {
		return nil, contract.Errorf(contract.ErrProviderRequest, "%s must be an object.", label)
	}

	return record, nil
}

func accuweatherArray(value any, label string) ([]any, error) {
	items, ok := value.([]any)
	if !ok {
		return nil, contract.Errorf(contract.ErrProviderRequest, "%s must be an array.", label)
	}

	return items, nil
}

func accuweatherOptionalObject(value any) map[string]any {
	record, ok := value.(map[string]any)
	if !ok {
		return map[string]any{}
	}

	return record
}

func accuweatherString(record map[string]any, field string) (string, error) {
	value, ok := record[field].(string)
	if !ok {
		return "", contract.Errorf(contract.ErrProviderRequest, "AccuWeather %s must be a string.", field)
	}

	return value, nil
}

func accuweatherInteger(record map[string]any, field string) (int, error) {
	value, ok := record[field].(float64)
	if !ok || value != math.Trunc(value) {
		return 0, contract.Errorf(contract.ErrProviderRequest, "AccuWeather %s must be an integer.", field)
	}

	return int(value), nil
}

func accuweatherBoolean(record map[string]any, field string) (bool, error) {
	value, ok := record[field].(bool)
	if !ok {
		return false, contract.Errorf(contract.ErrProviderRequest, "AccuWeather %s must be a boolean.", field)
	}

	return value, nil
}
