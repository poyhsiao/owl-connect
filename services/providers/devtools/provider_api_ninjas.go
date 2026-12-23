package devtools

import (
	"context"
	"net/http"
	"net/url"
	"strconv"
	"strings"

	"app/services/contract"
	"app/services/providers"
)

const apiNinjasBaseURL = "https://api.api-ninjas.com"

// apiNinjasExecutor implements the API Ninjas geocoding, weather, air quality
// and timezone actions.
type apiNinjasExecutor struct {
	client  *http.Client
	baseURL string
}

func NewAPINinjasExecutor() *apiNinjasExecutor {
	return &apiNinjasExecutor{client: http.DefaultClient, baseURL: apiNinjasBaseURL}
}

func (e *apiNinjasExecutor) Execute(ctx context.Context, req contract.ExecuteRequest) (any, error) {
	switch req.ActionID {
	case "api_ninjas.geocode", "api_ninjas.reverse_geocode", "api_ninjas.weather",
		"api_ninjas.weather_forecast", "api_ninjas.air_quality", "api_ninjas.timezone":
	default:
		return nil, contract.Errorf(contract.ErrActionNotFound, "Action %s is not supported.", req.ActionID)
	}
	auth, err := providers.ResolveAPIKey(req.Credentials, "API Ninjas", providers.APIKeyHeader("X-Api-Key", ""))
	if err != nil {
		return nil, err
	}

	switch req.ActionID {
	case "api_ninjas.geocode":
		return e.geocode(ctx, auth, req.Input)
	case "api_ninjas.reverse_geocode":
		return e.reverseGeocode(ctx, auth, req.Input)
	case "api_ninjas.weather":
		return e.weather(ctx, auth, req.Input)
	case "api_ninjas.weather_forecast":
		return e.weatherForecast(ctx, auth, req.Input)
	case "api_ninjas.air_quality":
		return e.airQuality(ctx, auth, req.Input)
	default:
		return e.timezone(ctx, auth, req.Input)
	}
}

func (e *apiNinjasExecutor) geocode(ctx context.Context, auth providers.APIKeyAuth, input map[string]any) (any, error) {
	city, err := providers.ProviderInputString(input, "city")
	if err != nil {
		return nil, err
	}
	query := url.Values{}
	query.Set("city", city)
	for _, name := range []string{"state", "country", "zipcode"} {
		if value := providers.ProviderOptionalString(input, name); value != "" {
			query.Set(name, value)
		}
	}
	payload, err := e.get(ctx, auth, "/v1/geocoding", query)
	if err != nil {
		return nil, err
	}
	items, err := apiNinjasObjectArray(payload, "API Ninjas geocode response")
	if err != nil {
		return nil, err
	}
	results := make([]map[string]any, 0, len(items))
	for _, item := range items {
		results = append(results, map[string]any{
			"name":      apiNinjasResponseString(item, "name"),
			"latitude":  apiNinjasResponseNumber(item, "latitude"),
			"longitude": apiNinjasResponseNumber(item, "longitude"),
			"country":   apiNinjasResponseString(item, "country"),
		})
	}

	return map[string]any{"results": results}, nil
}

func (e *apiNinjasExecutor) reverseGeocode(ctx context.Context, auth providers.APIKeyAuth, input map[string]any) (any, error) {
	query := url.Values{}
	for _, name := range []string{"lat", "lon"} {
		number, err := apiNinjasRequiredNumber(input, name)
		if err != nil {
			return nil, err
		}
		query.Set(name, strconv.FormatFloat(number, 'f', -1, 64))
	}
	payload, err := e.get(ctx, auth, "/v1/reversegeocoding", query)
	if err != nil {
		return nil, err
	}
	items, err := apiNinjasObjectArray(payload, "API Ninjas reverse geocode response")
	if err != nil {
		return nil, err
	}
	results := make([]map[string]any, 0, len(items))
	for _, item := range items {
		result := map[string]any{
			"name":    apiNinjasResponseString(item, "name"),
			"country": apiNinjasResponseString(item, "country"),
		}
		if state, ok := item["state"].(string); ok && state != "" {
			result["state"] = state
		}
		results = append(results, result)
	}

	return map[string]any{"results": results}, nil
}

func (e *apiNinjasExecutor) weather(ctx context.Context, auth providers.APIKeyAuth, input map[string]any) (any, error) {
	query, err := apiNinjasCoordinateQuery(input)
	if err != nil {
		return nil, err
	}
	payload, err := e.get(ctx, auth, "/v1/weather", query)
	if err != nil {
		return nil, err
	}

	return apiNinjasWeatherMetrics(payload)
}

