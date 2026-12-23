package geo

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

const ambeeAPIBaseURL = "https://api.ambeedata.com"

// ambeeExecutor implements the Ambee geocoding and air quality actions.
type ambeeExecutor struct {
	client  *http.Client
	baseURL string
}

func NewAmbeeExecutor() *ambeeExecutor {
	return &ambeeExecutor{client: http.DefaultClient, baseURL: ambeeAPIBaseURL}
}

func (e *ambeeExecutor) Execute(ctx context.Context, req contract.ExecuteRequest) (any, error) {
	auth, err := providers.ResolveAPIKey(req.Credentials, "Ambee", providers.APIKeyHeader("x-api-key", ""))
	if err != nil {
		return nil, err
	}

	switch req.ActionID {
	case "ambee.geocode_by_place":
		return e.geocodeByPlace(ctx, req.Input, auth)
	case "ambee.reverse_geocode_by_lat_lng":
		return e.reverseGeocodeByLatLng(ctx, req.Input, auth)
	case "ambee.get_air_quality_by_lat_lng":
		return e.getAirQualityByLatLng(ctx, req.Input, auth)
	case "ambee.get_air_quality_forecast_by_lat_lng":
		return e.getAirQualityForecastByLatLng(ctx, req.Input, auth)
	case "ambee.get_air_quality_history_by_lat_lng":
		return e.getAirQualityHistoryByLatLng(ctx, req.Input, auth)
	default:
		return nil, contract.Errorf(contract.ErrActionNotFound, "Action %s is not supported.", req.ActionID)
	}
}

func (e *ambeeExecutor) get(ctx context.Context, path string, query url.Values, auth providers.APIKeyAuth) (any, error) {
	raw, status, err := providers.DoProviderCall(ctx, e.client, providers.ProviderCall{
		Method:  http.MethodGet,
		URL:     strings.TrimRight(e.baseURL, "/") + path + "?" + query.Encode(),
		Headers: map[string]string{auth.HeaderName: auth.HeaderValue},
	})
	if err != nil {
		return nil, providers.ProviderRedactError(err, auth.HeaderValue)
	}

	payload := ambeePayload(raw)
	if status < 200 || status >= 300 {
		return nil, ambeeError(status, payload)
	}

	return payload, nil
}

func ambeePayload(raw []byte) any {
	value, err := providers.ProviderJSONValue(raw)
	if err != nil {
		text := strings.TrimSpace(string(raw))
		if text == "" {
			return nil
		}

		return text
	}

	return value
}

func ambeeError(status int, payload any) error {
	message := ambeeMessage(payload)
	if message == "" {
		message = "Ambee request failed with " + strconv.Itoa(status) + "."
	}

	switch status {
	case http.StatusTooManyRequests:
		return providers.ProviderStatusError(status, message)
	case http.StatusBadRequest:
		return contract.Errorf(contract.ErrInvalidInput, "%s", message)
	default:
		return providers.ProviderStatusError(status, message)
	}
}

func ambeeMessage(payload any) string {
	if text, ok := payload.(string); ok {
		return strings.TrimSpace(text)
	}
	record := ambeeObject(payload)
	if record == nil {
		return ""
	}
	if message := strings.TrimSpace(ambeeString(record["message"])); message != "" {
		return message
	}
	if data := ambeeObject(record["data"]); data != nil {
		if message := strings.TrimSpace(ambeeString(data["message"])); message != "" {
			return message
		}
	}

	return strings.TrimSpace(ambeeString(record["error"]))
}

func (e *ambeeExecutor) geocodeByPlace(ctx context.Context, input map[string]any, auth providers.APIKeyAuth) (any, error) {
	place, err := providers.ProviderInputString(input, "place")
	if err != nil {
		return nil, err
	}
	payload, err := e.get(ctx, "/geocode/by-place", url.Values{"place": {place}}, auth)
	if err != nil {
		return nil, err
	}
	record, err := ambeeUnwrap(payload, "Ambee geocode response")
	if err != nil {
		return nil, err
	}
	locations, err := ambeeLocations(record, "Ambee geocode response")
	if err != nil {
		return nil, err
	}

	return map[string]any{"locations": locations}, nil
}

func (e *ambeeExecutor) reverseGeocodeByLatLng(ctx context.Context, input map[string]any, auth providers.APIKeyAuth) (any, error) {
	query, err := ambeeCoordinateQuery(input)
	if err != nil {
		return nil, err
	}
	payload, err := e.get(ctx, "/geocode/reverse/by-lat-lng", query, auth)
	if err != nil {
		return nil, err
	}
	record, err := ambeeUnwrap(payload, "Ambee reverse geocode response")
	if err != nil {
		return nil, err
	}
	locations, err := ambeeLocations(record, "Ambee reverse geocode response")
	if err != nil {
		return nil, err
	}

	return ambeeCompact(map[string]any{
		"message":   ambeeOptionalString(record["message"]),
		"locations": locations,
	}), nil
}

func (e *ambeeExecutor) getAirQualityByLatLng(ctx context.Context, input map[string]any, auth providers.APIKeyAuth) (any, error) {
	query, err := ambeeCoordinateQuery(input)
	if err != nil {
		return nil, err
	}
	payload, err := e.get(ctx, "/latest/by-lat-lng", query, auth)
	if err != nil {
		return nil, err
	}
	record, err := ambeeUnwrap(payload, "Ambee air quality response")
	if err != nil {
		return nil, err
	}
	stations, err := ambeeArrayField(record, "stations", "Ambee air quality response")
	if err != nil {
		return nil, err
	}

	return ambeeCompact(map[string]any{
		"message":  ambeeOptionalString(record["message"]),
		"stations": stations,
	}), nil
}

