package devtools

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

const apiverveBaseURL = "https://api.apiverve.com"

// apiverveExecutor implements the APIVerve utility actions.
type apiverveExecutor struct {
	client  *http.Client
	baseURL string
}

func NewApiverveExecutor() *apiverveExecutor {
	return &apiverveExecutor{client: http.DefaultClient, baseURL: apiverveBaseURL}
}

func (e *apiverveExecutor) Execute(ctx context.Context, req contract.ExecuteRequest) (any, error) {
	switch req.ActionID {
	case "apiverve.get_word_definition", "apiverve.find_antonyms", "apiverve.generate_advice",
		"apiverve.convert_currency", "apiverve.calculate_age", "apiverve.get_air_quality",
		"apiverve.get_airport_distance", "apiverve.lookup_airport", "apiverve.lookup_airlines":
	default:
		return nil, contract.Errorf(contract.ErrActionNotFound, "Action %s is not supported.", req.ActionID)
	}
	auth, err := providers.ResolveAPIKey(req.Credentials, "APIVerve", providers.APIKeyHeader("X-API-Key", ""))
	if err != nil {
		return nil, err
	}

	switch req.ActionID {
	case "apiverve.get_word_definition":
		return e.wordDefinition(ctx, auth, req.Input)
	case "apiverve.find_antonyms":
		return e.antonyms(ctx, auth, req.Input)
	case "apiverve.generate_advice":
		return e.advice(ctx, auth)
	case "apiverve.convert_currency":
		return e.currency(ctx, auth, req.Input)
	case "apiverve.calculate_age":
		return e.age(ctx, auth, req.Input)
	case "apiverve.get_air_quality":
		return e.airQuality(ctx, auth, req.Input)
	case "apiverve.get_airport_distance":
		return e.airportDistance(ctx, auth, req.Input)
	case "apiverve.lookup_airport":
		return e.airport(ctx, auth, req.Input)
	default:
		return e.airlines(ctx, auth, req.Input)
	}
}

func (e *apiverveExecutor) wordDefinition(ctx context.Context, auth providers.APIKeyAuth, input map[string]any) (any, error) {
	word, err := providers.ProviderInputString(input, "word")
	if err != nil {
		return nil, err
	}
	data, err := e.data(ctx, auth, "/v1/dictionary", url.Values{"word": {word}})
	if err != nil {
		return nil, err
	}
	record, err := apiverveRecord(data, "data")
	if err != nil {
		return nil, err
	}

	return map[string]any{
		"word":            apiverveString(record, "word"),
		"definitionCount": apiverveNumber(record, "definitionCount"),
		"definitions":     apiverveStringArray(record, "definitions"),
	}, nil
}

func (e *apiverveExecutor) antonyms(ctx context.Context, auth providers.APIKeyAuth, input map[string]any) (any, error) {
	word, err := providers.ProviderInputString(input, "word")
	if err != nil {
		return nil, err
	}
	data, err := e.data(ctx, auth, "/v1/antonym", url.Values{"word": {word}})
	if err != nil {
		return nil, err
	}
	record, err := apiverveRecord(data, "data")
	if err != nil {
		return nil, err
	}

	return map[string]any{
		"word":     apiverveString(record, "word"),
		"language": apiverveNullableString(record["language"]),
		"antonyms": apiverveStringArray(record, "antonyms"),
	}, nil
}

func (e *apiverveExecutor) advice(ctx context.Context, auth providers.APIKeyAuth) (any, error) {
	data, err := e.data(ctx, auth, "/v1/advice", nil)
	if err != nil {
		return nil, err
	}
	record, err := apiverveRecord(data, "data")
	if err != nil {
		return nil, err
	}

	return map[string]any{
		"id":     apiverveString(record, "id"),
		"advice": apiverveString(record, "advice"),
		"lang":   apiverveString(record, "lang"),
	}, nil
}