func (e *apiNinjasExecutor) weatherForecast(ctx context.Context, auth providers.APIKeyAuth, input map[string]any) (any, error) {
	query, err := apiNinjasCoordinateQuery(input)
	if err != nil {
		return nil, err
	}
	payload, err := e.get(ctx, auth, "/v1/weatherforecast", query)
	if err != nil {
		return nil, err
	}
	items, err := apiNinjasObjectArray(payload, "API Ninjas weather forecast response")
	if err != nil {
		return nil, err
	}
	forecast := make([]map[string]any, 0, len(items))
	for _, item := range items {
		metrics, err := apiNinjasWeatherMetrics(item)
		if err != nil {
			return nil, err
		}
		forecast = append(forecast, metrics)
	}

	return map[string]any{"forecast": forecast}, nil
}

func (e *apiNinjasExecutor) airQuality(ctx context.Context, auth providers.APIKeyAuth, input map[string]any) (any, error) {
	if err := apiNinjasValidateLocation(input, false); err != nil {
		return nil, err
	}
	query, err := apiNinjasLocationQuery(input)
	if err != nil {
		return nil, err
	}
	payload, err := e.get(ctx, auth, "/v1/airquality", query)
	if err != nil {
		return nil, err
	}
	record, ok := payload.(map[string]any)
	if !ok {
		return nil, contract.Errorf(contract.ErrProviderRequest, "API Ninjas air quality response must be an object.")
	}
	out := map[string]any{"overallAqi": apiNinjasResponseNumber(record, "overall_aqi")}
	for field, key := range map[string]string{
		"co": "CO", "no2": "NO2", "o3": "O3", "so2": "SO2", "pm25": "PM2.5", "pm10": "PM10",
	} {
		pollutant, ok := record[key].(map[string]any)
		if !ok {
			return nil, contract.Errorf(contract.ErrProviderRequest, "API Ninjas pollutant response must be an object.")
		}
		out[field] = map[string]any{
			"concentration": apiNinjasResponseNumber(pollutant, "concentration"),
			"aqi":           apiNinjasResponseNumber(pollutant, "aqi"),
		}
	}

	return out, nil
}

func (e *apiNinjasExecutor) timezone(ctx context.Context, auth providers.APIKeyAuth, input map[string]any) (any, error) {
	if err := apiNinjasValidateLocation(input, true); err != nil {
		return nil, err
	}
	query, err := apiNinjasLocationQuery(input)
	if err != nil {
		return nil, err
	}
	if value := providers.ProviderOptionalString(input, "timezone"); value != "" {
		query.Set("timezone", value)
	}
	payload, err := e.get(ctx, auth, "/v1/timezone", query)
	if err != nil {
		return nil, err
	}
	record, ok := payload.(map[string]any)
	if !ok {
		return nil, contract.Errorf(contract.ErrProviderRequest, "API Ninjas timezone response must be an object.")
	}
	out := map[string]any{
		"timezone":  apiNinjasResponseString(record, "timezone"),
		"utcOffset": apiNinjasResponseNumber(record, "utc_offset"),
		"localTime": apiNinjasResponseString(record, "local_time"),
	}
	if city, ok := record["city"].(string); ok && city != "" {
		out["city"] = city
	}

	return out, nil
}

func (e *apiNinjasExecutor) get(ctx context.Context, auth providers.APIKeyAuth, path string, query url.Values) (any, error) {
	target := e.baseURL + path
	if len(query) > 0 {
		target += "?" + query.Encode()
	}
	raw, status, err := providers.DoProviderCall(ctx, e.client, providers.ProviderCall{
		Method:  http.MethodGet,
		URL:     target,
		Headers: map[string]string{auth.HeaderName: auth.HeaderValue},
	})
	if err != nil {
		return nil, providers.ProviderRedactError(err, auth.HeaderValue)
	}
	payload := any(nil)
	if strings.TrimSpace(string(raw)) != "" {
		decoded, decodeErr := providers.ProviderJSONValue(raw)
		if decodeErr != nil {
			payload = string(raw)
		} else {
			payload = decoded
		}
	}
	if status < 200 || status >= 300 {
		return nil, apiNinjasStatusError(status, payload, auth.HeaderValue)
	}

	return payload, nil
}

func apiNinjasStatusError(status int, payload any, secret string) error {
	message := providers.ProviderRedactKey(apiNinjasErrorMessage(payload), secret)
	switch {
	case status == http.StatusTooManyRequests:
		return providers.ProviderStatusError(status, message)
	case status == http.StatusUnauthorized || status == http.StatusForbidden:
		return contract.Errorf(contract.ErrCredentialInvalid, "%s", message)
	default:
		return providers.ProviderStatusError(status, message)
	}
}

