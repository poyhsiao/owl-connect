package geo

import (
	"context"
	"encoding/json"
	"net/http"
	"net/url"
	"strconv"
	"strings"

	"app/services/contract"
	"app/services/providers"
)

const aerisweatherAPIBaseURL = "https://data.api.xweather.com"

type aerisweatherCredential struct {
	ClientID string `json:"clientId"`
}

// aerisweatherExecutor implements the Xweather place, observation and
// forecast actions.
type aerisweatherExecutor struct {
	client  *http.Client
	baseURL string
}

func NewAerisweatherExecutor() *aerisweatherExecutor {
	return &aerisweatherExecutor{client: http.DefaultClient, baseURL: aerisweatherAPIBaseURL}
}

func (e *aerisweatherExecutor) Execute(ctx context.Context, req contract.ExecuteRequest) (any, error) {
	auth, err := providers.ResolveAPIKey(req.Credentials, "Xweather", providers.APIKeyQuery("client_secret"))
	if err != nil {
		return nil, err
	}
	credential, err := readAerisweatherCredential(req.Credentials)
	if err != nil {
		return nil, err
	}

	switch req.ActionID {
	case "aerisweather.get_place":
		location, err := providers.ProviderInputString(req.Input, "location")
		if err != nil {
			return nil, err
		}
		query := url.Values{}
		query.Set("client_id", credential.ClientID)
		if fields := aerisweatherFields(req.Input); fields != "" {
			query.Set("fields", fields)
		}
		payload, err := e.request(ctx, "/places/"+providers.JSEncode(location), query, auth)
		if err != nil {
			return nil, err
		}
		response, err := aerisweatherResponseObject(payload, "Xweather place response")
		if err != nil {
			return nil, err
		}

		return map[string]any{"place": aerisweatherPlace(response), "raw": payload}, nil
	case "aerisweather.get_observation":
		location, err := providers.ProviderInputString(req.Input, "location")
		if err != nil {
			return nil, err
		}
		query := url.Values{}
		query.Set("client_id", credential.ClientID)
		if fields := aerisweatherFields(req.Input); fields != "" {
			query.Set("fields", fields)
		}
		payload, err := e.request(ctx, "/observations/"+providers.JSEncode(location), query, auth)
		if err != nil {
			return nil, err
		}
		response, err := aerisweatherResponseObject(payload, "Xweather observation response")
		if err != nil {
			return nil, err
		}

		return map[string]any{"observation": aerisweatherObservation(response), "raw": payload}, nil
	case "aerisweather.get_forecast":
		location, err := providers.ProviderInputString(req.Input, "location")
		if err != nil {
			return nil, err
		}
		query := url.Values{}
		query.Set("client_id", credential.ClientID)
		if filter := strings.TrimSpace(providers.ProviderOptionalString(req.Input, "filter")); filter != "" {
			query.Set("filter", filter)
		}
		if limit, ok, err := providers.ProviderOptionalInt(req.Input, "limit"); err != nil {
			return nil, err
		} else if ok {
			query.Set("limit", strconv.Itoa(limit))
		}
		if periodLimit, ok, err := providers.ProviderOptionalInt(req.Input, "periodLimit"); err != nil {
			return nil, err
		} else if ok {
			query.Set("plimit", strconv.Itoa(periodLimit))
		}
		if fields := aerisweatherFields(req.Input); fields != "" {
			query.Set("fields", fields)
		}
		payload, err := e.request(ctx, "/forecasts/"+providers.JSEncode(location), query, auth)
		if err != nil {
			return nil, err
		}
		forecasts, err := aerisweatherResponseArray(payload, "Xweather forecast response")
		if err != nil {
			return nil, err
		}
		normalized := make([]any, 0, len(forecasts))
		for _, forecast := range forecasts {
			normalized = append(normalized, aerisweatherForecast(forecast))
		}

		return map[string]any{"forecasts": normalized, "raw": payload}, nil
	default:
		return nil, contract.Errorf(contract.ErrActionNotFound, "Action %s is not supported.", req.ActionID)
	}
}

func readAerisweatherCredential(credentials string) (aerisweatherCredential, error) {
	var credential aerisweatherCredential
	if err := json.Unmarshal([]byte(credentials), &credential); err != nil {
		return aerisweatherCredential{}, contract.Errorf(contract.ErrCredentialInvalid, "The Xweather Connection credential must be a JSON object.")
	}
	credential.ClientID = strings.TrimSpace(credential.ClientID)
	if credential.ClientID == "" {
		return aerisweatherCredential{}, contract.Errorf(contract.ErrCredentialInvalid, "The Xweather Connection credential needs a clientId.")
	}

	return credential, nil
}

