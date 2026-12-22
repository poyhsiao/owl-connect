package geo

import (
	"app/services/contract"
	"app/services/providers"
	"context"
	"net/http"
	"net/url"
	"strconv"
)

const weatherbitBaseURL = "https://api.weatherbit.io"

// weatherbitExecutor implements the Weatherbit weather actions.
type weatherbitExecutor struct {
	client  *http.Client
	baseURL string
}

func NewWeatherbitExecutor() *weatherbitExecutor {
	return &weatherbitExecutor{client: http.DefaultClient, baseURL: weatherbitBaseURL}
}

func (e *weatherbitExecutor) Execute(ctx context.Context, req contract.ExecuteRequest) (any, error) {
	auth, err := providers.ResolveAPIKey(req.Credentials, "Weatherbit", providers.APIKeyQuery("key"))
	if err != nil {
		return nil, err
	}

	path := ""
	switch req.ActionID {
	case "weatherbit.get_current_weather", "weatherbit.get_daily_forecast", "weatherbit.get_hourly_forecast":
	default:
		return nil, contract.Errorf(contract.ErrActionNotFound, "Action %s is not supported.", req.ActionID)
	}
	params, err := weatherbitLocationQuery(req.Input)
	if err != nil {
		return nil, err
	}
	if params == nil {
		return nil, contract.Errorf(contract.ErrInvalidInput, "Provide latitude and longitude, city, postal_code, or city_id.")
	}
	for _, name := range []string{"language", "units"} {
		if value := providers.ProviderOptionalString(req.Input, name); value != "" {
			key := name
			if name == "language" {
				key = "lang"
			}
			params.Set(key, value)
		}
	}

	switch req.ActionID {
	case "weatherbit.get_current_weather":
		path = "/v2.0/current"
		if include := providers.ProviderStringListQuery(req.Input["include"]); include != "" {
			params.Set("include", include)
		}
	case "weatherbit.get_daily_forecast":
		path = "/v2.0/forecast/daily"
		if days, ok, err := providers.ProviderOptionalInt(req.Input, "days"); err != nil {
			return nil, err
		} else if ok {
			if days < 1 || days > 16 {
				return nil, contract.Errorf(contract.ErrInvalidInput, "days must be between 1 and 16.")
			}
			params.Set("days", strconv.Itoa(days))
		}
	case "weatherbit.get_hourly_forecast":
		path = "/v2.0/forecast/hourly"
		if hours, ok, err := providers.ProviderOptionalInt(req.Input, "hours"); err != nil {
			return nil, err
		} else if ok {
			if hours < 1 || hours > 240 {
				return nil, contract.Errorf(contract.ErrInvalidInput, "hours must be between 1 and 240.")
			}
			params.Set("hours", strconv.Itoa(hours))
		}
	default:
		return nil, contract.Errorf(contract.ErrActionNotFound, "Action %s is not supported.", req.ActionID)
	}
	params.Set(auth.QueryName, auth.QueryValue)

	raw, status, err := providers.DoProviderCall(ctx, e.client, providers.ProviderCall{Method: http.MethodGet, URL: e.baseURL + path + "?" + params.Encode()})
	if err != nil {
		return nil, providers.ProviderRedactError(err, auth.QueryValue)
	}
	payload, decodeErr := providers.ProviderJSONValue(raw)
	object, _ := payload.(map[string]any)
	if status < 200 || status >= 300 || object != nil && weatherbitMessage(object) != "" {
		return nil, weatherbitResponseError(object, status)
	}
	if decodeErr != nil {
		return nil, decodeErr
	}
	if object == nil {
		return nil, contract.Errorf(contract.ErrProviderRequest, "Weatherbit returned an invalid response.")
	}
	data, err := weatherbitData(object)
	if err != nil {
		return nil, err
	}

	if req.ActionID == "weatherbit.get_current_weather" {
		count := len(data)
		if number, ok := object["count"].(float64); ok {
			count = int(number)
		}

		return map[string]any{"observations": data, "count": count}, nil
	}
	cityName := providers.ProviderStringOrEmpty(object["city_name"])
	countryCode := providers.ProviderStringOrEmpty(object["country_code"])
	latitude, okLat := object["lat"].(float64)
	longitude, okLon := object["lon"].(float64)
	timezone := providers.ProviderStringOrEmpty(object["timezone"])
	if cityName == "" || countryCode == "" || !okLat || !okLon || timezone == "" {
		return nil, contract.Errorf(contract.ErrProviderRequest, "Weatherbit forecast response is missing location fields.")
	}

	return map[string]any{
		"city_name":    cityName,
		"country_code": countryCode,
		"latitude":     latitude,
		"longitude":    longitude,
		"timezone":     timezone,
		"forecast":     data,
	}, nil
}

