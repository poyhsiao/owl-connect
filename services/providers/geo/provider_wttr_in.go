package geo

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

// wttrInExecutor implements the wttr.in weather action.
type wttrInExecutor struct {
	client  *http.Client
	baseURL string
}

func NewWttrInExecutor() *wttrInExecutor {
	return &wttrInExecutor{client: http.DefaultClient, baseURL: "https://wttr.in"}
}

func (e *wttrInExecutor) Execute(ctx context.Context, req contract.ExecuteRequest) (any, error) {
	if req.ActionID != "wttr_in.get_weather" {
		return nil, contract.Errorf(contract.ErrActionNotFound, "Action %s is not supported.", req.ActionID)
	}

	target := e.baseURL + "/" + wttrEncodedLocation(providers.ProviderOptionalString(req.Input, "location"))
	query := url.Values{}
	format := "j1"
	if value, _ := req.Input["format"].(string); value == "j1" || value == "j2" {
		format = value
	}
	query.Set("format", format)
	if lang := providers.ProviderOptionalString(req.Input, "lang"); lang != "" {
		query.Set("lang", lang)
	}
	switch units, _ := req.Input["units"].(string); units {
	case "metric":
		query.Set("m", "")
	case "us":
		query.Set("u", "")
	}
	target += "?" + query.Encode()

	raw, status, err := providers.DoProviderCall(ctx, e.client, providers.ProviderCall{Method: http.MethodGet, URL: target})
	if err != nil {
		return nil, err
	}
	if status < 200 || status >= 300 {
		message := strings.TrimSpace(string(raw))
		if message == "" {
			message = http.StatusText(status)
		}

		return nil, providers.ProviderStatusError(status, message)
	}

	value, err := providers.ProviderJSONValue(raw)
	if err != nil {
		return nil, err
	}
	root, ok := value.(map[string]any)
	if !ok {
		return nil, contract.Errorf(contract.ErrProviderRequest, "wttr.in response must be a JSON object.")
	}
	current := wttrFirstObject(root["current_condition"])
	if current == nil {
		return nil, contract.Errorf(contract.ErrProviderRequest, "wttr.in response missing current_condition.")
	}

	forecast := make([]any, 0)
	for _, day := range wttrObjectArray(root["weather"]) {
		forecast = append(forecast, normalizeWttrForecastDay(day))
	}

	return map[string]any{
		"location": normalizeWttrLocation(root),
		"current":  normalizeWttrCurrent(current),
		"forecast": forecast,
		"raw":      root,
	}, nil
}

// wttrEncodedLocation matches encodeURIComponent per path segment while
// keeping commas readable, as the original provider does.
func wttrEncodedLocation(location string) string {
	if location == "" {
		return ""
	}
	segments := strings.Split(location, "/")
	for i := range segments {
		segments[i] = providers.JSEncode(segments[i])
	}

	return strings.ReplaceAll(strings.Join(segments, "%2F"), "%2C", ",")
}

func normalizeWttrLocation(root map[string]any) map[string]any {
	nearest := wttrFirstObject(root["nearest_area"])
	request := wttrFirstObject(root["request"])

	return map[string]any{
		"name":      wttrNullString(wttrFirstValue(nearest["areaName"])),
		"region":    wttrNullString(wttrFirstValue(nearest["region"])),
		"country":   wttrNullString(wttrFirstValue(nearest["country"])),
		"latitude":  wttrOptionalNumber(nearest["latitude"]),
		"longitude": wttrOptionalNumber(nearest["longitude"]),
		"query":     wttrNullString(wttrOptionalString(request["query"])),
		"type":      wttrNullString(wttrOptionalString(request["type"])),
	}
}