func (e *aerisweatherExecutor) request(ctx context.Context, path string, query url.Values, auth providers.APIKeyAuth) (map[string]any, error) {
	query.Set("client_secret", auth.QueryValue)
	raw, status, err := providers.DoProviderCall(ctx, e.client, providers.ProviderCall{
		Method: http.MethodGet,
		URL:    strings.TrimRight(e.baseURL, "/") + path + "?" + query.Encode(),
	})
	if err != nil {
		return nil, providers.ProviderRedactError(providers.ProviderRedactError(err, auth.QueryValue), query.Get("client_id"))
	}

	payload, err := providers.ProviderJSONValue(raw)
	if err != nil {
		return nil, providers.ProviderRedactError(err, auth.QueryValue)
	}
	record, ok := payload.(map[string]any)
	if !ok {
		if status < 200 || status >= 300 {
			return nil, providers.ProviderStatusError(status, "Xweather request failed.")
		}
		return nil, contract.Errorf(contract.ErrProviderRequest, "Xweather returned a non-object JSON response.")
	}
	if success, ok := record["success"].(bool); ok && !success {
		effectiveStatus := status
		if effectiveStatus < http.StatusBadRequest {
			effectiveStatus = http.StatusBadGateway
		}
		return nil, providers.ProviderStatusError(effectiveStatus, providers.ProviderRedactKey(aerisweatherErrorMessage(record, status), auth.QueryValue))
	}
	if status < 200 || status >= 300 {
		return nil, providers.ProviderStatusError(status, providers.ProviderRedactKey(aerisweatherErrorMessage(record, status), auth.QueryValue))
	}

	return record, nil
}

func aerisweatherErrorMessage(payload map[string]any, status int) string {
	if object, ok := payload["error"].(map[string]any); ok {
		for _, name := range []string{"description", "message"} {
			if text, ok := object[name].(string); ok && strings.TrimSpace(text) != "" {
				return text
			}
		}
	}
	if text, ok := payload["message"].(string); ok && strings.TrimSpace(text) != "" {
		return text
	}

	return "Xweather request failed with status " + strconv.Itoa(status)
}

func aerisweatherFields(input map[string]any) string {
	items, ok := input["fields"].([]any)
	if !ok {
		return ""
	}
	fields := make([]string, 0, len(items))
	for _, item := range items {
		if text, ok := item.(string); ok {
			if trimmed := strings.TrimSpace(text); trimmed != "" {
				fields = append(fields, trimmed)
			}
		}
	}

	return strings.Join(fields, ",")
}

func aerisweatherResponseObject(payload map[string]any, label string) (map[string]any, error) {
	response, ok := payload["response"].(map[string]any)
	if !ok {
		return nil, contract.Errorf(contract.ErrProviderRequest, "%s did not include an object response.", label)
	}

	return response, nil
}

func aerisweatherResponseArray(payload map[string]any, label string) ([]map[string]any, error) {
	items, ok := payload["response"].([]any)
	if !ok {
		return nil, contract.Errorf(contract.ErrProviderRequest, "%s did not include an array response.", label)
	}
	records := make([]map[string]any, 0, len(items))
	for _, item := range items {
		record, ok := item.(map[string]any)
		if !ok {
			return nil, contract.Errorf(contract.ErrProviderRequest, "%s included a non-object item.", label)
		}
		records = append(records, record)
	}

	return records, nil
}

func aerisweatherPlace(value map[string]any) map[string]any {
	return map[string]any{
		"loc":     aerisweatherObject(value["loc"]),
		"place":   aerisweatherObject(value["place"]),
		"profile": aerisweatherObject(value["profile"]),
		"raw":     value,
	}
}

func aerisweatherObservation(value map[string]any) map[string]any {
	return map[string]any{
		"id":          aerisweatherNullableString(value["id"]),
		"dataSource":  aerisweatherNullableString(value["dataSource"]),
		"loc":         aerisweatherObject(value["loc"]),
		"place":       aerisweatherObject(value["place"]),
		"profile":     aerisweatherObject(value["profile"]),
		"observation": aerisweatherObject(value["ob"]),
		"raw":         value,
	}
}

func aerisweatherForecast(value map[string]any) map[string]any {
	periods := []any{}
	if items, ok := value["periods"].([]any); ok {
		for _, item := range items {
			periods = append(periods, aerisweatherObject(item))
		}
	}

	return map[string]any{
		"loc":      aerisweatherObject(value["loc"]),
		"interval": aerisweatherNullableString(value["interval"]),
		"place":    aerisweatherObject(value["place"]),
		"periods":  periods,
		"raw":      value,
	}
}

func aerisweatherObject(value any) map[string]any {
	if record, ok := value.(map[string]any); ok {
		return record
	}

	return map[string]any{}
}

func aerisweatherNullableString(value any) any {
	if text, ok := value.(string); ok && strings.TrimSpace(text) != "" {
		return strings.TrimSpace(text)
	}

	return nil
}