func (e *apiverveExecutor) currency(ctx context.Context, auth providers.APIKeyAuth, input map[string]any) (any, error) {
	value, ok, err := providers.ProviderOptionalNumber(input, "value")
	if err != nil {
		return nil, err
	}
	if !ok {
		return nil, contract.Errorf(contract.ErrInvalidInput, "value must be a number.")
	}
	from, err := apiverveAlphaCode(input["from"], "from", 3)
	if err != nil {
		return nil, err
	}
	to, err := apiverveAlphaCode(input["to"], "to", 3)
	if err != nil {
		return nil, err
	}
	data, err := e.data(ctx, auth, "/v1/currencyconverter", url.Values{
		"value": {strconv.FormatFloat(value, 'f', -1, 64)},
		"from":  {from},
		"to":    {to},
	})
	if err != nil {
		return nil, err
	}
	record, err := apiverveRecord(data, "data")
	if err != nil {
		return nil, err
	}

	return map[string]any{
		"from":            apiverveString(record, "from"),
		"to":              apiverveString(record, "to"),
		"value":           apiverveNumber(record, "value"),
		"convertedValue":  apiverveNumber(record, "convertedValue"),
		"rate":            apiverveNumber(record, "rate"),
		"change24h":       apiverveNullableNumber(record["change24h"]),
		"change24hPct":    apiverveNullableNumber(record["change24hPct"]),
		"changeDirection": apiverveNullableString(record["changeDirection"]),
		"high24h":         apiverveNullableNumber(record["high24h"]),
		"low24h":          apiverveNullableNumber(record["low24h"]),
	}, nil
}

func (e *apiverveExecutor) age(ctx context.Context, auth providers.APIKeyAuth, input map[string]any) (any, error) {
	dob, err := providers.ProviderInputString(input, "dob")
	if err != nil {
		return nil, err
	}
	data, err := e.data(ctx, auth, "/v1/agecalculator", url.Values{"dob": {dob}})
	if err != nil {
		return nil, err
	}
	record, err := apiverveRecord(data, "data")
	if err != nil {
		return nil, err
	}
	insights, err := apiverveRecord(record["insights"], "insights")
	if err != nil {
		return nil, err
	}
	ageWords, err := apiverveRecord(record["age_words"], "age_words")
	if err != nil {
		return nil, err
	}

	return map[string]any{
		"dob":          apiverveString(record, "dob"),
		"ageBreakdown": apiverveBreakdown(record["age_breakdown"], "age_breakdown"),
		"ageWords": map[string]any{
			"years":   apiverveString(ageWords, "years"),
			"ordinal": apiverveString(ageWords, "ordinal"),
			"full":    apiverveString(ageWords, "full"),
			"locale":  apiverveString(ageWords, "locale"),
		},
		"timezone":     apiverveString(record, "timezone"),
		"locale":       apiverveString(record, "locale"),
		"nextBirthday": apiverveNextBirthday(record["next_birthday"]),
		"insights": map[string]any{
			"generation":      apiverveNullableString(insights["generation"]),
			"zodiacSign":      apiverveNullableString(insights["zodiacSign"]),
			"chineseZodiac":   apiverveNullableString(insights["chineseZodiac"]),
			"birthstone":      apiverveNullableString(insights["birthstone"]),
			"dayOfWeekBorn":   apiverveNullableString(insights["dayOfWeekBorn"]),
			"isLeapYearBirth": apiverveBoolOrNull(insights["isLeapYearBirth"]),
			"milestones":      apiverveMilestones(insights["milestones"]),
		},
	}, nil
}

