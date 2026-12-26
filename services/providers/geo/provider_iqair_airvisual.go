package geo

import (
	"context"
	"net/http"
	"net/url"
	"strconv"
	"strings"

	"app/services/contract"
	"app/services/providers"
)

const iqairAirvisualDefaultBaseURL = "https://api.airvisual.com/v2"

type iqairAirvisualExecutor struct {
	client  *http.Client
	baseURL string
}

func NewIQAirAirvisualExecutor() *iqairAirvisualExecutor {
	return &iqairAirvisualExecutor{client: http.DefaultClient, baseURL: iqairAirvisualDefaultBaseURL}
}

func (e *iqairAirvisualExecutor) Execute(ctx context.Context, req contract.ExecuteRequest) (any, error) {
	apiKey, err := providers.ParseAPIKeyCredential(req.Credentials, "IQAir AirVisual")
	if err != nil {
		return nil, err
	}

	query := url.Values{"key": {apiKey}}
	action := strings.TrimPrefix(req.ActionID, "iqair_airvisual.")
	path := ""
	switch action {
	case "list_supported_countries":
		path = "/countries"
	case "list_supported_states":
		country, err := providers.ProviderInputString(req.Input, "country")
		if err != nil {
			return nil, err
		}
		path = "/states"
		query.Set("country", country)
	case "list_supported_cities":
		country, err := providers.ProviderInputString(req.Input, "country")
		if err != nil {
			return nil, err
		}
		state, err := providers.ProviderInputString(req.Input, "state")
		if err != nil {
			return nil, err
		}
		path = "/cities"
		query.Set("country", country)
		query.Set("state", state)
	case "get_city_data":
		country, err := providers.ProviderInputString(req.Input, "country")
		if err != nil {
			return nil, err
		}
		state, err := providers.ProviderInputString(req.Input, "state")
		if err != nil {
			return nil, err
		}
		city, err := providers.ProviderInputString(req.Input, "city")
		if err != nil {
			return nil, err
		}
		path = "/city"
		query.Set("country", country)
		query.Set("state", state)
		query.Set("city", city)
	case "get_nearest_city":
		lat, hasLat, err := providers.ProviderOptionalNumber(req.Input, "latitude")
		if err != nil {
			return nil, err
		}
		lon, hasLon, err := providers.ProviderOptionalNumber(req.Input, "longitude")
		if err != nil {
			return nil, err
		}
		if hasLat != hasLon {
			return nil, contract.Errorf(contract.ErrInvalidInput, "Provide both latitude and longitude, or omit both.")
		}
		path = "/nearest_city"
		if hasLat {
			query.Set("lat", strconv.FormatFloat(lat, 'f', -1, 64))
			query.Set("lon", strconv.FormatFloat(lon, 'f', -1, 64))
		}
	default:
		return nil, contract.Errorf(contract.ErrActionNotFound, "Action %s is not supported.", req.ActionID)
	}

	requestURL := strings.TrimRight(e.baseURL, "/") + path + "?" + query.Encode()
	raw, status, err := providers.DoProviderCall(ctx, e.client, providers.ProviderCall{Method: http.MethodGet, URL: requestURL})
	if err != nil {
		return nil, providers.ProviderRedactError(err, apiKey)
	}
	object, err := providers.ProviderJSONObject(raw, "IQAir AirVisual")
	if err != nil {
		return nil, providers.ProviderRedactError(err, apiKey)
	}
	code := iqairAirvisualCode(object)
	if status < 200 || status >= 300 || providers.ProviderStringOrEmpty(object["status"]) != "success" {
		if code == "" {
			code = http.StatusText(status)
		}
		return nil, providers.ProviderRedactError(iqairAirvisualStatusError(status, code), apiKey)
	}
	data, ok := object["data"]
	if !ok {
		return nil, contract.Errorf(contract.ErrProviderRequest, "IQAir AirVisual response did not include data.")
	}
	switch action {
	case "list_supported_countries", "list_supported_states", "list_supported_cities":
		field := map[string]string{
			"list_supported_countries": "country",
			"list_supported_states":    "state",
			"list_supported_cities":    "city",
		}[action]
		list, ok := data.([]any)
		if !ok {
			return nil, contract.Errorf(contract.ErrProviderRequest, "IQAir AirVisual response did not include an array.")
		}
		items := make([]any, 0, len(list))
		for _, item := range list {
			record, ok := item.(map[string]any)
			if !ok {
				return nil, contract.Errorf(contract.ErrProviderRequest, "IQAir AirVisual response included an invalid item.")
			}
			value, ok := record[field].(string)
			if !ok || value == "" {
				return nil, contract.Errorf(contract.ErrProviderRequest, "IQAir AirVisual response missing %s.", field)
			}
			items = append(items, map[string]any{field: value})
		}
		return map[string]any{
			map[string]string{
				"list_supported_countries": "countries",
				"list_supported_states":    "states",
				"list_supported_cities":    "cities",
			}[action]: items,
			"count": len(items),
		}, nil
	default:
		record, ok := data.(map[string]any)
		if !ok {
			return nil, contract.Errorf(contract.ErrProviderRequest, "IQAir AirVisual response did not include an object.")
		}
		for _, field := range []string{"city", "state", "country"} {
			value, ok := record[field].(string)
			if !ok || value == "" {
				return nil, contract.Errorf(contract.ErrProviderRequest, "IQAir AirVisual response missing %s.", field)
			}
		}
		return map[string]any{"data": record}, nil
	}
}

func iqairAirvisualCode(object map[string]any) string {
	if data, ok := object["data"].(map[string]any); ok {
		if message := providers.ProviderStringOrEmpty(data["message"]); message != "" {
			return message
		}
	}
	if message := providers.ProviderStringOrEmpty(object["message"]); message != "" {
		return message
	}
	if message := providers.ProviderStringOrEmpty(object["error"]); message != "" {
		return message
	}
	if status := providers.ProviderStringOrEmpty(object["status"]); status != "" && status != "fail" {
		return status
	}
	return ""
}

func iqairAirvisualStatusError(status int, code string) error {
	if status < 400 {
		status = http.StatusBadGateway
	}
	message := "IQAir AirVisual API returned " + code
	switch code {
	case "call_limit_reached", "too_many_requests":
		return &contract.RuntimeError{Code: "rate_limited", Status: http.StatusTooManyRequests, Message: message}
	case "incorrect_api_key", "api_key_expired":
		return providers.ProviderStatusError(http.StatusUnauthorized, message)
	case "ip_location_failed", "no_nearest_station":
		return providers.ProviderStatusError(http.StatusBadRequest, message)
	case "feature_not_available":
		return providers.ProviderStatusError(http.StatusForbidden, message)
	default:
		return providers.ProviderStatusError(status, message)
	}
}