func weatherbitLocationQuery(input map[string]any) (url.Values, error) {
	params := url.Values{}
	if latitude, hasLat, err := providers.ProviderOptionalNumber(input, "latitude"); err != nil {
		return nil, err
	} else if hasLat {
		longitude, hasLon, err := providers.ProviderOptionalNumber(input, "longitude")
		if err != nil {
			return nil, err
		}
		if !hasLon {
			return nil, contract.Errorf(contract.ErrInvalidInput, "longitude is required with latitude.")
		}
		if latitude < -90 || latitude > 90 {
			return nil, contract.Errorf(contract.ErrInvalidInput, "latitude must be between -90 and 90.")
		}
		if longitude < -180 || longitude > 180 {
			return nil, contract.Errorf(contract.ErrInvalidInput, "longitude must be between -180 and 180.")
		}
		params.Set("lat", strconv.FormatFloat(latitude, 'f', -1, 64))
		params.Set("lon", strconv.FormatFloat(longitude, 'f', -1, 64))

		return params, nil
	}
	if city := providers.ProviderOptionalString(input, "city"); city != "" {
		params.Set("city", city)
	}
	for _, name := range []string{"state", "country", "postal_code"} {
		if value := providers.ProviderOptionalString(input, name); value != "" {
			params.Set(name, value)
		}
	}
	if cityID, ok, err := providers.ProviderOptionalInt(input, "city_id"); err != nil {
		return nil, err
	} else if ok {
		params.Set("city_id", strconv.Itoa(cityID))
	}
	if len(params) == 0 {
		return nil, nil
	}

	return params, nil
}

func weatherbitData(object map[string]any) ([]any, error) {
	items, ok := object["data"].([]any)
	if !ok {
		return nil, contract.Errorf(contract.ErrProviderRequest, "Weatherbit response did not include data.")
	}
	data := make([]any, 0, len(items))
	for index, item := range items {
		record, ok := item.(map[string]any)
		if !ok {
			return nil, contract.Errorf(contract.ErrProviderRequest, "Weatherbit data[%d] is not an object.", index)
		}
		datetime := providers.ProviderStringOrEmpty(record["datetime"])
		if datetime == "" {
			datetime = providers.ProviderStringOrEmpty(record["timestamp_utc"])
		}
		if datetime == "" {
			return nil, contract.Errorf(contract.ErrProviderRequest, "Weatherbit data[%d] did not include datetime.", index)
		}
		normalized := make(map[string]any, len(record)+1)
		for name, value := range record {
			normalized[name] = value
		}
		normalized["datetime"] = datetime
		data = append(data, normalized)
	}

	return data, nil
}

func weatherbitMessage(object map[string]any) string {
	for _, name := range []string{"error", "message", "status_message"} {
		if message := providers.ProviderStringOrEmpty(object[name]); message != "" {
			return message
		}
	}

	return ""
}

func weatherbitResponseError(object map[string]any, status int) error {
	message := ""
	if object != nil {
		message = weatherbitMessage(object)
	}
	if status < 400 {
		status = http.StatusBadGateway
	}

	return providers.ProviderStatusError(status, message)
}