func (e *apiverveExecutor) airQuality(ctx context.Context, auth providers.APIKeyAuth, input map[string]any) (any, error) {
	query := url.Values{}
	for _, name := range []string{"city", "zip"} {
		if value := providers.ProviderOptionalString(input, name); value != "" {
			query.Set(name, value)
		}
	}
	if query.Get("city") == "" && query.Get("zip") == "" {
		return nil, contract.Errorf(contract.ErrInvalidInput, "city or zip is required.")
	}
	data, err := e.data(ctx, auth, "/v1/airquality", query)
	if err != nil {
		return nil, err
	}
	record, err := apiverveRecord(data, "data")
	if err != nil {
		return nil, err
	}

	return map[string]any{
		"pm25":            apiverveNumber(record, "pm2_5"),
		"pm10":            apiverveNumber(record, "pm10"),
		"carbonMonoxide":  apiverveNumber(record, "carbonMonoxide"),
		"ozone":           apiverveNumber(record, "ozone"),
		"nitrogenDioxide": apiverveNumber(record, "nitrogenDioxide"),
		"sulfurDioxide":   apiverveNumber(record, "sulfurdioxide"),
		"usEpaIndex":      apiverveNumber(record, "usEpaIndex"),
		"gbDefraIndex":    apiverveNumber(record, "gbDefraIndex"),
		"recommendation":  apiverveString(record, "recommendation"),
		"city":            apiverveNullableString(record["city"]),
	}, nil
}

func (e *apiverveExecutor) airportDistance(ctx context.Context, auth providers.APIKeyAuth, input map[string]any) (any, error) {
	iata1, err := apiverveAlphaCode(input["iata1"], "iata1", 3)
	if err != nil {
		return nil, err
	}
	iata2, err := apiverveAlphaCode(input["iata2"], "iata2", 3)
	if err != nil {
		return nil, err
	}
	data, err := e.data(ctx, auth, "/v1/airportdistance", url.Values{"iata1": {iata1}, "iata2": {iata2}})
	if err != nil {
		return nil, err
	}
	record, err := apiverveRecord(data, "data")
	if err != nil {
		return nil, err
	}

	return map[string]any{
		"distanceMiles":         apiverveNumber(record, "distanceMiles"),
		"distanceKm":            apiverveNumber(record, "distanceKm"),
		"distanceNauticalMiles": apiverveNumber(record, "distanceNauticalMiles"),
		"estimatedFlightTime":   apiverveString(record, "estimatedFlightTime"),
		"timezoneDiffHours":     apiverveNullableNumber(record["timezoneDiffHours"]),
		"bearing":               apiverveNullableNumber(record["bearing"]),
		"direction":             apiverveNullableString(record["direction"]),
		"isInternational":       apiverveBoolOrNull(record["isInternational"]),
		"carbonEstimateKg":      apiverveNullableNumber(record["carbonEstimateKg"]),
		"airport1":              apiverveDistanceAirport(record["airport1"], "airport1"),
		"airport2":              apiverveDistanceAirport(record["airport2"], "airport2"),
	}, nil
}

func (e *apiverveExecutor) airport(ctx context.Context, auth providers.APIKeyAuth, input map[string]any) (any, error) {
	iata, err := apiverveAlphaCode(input["iata"], "iata", 3)
	if err != nil {
		return nil, err
	}
	data, err := e.data(ctx, auth, "/v1/airports", url.Values{"iata": {iata}})
	if err != nil {
		return nil, err
	}
	record, err := apiverveRecord(data, "data")
	if err != nil {
		return nil, err
	}
	out := map[string]any{
		"icao":      apiverveString(record, "icao"),
		"iata":      apiverveString(record, "iata"),
		"name":      apiverveString(record, "name"),
		"city":      apiverveString(record, "city"),
		"state":     apiverveNullableString(record["state"]),
		"country":   apiverveString(record, "country"),
		"elevation": apiverveNullableNumber(record["elevation"]),
		"latitude":  apiverveNumber(record, "lat"),
		"longitude": apiverveNumber(record, "lon"),
		"timezone":  apiverveNullableString(record["tz"]),
		"cityInfo":  apiverveAirportCityInfo(record["city_info"]),
		"raw":       record,
	}

	return out, nil
}

