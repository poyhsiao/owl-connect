package geo

import (
	"context"
	"net/http"

	"app/services/contract"
	"app/services/providers"
)

const weatherapiDefaultBaseURL = "https://api.weatherapi.com/v1/"

type weatherapiExecutor struct {
	client  *http.Client
	baseURL string
}

func NewWeatherapiExecutor() *weatherapiExecutor {
	return &weatherapiExecutor{client: http.DefaultClient, baseURL: weatherapiDefaultBaseURL}
}

func (e *weatherapiExecutor) Execute(ctx context.Context, req contract.ExecuteRequest) (any, error) {
	return providers.ExecuteREST(ctx, e.client, providers.RESTSpec{
		Label:   "WeatherAPI",
		BaseURL: e.baseURL,
		Auth:    providers.APIKeyQuery("key"),
		Prepare: func(_ string, input map[string]any) (map[string]any, error) {
			prepared := make(map[string]any, len(input)+3)
			for key, value := range input {
				prepared[key] = value
			}
			if value, ok := input["query"]; ok {
				prepared["q"] = value
			}
			if value, ok := input["language"]; ok {
				prepared["lang"] = value
			}
			if value, ok := input["date"]; ok {
				prepared["dt"] = value
			}
			return prepared, nil
		},
		Routes: map[string]providers.RESTRoute{
			"weatherapi.search_locations": {
				Method:   http.MethodGet,
				Path:     "/search.json",
				Required: []string{"q"},
				Query:    []string{"q"},
			},
			"weatherapi.get_current_weather": {
				Method:   http.MethodGet,
				Path:     "/current.json",
				Required: []string{"q"},
				Query:    []string{"q", "lang"},
			},
			"weatherapi.get_forecast": {
				Method:   http.MethodGet,
				Path:     "/forecast.json",
				Required: []string{"q", "days"},
				Query:    []string{"q", "days", "dt", "lang"},
			},
			"weatherapi.get_astronomy": {
				Method:   http.MethodGet,
				Path:     "/astronomy.json",
				Required: []string{"q", "dt"},
				Query:    []string{"q", "dt"},
			},
			"weatherapi.get_timezone": {
				Method:   http.MethodGet,
				Path:     "/timezone.json",
				Required: []string{"q"},
				Query:    []string{"q"},
			},
		},
		Message:   func(payload any, _ int) string { return providers.ProviderRESTPayloadMessage(payload) },
		Transform: weatherapiTransform,
	}, req)
}

func weatherapiRecord(value any) map[string]any {
	record, _ := value.(map[string]any)
	return record
}

func weatherapiTransform(action string, payload any, _ http.Header, _ map[string]any) (any, error) {
	record := weatherapiRecord(payload)
	if action == "weatherapi.search_locations" {
		items, ok := payload.([]any)
		if !ok {
			return nil, contract.Errorf(contract.ErrProviderRequest, "WeatherAPI search returned a non-array payload.")
		}
		results := []any{}
		for _, item := range items {
			entry := weatherapiRecord(item)
			if entry == nil {
				continue
			}
			results = append(results, map[string]any{
				"id":      entry["id"],
				"name":    providers.ProviderStringValue(entry["name"]),
				"region":  providers.ProviderStringValue(entry["region"]),
				"country": providers.ProviderStringValue(entry["country"]),
				"lat":     entry["lat"],
				"lon":     entry["lon"],
				"url":     providers.ProviderStringValue(entry["url"]),
				"raw":     entry,
			})
		}
		return map[string]any{"results": results}, nil
	}
	if record == nil {
		return nil, contract.Errorf(contract.ErrProviderRequest, "WeatherAPI returned an invalid payload.")
	}
	location := weatherapiRecord(record["location"])
	switch action {
	case "weatherapi.get_current_weather":
		current := weatherapiRecord(record["current"])
		if location == nil || current == nil {
			return nil, contract.Errorf(contract.ErrProviderRequest, "WeatherAPI current weather response missing location or current.")
		}
		return map[string]any{"location": location, "current": current}, nil
	case "weatherapi.get_forecast":
		current := weatherapiRecord(record["current"])
		forecast := weatherapiRecord(record["forecast"])
		days, ok := forecast["forecastday"].([]any)
		if location == nil || current == nil || !ok {
			return nil, contract.Errorf(contract.ErrProviderRequest, "WeatherAPI forecast response missing location, current, or forecast days.")
		}
		forecastDays := []any{}
		for _, day := range days {
			if entry := weatherapiRecord(day); entry != nil {
				forecastDays = append(forecastDays, entry)
			}
		}
		return map[string]any{"location": location, "current": current, "forecastDays": forecastDays}, nil
	case "weatherapi.get_astronomy":
		astro := weatherapiRecord(weatherapiRecord(record["astronomy"])["astro"])
		if location == nil || astro == nil {
			return nil, contract.Errorf(contract.ErrProviderRequest, "WeatherAPI astronomy response missing location or astro.")
		}
		return map[string]any{"location": location, "astronomy": astro}, nil
	default:
		if location == nil {
			return nil, contract.Errorf(contract.ErrProviderRequest, "WeatherAPI timezone response missing location.")
		}
		timezone := map[string]any{}
		for _, key := range []string{"tz_id", "localtime_epoch", "localtime"} {
			if value, ok := location[key]; ok && providers.ProviderBodyPresent(value) {
				timezone[key] = value
			}
		}
		return map[string]any{"location": location, "timezone": timezone}, nil
	}
}
