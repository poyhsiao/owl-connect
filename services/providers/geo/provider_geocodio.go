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

const geocodioBaseURL = "https://api.geocod.io"

type geocodioExecutor struct {
	client  *http.Client
	baseURL string
}

func NewGeocodioExecutor() *geocodioExecutor {
	return &geocodioExecutor{client: http.DefaultClient, baseURL: geocodioBaseURL}
}

func (e *geocodioExecutor) Execute(ctx context.Context, req contract.ExecuteRequest) (any, error) {
	auth, err := providers.ResolveAPIKey(req.Credentials, "Geocodio", providers.APIKeyQuery("api_key"))
	if err != nil {
		return nil, err
	}
	query := url.Values{}
	query.Set(auth.QueryName, auth.QueryValue)
	var method, path string
	var body any
	switch req.ActionID {
	case "geocodio.single_geocode":
		method, path = http.MethodGet, "/v1.12/geocode"
		found := false
		for _, key := range []string{"q", "street", "street2", "city", "state", "postal_code", "country", "county"} {
			if value := providers.ProviderOptionalString(req.Input, key); value != "" {
				query.Set(key, value)
				found = true
			}
		}
		if !found {
			return nil, contract.Errorf(contract.ErrInvalidInput, "q or at least one address component is required.")
		}
		geocodioOptionalQuery(query, req.Input, "fields", "format")
		if v, ok, err := providers.ProviderOptionalNumber(req.Input, "limit"); err != nil {
			return nil, err
		} else if ok {
			query.Set("limit", strconv.FormatFloat(v, 'f', -1, 64))
		}
	case "geocodio.geocode_batch":
		method, path = http.MethodPost, "/v1.12/geocode"
		addresses, ok := req.Input["addresses"].([]any)
		if !ok || len(addresses) == 0 {
			return nil, contract.Errorf(contract.ErrInvalidInput, "addresses must be an array.")
		}
		geocodioBatchQuery(query, req.Input)
		body = addresses
	case "geocodio.single_reverse_geocode":
		method, path = http.MethodGet, "/v1.12/reverse"
		lat, okLat, err := providers.ProviderOptionalNumber(req.Input, "lat")
		if err != nil {
			return nil, err
		}
		lng, okLng, err := providers.ProviderOptionalNumber(req.Input, "lng")
		if err != nil {
			return nil, err
		}
		if !okLat || !okLng {
			return nil, contract.Errorf(contract.ErrInvalidInput, "lat and lng are required.")
		}
		query.Set("q", strconv.FormatFloat(lat, 'f', -1, 64)+","+strconv.FormatFloat(lng, 'f', -1, 64))
		geocodioOptionalQuery(query, req.Input, "fields", "format")
		if v, ok, err := providers.ProviderOptionalNumber(req.Input, "limit"); err != nil {
			return nil, err
		} else if ok {
			query.Set("limit", strconv.FormatFloat(v, 'f', -1, 64))
		}
	case "geocodio.batch_reverse_geocode":
		method, path = http.MethodPost, "/v1.12/reverse"
		coordinates, ok := req.Input["coordinates"].([]any)
		if !ok || len(coordinates) == 0 {
			return nil, contract.Errorf(contract.ErrInvalidInput, "coordinates must be an array.")
		}
		geocodioBatchQuery(query, req.Input)
		body = coordinates
	default:
		return nil, contract.Errorf(contract.ErrActionNotFound, "Action %q is not supported by geocodio.", req.ActionID)
	}
	headers := map[string]string{"accept": "application/json"}
	if body != nil {
		headers["content-type"] = "application/json"
	}
	raw, status, err := providers.DoProviderCall(ctx, e.client, providers.ProviderCall{
		Method: method, URL: e.baseURL + path + "?" + query.Encode(), Headers: headers, Body: body,
	})
	if err != nil {
		return nil, providers.ProviderRedactError(err, auth.QueryValue)
	}
	payload, decodeErr := providers.ProviderJSONValue(raw)
	if decodeErr != nil {
		return nil, providers.ProviderRedactError(decodeErr, auth.QueryValue)
	}
	if status < 200 || status >= 300 {
		return nil, providers.ProviderRedactError(geocodioError(status, payload), auth.QueryValue)
	}
	return payload, nil
}

func geocodioOptionalQuery(query url.Values, input map[string]any, keys ...string) {
	for _, key := range keys {
		if value := providers.ProviderOptionalString(input, key); value != "" {
			query.Set(key, value)
		}
	}
}

func geocodioBatchQuery(query url.Values, input map[string]any) {
	geocodioOptionalQuery(query, input, "fields")
	if v, ok, err := providers.ProviderOptionalNumber(input, "limit"); err == nil && ok {
		query.Set("limit", strconv.FormatFloat(v, 'f', -1, 64))
	}
}

func geocodioError(status int, payload any) error {
	object, _ := payload.(map[string]any)
	message, _ := object["error"].(string)
	if message == "" {
		message, _ = object["message"].(string)
	}
	if message == "" {
		if text, ok := payload.(string); ok {
			message = strings.TrimSpace(text)
		}
	}
	if message == "" {
		message = "Geocodio request failed"
	}
	if status == http.StatusTooManyRequests {
		return &contract.RuntimeError{Code: "rate_limited", Status: http.StatusTooManyRequests, Message: message}
	}
	return providers.ProviderStatusError(status, message)
}