func (e *apiverveExecutor) airlines(ctx context.Context, auth providers.APIKeyAuth, input map[string]any) (any, error) {
	query := url.Values{}
	if name := providers.ProviderOptionalString(input, "name"); name != "" {
		query.Set("name", name)
	}
	if value, ok := input["iata"]; ok && value != nil {
		iata, err := apiverveAlphaCode(value, "iata", 2)
		if err != nil {
			return nil, err
		}
		query.Set("iata", iata)
	}
	if query.Get("name") == "" && query.Get("iata") == "" {
		return nil, contract.Errorf(contract.ErrInvalidInput, "name or iata is required.")
	}
	data, err := e.data(ctx, auth, "/v1/airlinelookup", query)
	if err != nil {
		return nil, err
	}
	items, ok := data.([]any)
	if !ok {
		return nil, contract.Errorf(contract.ErrProviderRequest, "APIVerve response missing array field: data")
	}
	airlines := make([]map[string]any, 0, len(items))
	for _, item := range items {
		record, err := apiverveRecord(item, "data")
		if err != nil {
			return nil, err
		}
		airlines = append(airlines, map[string]any{
			"name":      apiverveString(record, "name"),
			"alias":     apiverveNullableString(record["alias"]),
			"iata":      apiverveNullableString(record["iata"]),
			"icao":      apiverveNullableString(record["icao"]),
			"callsign":  apiverveNullableString(record["callsign"]),
			"country":   apiverveNullableString(record["country"]),
			"id":        apiverveNullableString(record["id"]),
			"isLowCost": apiverveBoolOrNull(record["islowcost"]),
			"logoUrl":   apiverveNullableString(record["logourl"]),
			"raw":       record,
		})
	}

	return map[string]any{"airlines": airlines}, nil
}

func (e *apiverveExecutor) data(ctx context.Context, auth providers.APIKeyAuth, path string, query url.Values) (any, error) {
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
	payload, err := providers.ProviderJSONValue(raw)
	if err != nil {
		return nil, err
	}
	if status < 200 || status >= 300 {
		return nil, apiverveStatusError(status, payload, auth.HeaderValue)
	}
	envelope, ok := payload.(map[string]any)
	if !ok {
		return nil, contract.Errorf(contract.ErrProviderRequest, "APIVerve returned an invalid payload.")
	}
	if envelope["status"] == "error" {
		message := apiverveErrorMessage(envelope)
		if message == "" {
			message = "APIVerve request failed."
		}
		return nil, contract.Errorf(contract.ErrProviderRequest, "%s", message)
	}
	if envelope["status"] != "ok" {
		return nil, contract.Errorf(contract.ErrProviderRequest, "APIVerve response envelope is missing.")
	}
	if _, ok := envelope["data"]; !ok {
		return nil, contract.Errorf(contract.ErrProviderRequest, "APIVerve response data is missing.")
	}

	return envelope["data"], nil
}

func apiverveStatusError(status int, payload any, secret string) error {
	message := providers.ProviderRedactKey(apiverveErrorMessage(payload), secret)
	if message == "" {
		message = fmt.Sprintf("APIVerve request failed with status %d.", status)
	}
	switch {
	case status == http.StatusTooManyRequests:
		return providers.ProviderStatusError(status, message)
	case status == http.StatusUnauthorized || status == http.StatusForbidden:
		return contract.Errorf(contract.ErrCredentialInvalid, "%s", message)
	case status == http.StatusBadRequest || status == http.StatusNotFound || status == http.StatusMethodNotAllowed:
		return contract.Errorf(contract.ErrInvalidInput, "%s", message)
	default:
		return providers.ProviderStatusError(status, message)
	}
}