func normalizeWttrCurrent(current map[string]any) map[string]any {
	description := strings.TrimSpace(wttrFirstValue(current["weatherDesc"]))

	return map[string]any{
		"observationTime":      wttrNullString(wttrOptionalString(current["observation_time"])),
		"description":          wttrNullString(description),
		"weatherCode":          wttrNullString(wttrOptionalString(current["weatherCode"])),
		"temperatureC":         wttrOptionalNumber(current["temp_C"]),
		"temperatureF":         wttrOptionalNumber(current["temp_F"]),
		"feelsLikeC":           wttrOptionalNumber(current["FeelsLikeC"]),
		"feelsLikeF":           wttrOptionalNumber(current["FeelsLikeF"]),
		"humidity":             wttrOptionalNumber(current["humidity"]),
		"cloudCover":           wttrOptionalNumber(current["cloudcover"]),
		"pressureMb":           wttrOptionalNumber(current["pressure"]),
		"precipitationMm":      wttrOptionalNumber(current["precipMM"]),
		"windSpeedKmph":        wttrOptionalNumber(current["windspeedKmph"]),
		"windSpeedMiles":       wttrOptionalNumber(current["windspeedMiles"]),
		"windDirectionDegree":  wttrOptionalNumber(current["winddirDegree"]),
		"windDirection16Point": wttrNullString(wttrOptionalString(current["winddir16Point"])),
		"uvIndex":              wttrOptionalNumber(current["uvIndex"]),
		"visibilityKm":         wttrOptionalNumber(current["visibility"]),
		"iconUrl":              wttrNullString(wttrFirstValue(current["weatherIconUrl"])),
	}
}

func normalizeWttrForecastDay(day map[string]any) map[string]any {
	astronomy := wttrFirstObject(day["astronomy"])
	if astronomy == nil {
		astronomy = map[string]any{}
	}

	return map[string]any{
		"date":     wttrNullString(wttrOptionalString(day["date"])),
		"minTempC": wttrOptionalNumber(day["mintempC"]),
		"maxTempC": wttrOptionalNumber(day["maxtempC"]),
		"avgTempC": wttrOptionalNumber(day["avgtempC"]),
		"minTempF": wttrOptionalNumber(day["mintempF"]),
		"maxTempF": wttrOptionalNumber(day["maxtempF"]),
		"avgTempF": wttrOptionalNumber(day["avgtempF"]),
		"uvIndex":  wttrOptionalNumber(day["uvIndex"]),
		"sunHours": wttrOptionalNumber(day["sunHour"]),
		"astronomy": map[string]any{
			"sunrise":          wttrNullString(wttrOptionalString(astronomy["sunrise"])),
			"sunset":           wttrNullString(wttrOptionalString(astronomy["sunset"])),
			"moonrise":         wttrNullString(wttrOptionalString(astronomy["moonrise"])),
			"moonset":          wttrNullString(wttrOptionalString(astronomy["moonset"])),
			"moonPhase":        wttrNullString(wttrOptionalString(astronomy["moon_phase"])),
			"moonIllumination": wttrOptionalNumber(astronomy["moon_illumination"]),
		},
	}
}

func wttrObjectArray(value any) []map[string]any {
	items, ok := value.([]any)
	if !ok {
		return nil
	}
	out := make([]map[string]any, 0, len(items))
	for _, item := range items {
		if object, ok := item.(map[string]any); ok {
			out = append(out, object)
		}
	}

	return out
}

func wttrFirstObject(value any) map[string]any {
	items := wttrObjectArray(value)
	if len(items) == 0 {
		return nil
	}

	return items[0]
}

func wttrFirstValue(value any) string {
	first := wttrFirstObject(value)
	if first == nil {
		return ""
	}

	return wttrOptionalString(first["value"])
}

func wttrOptionalString(value any) string {
	text, _ := value.(string)

	return text
}

func wttrNullString(value string) any {
	if value == "" {
		return nil
	}

	return value
}

func wttrOptionalNumber(value any) any {
	text, ok := value.(string)
	if !ok {
		return nil
	}
	parsed, err := strconv.ParseFloat(strings.TrimSpace(text), 64)
	if err != nil || math.IsNaN(parsed) || math.IsInf(parsed, 0) {
		return nil
	}

	return parsed
}