func apiNinjasErrorMessage(payload any) string {
	if text, ok := payload.(string); ok && strings.TrimSpace(text) != "" {
		return strings.TrimSpace(text)
	}
	if record, ok := payload.(map[string]any); ok {
		for _, key := range []string{"error", "message"} {
			if text, ok := record[key].(string); ok && strings.TrimSpace(text) != "" {
				return strings.TrimSpace(text)
			}
		}
	}

	return ""
}

func apiNinjasCoordinateQuery(input map[string]any) (url.Values, error) {
	query := url.Values{}
	for _, name := range []string{"lat", "lon"} {
		number, err := apiNinjasRequiredNumber(input, name)
		if err != nil {
			return nil, err
		}
		query.Set(name, strconv.FormatFloat(number, 'f', -1, 64))
	}

	return query, nil
}

func apiNinjasLocationQuery(input map[string]any) (url.Values, error) {
	query := url.Values{}
	for _, name := range []string{"lat", "lon"} {
		number, ok, err := providers.ProviderOptionalNumber(input, name)
		if err != nil {
			return nil, err
		}
		if ok {
			query.Set(name, strconv.FormatFloat(number, 'f', -1, 64))
		}
	}
	for _, name := range []string{"city", "state", "country"} {
		if value := providers.ProviderOptionalString(input, name); value != "" {
			query.Set(name, value)
		}
	}

	return query, nil
}

func apiNinjasValidateLocation(input map[string]any, allowTimezone bool) error {
	timezone := providers.ProviderOptionalString(input, "timezone")
	_, hasLat := input["lat"]
	_, hasLon := input["lon"]
	hasCoordinates := hasLat || hasLon
	hasCity := providers.ProviderOptionalString(input, "city") != "" ||
		providers.ProviderOptionalString(input, "state") != "" ||
		providers.ProviderOptionalString(input, "country") != ""
	if hasLat != hasLon {
		return contract.Errorf(contract.ErrInvalidInput, "lat and lon must be provided together.")
	}
	if !allowTimezone {
		if hasCoordinates && hasCity {
			return contract.Errorf(contract.ErrInvalidInput, "Provide either coordinates or city-based lookup fields, not both.")
		}
		if !hasCoordinates && providers.ProviderOptionalString(input, "city") == "" {
			return contract.Errorf(contract.ErrInvalidInput, "city is required when coordinates are not provided.")
		}
		return nil
	}
	if timezone != "" && (hasCoordinates || hasCity) {
		return contract.Errorf(contract.ErrInvalidInput, "Provide either timezone or premium location fields, not both.")
	}
	if hasCoordinates && hasCity {
		return contract.Errorf(contract.ErrInvalidInput, "Provide either coordinates or city-based lookup fields, not both.")
	}
	if timezone == "" && !hasCoordinates && providers.ProviderOptionalString(input, "city") == "" {
		return contract.Errorf(contract.ErrInvalidInput, "Provide timezone, coordinates, or city-based lookup fields.")
	}

	return nil
}

func apiNinjasRequiredNumber(input map[string]any, name string) (float64, error) {
	number, ok, err := providers.ProviderOptionalNumber(input, name)
	if err != nil {
		return 0, err
	}
	if !ok {
		return 0, contract.Errorf(contract.ErrInvalidInput, "%s must be a number.", name)
	}

	return number, nil
}

func apiNinjasObjectArray(payload any, label string) ([]map[string]any, error) {
	items, ok := payload.([]any)
	if !ok {
		return nil, contract.Errorf(contract.ErrProviderRequest, "%s must be an array.", label)
	}
	result := make([]map[string]any, 0, len(items))
	for _, item := range items {
		record, ok := item.(map[string]any)
		if !ok {
			return nil, contract.Errorf(contract.ErrProviderRequest, "%s contains a non-object item.", label)
		}
		result = append(result, record)
	}

	return result, nil
}

func apiNinjasWeatherMetrics(payload any) (map[string]any, error) {
	record, ok := payload.(map[string]any)
	if !ok {
		return nil, contract.Errorf(contract.ErrProviderRequest, "API Ninjas weather response must be an object.")
	}
	out := map[string]any{}
	for field, key := range map[string]string{
		"temp": "temp", "feelsLike": "feels_like", "minTemp": "min_temp", "maxTemp": "max_temp",
		"humidity": "humidity", "windSpeed": "wind_speed", "windDegrees": "wind_degrees",
		"sunrise": "sunrise", "sunset": "sunset",
	} {
		out[field] = apiNinjasResponseNumber(record, key)
	}

	return out, nil
}

func apiNinjasResponseString(record map[string]any, name string) string {
	text, ok := record[name].(string)
	if !ok || text == "" {
		return ""
	}

	return text
}

func apiNinjasResponseNumber(record map[string]any, name string) float64 {
	number, ok := record[name].(float64)
	if !ok {
		return 0
	}

	return number
}