func (e *ambeeExecutor) getAirQualityForecastByLatLng(ctx context.Context, input map[string]any, auth providers.APIKeyAuth) (any, error) {
	query, err := ambeeCoordinateQuery(input)
	if err != nil {
		return nil, err
	}
	payload, err := e.get(ctx, "/forecast/by-lat-lng", query, auth)
	if err != nil {
		return nil, err
	}
	record, err := ambeeUnwrap(payload, "Ambee air quality forecast response")
	if err != nil {
		return nil, err
	}
	forecast, err := ambeeArrayField(record, "data", "Ambee air quality forecast response")
	if err != nil {
		return nil, err
	}

	return ambeeCompact(map[string]any{
		"message":  ambeeOptionalString(record["message"]),
		"forecast": forecast,
	}), nil
}

func (e *ambeeExecutor) getAirQualityHistoryByLatLng(ctx context.Context, input map[string]any, auth providers.APIKeyAuth) (any, error) {
	query, err := ambeeCoordinateQuery(input)
	if err != nil {
		return nil, err
	}
	from, err := providers.ProviderInputString(input, "from")
	if err != nil {
		return nil, err
	}
	to, err := providers.ProviderInputString(input, "to")
	if err != nil {
		return nil, err
	}
	query.Set("from", from)
	query.Set("to", to)

	payload, err := e.get(ctx, "/history/by-lat-lng", query, auth)
	if err != nil {
		return nil, err
	}
	record, err := ambeeUnwrap(payload, "Ambee air quality history response")
	if err != nil {
		return nil, err
	}
	history, err := ambeeArrayField(record, "data", "Ambee air quality history response")
	if err != nil {
		return nil, err
	}

	return ambeeCompact(map[string]any{
		"message": ambeeOptionalString(record["message"]),
		"history": history,
	}), nil
}

func ambeeCoordinateQuery(input map[string]any) (url.Values, error) {
	lat, err := ambeeCoordinate(input, "lat")
	if err != nil {
		return nil, err
	}
	lng, err := ambeeCoordinate(input, "lng")
	if err != nil {
		return nil, err
	}
	query := url.Values{}
	query.Set("lat", strconv.FormatFloat(lat, 'f', -1, 64))
	query.Set("lng", strconv.FormatFloat(lng, 'f', -1, 64))

	return query, nil
}

func ambeeCoordinate(input map[string]any, name string) (float64, error) {
	value, ok, err := providers.ProviderOptionalNumber(input, name)
	if err != nil {
		return 0, err
	}
	if !ok {
		return 0, contract.Errorf(contract.ErrInvalidInput, "%s is required.", name)
	}

	return value, nil
}

// ambeeUnwrap peels the tool wrapper shape ({"successful": bool, "data": {...}})
// so the action sees the provider record itself.
func ambeeUnwrap(payload any, label string) (map[string]any, error) {
	record, err := ambeeRequireObject(payload, label)
	if err != nil {
		return nil, err
	}
	nested := ambeeObject(record["data"])
	if _, ok := record["successful"].(bool); ok && nested != nil {
		return nested, nil
	}

	return record, nil
}

func ambeeLocations(record map[string]any, label string) ([]any, error) {
	raw, ok := record["locations"].([]any)
	if !ok {
		raw, ok = record["data"].([]any)
	}
	if !ok {
		return nil, contract.Errorf(contract.ErrProviderRequest, "%s is missing location results.", label)
	}
	locations := make([]any, 0, len(raw))
	for index, item := range raw {
		object, err := ambeeRequireObject(item, fmt.Sprintf("%s.locations[%d]", label, index))
		if err != nil {
			return nil, err
		}
		locations = append(locations, object)
	}

	return locations, nil
}

func ambeeArrayField(record map[string]any, field, label string) ([]any, error) {
	raw, ok := record[field].([]any)
	if !ok {
		return nil, contract.Errorf(contract.ErrProviderRequest, "%s.%s must be an array.", label, field)
	}
	items := make([]any, 0, len(raw))
	for index, item := range raw {
		object, err := ambeeRequireObject(item, fmt.Sprintf("%s.%s[%d]", label, field, index))
		if err != nil {
			return nil, err
		}
		items = append(items, object)
	}

	return items, nil
}

func ambeeRequireObject(value any, label string) (map[string]any, error) {
	object := ambeeObject(value)
	if object == nil {
		return nil, contract.Errorf(contract.ErrProviderRequest, "%s must be an object.", label)
	}

	return object, nil
}

func ambeeObject(value any) map[string]any {
	object, _ := value.(map[string]any)

	return object
}

func ambeeString(value any) string {
	text, _ := value.(string)

	return text
}

func ambeeOptionalString(value any) any {
	text := strings.TrimSpace(ambeeString(value))
	if text == "" {
		return nil
	}

	return text
}

func ambeeCompact(fields map[string]any) map[string]any {
	for key, value := range fields {
		if value == nil {
			delete(fields, key)
		}
	}

	return fields
}
