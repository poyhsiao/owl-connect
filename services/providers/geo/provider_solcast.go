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

const solcastAPIBaseURL = "https://api.solcast.com.au"

type solcastExecutor struct {
	client  *http.Client
	baseURL string
}

func NewSolcastExecutor() *solcastExecutor {
	return &solcastExecutor{client: http.DefaultClient, baseURL: solcastAPIBaseURL}
}

func (e *solcastExecutor) Execute(ctx context.Context, req contract.ExecuteRequest) (any, error) {
	_, secret, err := providers.ResolveAPIKeySecret(req.Credentials, "Solcast", providers.APIKeyHeader("Authorization", "Bearer "))
	if err != nil {
		return nil, err
	}
	input := req.Input
	if input == nil {
		input = map[string]any{}
	}
	var path string
	query := url.Values{}
	query.Set("format", "json")

	switch strings.TrimPrefix(req.ActionID, "solcast.") {
	case "get_radiation_and_weather_forecast":
		path = "/data/forecast/radiation_and_weather"
		if err := solcastSetLatLong(query, input); err != nil {
			return nil, err
		}
		solcastSetQuery(query, input, "hours", "period", "output_parameters")
	case "get_radiation_and_weather_live_estimated_actuals":
		path = "/data/live/radiation_and_weather"
		if err := solcastSetLatLong(query, input); err != nil {
			return nil, err
		}
		solcastSetQuery(query, input, "hours", "period", "output_parameters")
	case "get_radiation_and_weather_historic":
		path = "/data/historic/radiation_and_weather"
		if input["end"] == nil && input["duration"] == nil {
			return nil, contract.Errorf(contract.ErrInvalidInput, "Either end or duration is required.")
		}
		if err := solcastSetLatLong(query, input); err != nil {
			return nil, err
		}
		start, err := providers.ProviderInputString(input, "start")
		if err != nil {
			return nil, err
		}
		query.Set("start", start)
		solcastSetQuery(query, input, "end", "duration", "period", "output_parameters")
		if value, exists := input["time_zone"]; exists && value != nil {
			if offset, ok := value.(float64); ok {
				if offset < -13 || offset > 13 || offset*4 != float64(int(offset*4)) {
					return nil, contract.Errorf(contract.ErrInvalidInput, "time_zone must use 0.25 hour increments from -13 to 13")
				}
				query.Set("time_zone", strconv.FormatFloat(offset, 'f', -1, 64))
			} else if text, ok := value.(string); ok && strings.TrimSpace(text) != "" {
				query.Set("time_zone", text)
			}
		}
	default:
		return nil, contract.Errorf(contract.ErrActionNotFound, "Action %s is not supported.", req.ActionID)
	}

	target := strings.TrimRight(e.baseURL, "/") + path + "?" + query.Encode()
	raw, status, err := providers.DoProviderCall(ctx, e.client, providers.ProviderCall{
		Method:  http.MethodGet,
		URL:     target,
		Headers: map[string]string{"Authorization": "Bearer " + secret},
	})
	if err != nil {
		return nil, providers.ProviderRedactError(err, secret)
	}
	payload, parseErr := providers.ProviderJSONValue(raw)
	if status < 200 || status >= 300 {
		message := solcastErrorMessage(payload)
		if message == "" {
			message = "Solcast request failed with HTTP " + strconv.Itoa(status)
		}
		return nil, providers.ProviderRedactError(providers.ProviderStatusError(status, message), secret)
	}
	if parseErr != nil {
		return nil, providers.ProviderRedactError(parseErr, secret)
	}
	if payload == nil {
		return map[string]any{"records": []any{}, "message": "Solcast accepted the request but did not return any records."}, nil
	}
	record, ok := payload.(map[string]any)
	if !ok {
		return nil, contract.Errorf(contract.ErrProviderRequest, "Solcast returned a non-object JSON response")
	}
	var records []any
	if items, ok := record["forecasts"].([]any); ok {
		records = items
	} else if items, ok := record["estimated_actuals"].([]any); ok {
		records = items
	}
	if records == nil {
		if message := solcastErrorMessage(payload); message != "" {
			return map[string]any{"records": []any{}, "message": message}, nil
		}
		return nil, contract.Errorf(contract.ErrProviderRequest, "Solcast response did not include forecast or estimated actual records")
	}
	out := map[string]any{"records": records}
	if message := solcastErrorMessage(payload); message != "" {
		out["message"] = message
	}
	return out, nil
}

func solcastSetLatLong(query url.Values, input map[string]any) error {
	for _, name := range []string{"latitude", "longitude"} {
		value, ok, err := providers.ProviderOptionalNumber(input, name)
		if err != nil || !ok {
			return contract.Errorf(contract.ErrInvalidInput, "%s must be a number", name)
		}
		query.Set(name, strconv.FormatFloat(value, 'f', -1, 64))
	}
	return nil
}

func solcastSetQuery(query url.Values, input map[string]any, names ...string) {
	for _, name := range names {
		switch typed := input[name].(type) {
		case string:
			if strings.TrimSpace(typed) != "" {
				query.Set(name, typed)
			}
		case int, float64:
			query.Set(name, providers.ProviderStringValue(typed))
		}
	}
}

func solcastErrorMessage(payload any) string {
	record, ok := payload.(map[string]any)
	if !ok {
		return ""
	}
	if errors, ok := record["errors"].([]any); ok {
		for _, item := range errors {
			if text, ok := item.(string); ok && strings.TrimSpace(text) != "" {
				return strings.TrimSpace(text)
			}
			if entry, ok := item.(map[string]any); ok {
				if text, ok := entry["message"].(string); ok && strings.TrimSpace(text) != "" {
					return strings.TrimSpace(text)
				}
			}
		}
	}
	for _, key := range []string{"message", "response_message", "error"} {
		if text, ok := record[key].(string); ok && strings.TrimSpace(text) != "" {
			return strings.TrimSpace(text)
		}
	}
	return ""
}