func apiverveErrorMessage(payload any) string {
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

func apiverveAlphaCode(value any, field string, length int) (string, error) {
	text, ok := value.(string)
	if !ok || strings.TrimSpace(text) == "" {
		return "", contract.Errorf(contract.ErrInvalidInput, "%s must be a non-empty string.", field)
	}
	text = strings.ToUpper(strings.TrimSpace(text))
	if len(text) != length {
		return "", contract.Errorf(contract.ErrInvalidInput, "%s must be a %d-letter code.", field, length)
	}
	for _, char := range text {
		if char < 'A' || char > 'Z' {
			return "", contract.Errorf(contract.ErrInvalidInput, "%s must be a %d-letter code.", field, length)
		}
	}

	return text, nil
}

func apiverveRecord(value any, field string) (map[string]any, error) {
	record, ok := value.(map[string]any)
	if !ok {
		return nil, contract.Errorf(contract.ErrProviderRequest, "APIVerve response missing object field: %s", field)
	}

	return record, nil
}

func apiverveString(record map[string]any, field string) string {
	text, _ := record[field].(string)
	if text == "" {
		return ""
	}

	return text
}

func apiverveNumber(record map[string]any, field string) float64 {
	number, _ := record[field].(float64)

	return number
}

func apiverveNullableString(value any) any {
	if text, ok := value.(string); ok {
		return text
	}

	return nil
}

func apiverveNullableNumber(value any) any {
	if number, ok := value.(float64); ok {
		return number
	}

	return nil
}

func apiverveBoolOrNull(value any) any {
	if flag, ok := value.(bool); ok {
		return flag
	}

	return nil
}

func apiverveStringArray(record map[string]any, field string) []string {
	items, ok := record[field].([]any)
	if !ok {
		return []string{}
	}
	result := make([]string, 0, len(items))
	for _, item := range items {
		if text, ok := item.(string); ok {
			result = append(result, text)
		}
	}

	return result
}

func apiverveBreakdown(value any, field string) map[string]any {
	record, _ := value.(map[string]any)
	out := map[string]any{}
	for _, name := range []string{"years", "months", "weeks", "days", "hours", "minutes", "seconds"} {
		out[name] = apiverveNumber(record, name)
	}

	return out
}

func apiverveNextBirthday(value any) map[string]any {
	record, _ := value.(map[string]any)
	out := map[string]any{}
	for _, name := range []string{"months", "weeks", "days", "hours", "minutes", "seconds"} {
		out[name] = apiverveNumber(record, name)
	}

	return out
}

func apiverveMilestones(value any) map[string]any {
	record, _ := value.(map[string]any)

	return map[string]any{
		"canVoteUS":      apiverveBoolOrNull(record["canVoteUS"]),
		"canDrinkUS":     apiverveBoolOrNull(record["canDrinkUS"]),
		"canRentCarUS":   apiverveBoolOrNull(record["canRentCarUS"]),
		"seniorDiscount": apiverveBoolOrNull(record["seniorDiscount"]),
	}
}

func apiverveDistanceAirport(value any, field string) map[string]any {
	record, _ := value.(map[string]any)

	return map[string]any{
		"name":      apiverveString(record, "name"),
		"iata":      apiverveString(record, "iata"),
		"icao":      apiverveString(record, "icao"),
		"city":      apiverveString(record, "city"),
		"state":     apiverveNullableString(record["state"]),
		"country":   apiverveString(record, "country"),
		"elevation": apiverveNullableNumber(record["elevation"]),
		"latitude":  apiverveNumber(record, "latitude"),
		"longitude": apiverveNumber(record, "longitude"),
		"timezone":  apiverveNullableString(record["timezone"]),
	}
}

func apiverveAirportCityInfo(value any) any {
	record, ok := value.(map[string]any)
	if !ok {
		return nil
	}

	return map[string]any{
		"name":    apiverveString(record, "name"),
		"altName": apiverveNullableString(record["altName"]),
		"country": apiverveString(record, "country"),
	}
}
