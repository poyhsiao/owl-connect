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

const geoapifyBaseURL = "https://api.geoapify.com"

type geoapifyExecutor struct {
	client  *http.Client
	baseURL string
}

func NewGeoapifyExecutor() *geoapifyExecutor {
	return &geoapifyExecutor{client: http.DefaultClient, baseURL: geoapifyBaseURL}
}

func (e *geoapifyExecutor) Execute(ctx context.Context, req contract.ExecuteRequest) (any, error) {
	auth, err := providers.ResolveAPIKey(req.Credentials, "Geoapify", providers.APIKeyQuery("apiKey"))
	if err != nil {
		return nil, err
	}
	query := url.Values{}
	query.Set(auth.QueryName, auth.QueryValue)
	var method, path string
	var body any
	switch req.ActionID {
	case "geoapify.forward_geocode", "geoapify.address_autocomplete":
		method, path = http.MethodGet, "/v1/geocode/search"
		if req.ActionID == "geoapify.address_autocomplete" {
			path = "/v1/geocode/autocomplete"
		}
		geoapifySetStrings(query, req.Input, "text", "lang", "type", "filter", "bias", "format")
		if v, ok, err := providers.ProviderOptionalInt(req.Input, "limit"); err != nil {
			return nil, err
		} else if ok {
			query.Set("limit", strconv.Itoa(v))
		}
	case "geoapify.reverse_geocode":
		method, path = http.MethodGet, "/v1/geocode/reverse"
		for _, key := range []string{"lat", "lon", "limit"} {
			if v, ok, err := providers.ProviderOptionalNumber(req.Input, key); err != nil {
				return nil, err
			} else if ok {
				query.Set(key, strconv.FormatFloat(v, 'f', -1, 64))
			}
		}
		geoapifySetStrings(query, req.Input, "lang", "type", "filter", "bias", "format")
	case "geoapify.get_route":
		method, path = http.MethodGet, "/v1/routing"
		waypoints, err := geoapifyWaypoints(req.Input["waypoints"])
		if err != nil {
			return nil, err
		}
		query.Set("waypoints", waypoints)
		geoapifySetStrings(query, req.Input, "mode", "type", "units", "lang", "details", "traffic", "avoid", "format")
		if v, ok, err := providers.ProviderOptionalNumber(req.Input, "max_speed"); err != nil {
			return nil, err
		} else if ok {
			query.Set("max_speed", strconv.FormatFloat(v, 'f', -1, 64))
		}
	case "geoapify.get_route_matrix":
		method, path = http.MethodPost, "/v1/routematrix"
		body = geoapifyCompact(map[string]any{
			"mode":      req.Input["mode"],
			"type":      req.Input["type"],
			"units":     req.Input["units"],
			"traffic":   req.Input["traffic"],
			"max_speed": req.Input["max_speed"],
			"sources":   req.Input["sources"],
			"targets":   req.Input["targets"],
			"avoid":     req.Input["avoid"],
		})
	default:
		return nil, contract.Errorf(contract.ErrActionNotFound, "Action %q is not supported by geoapify.", req.ActionID)
	}
	headers := map[string]string{"accept": "application/json"}
	call := providers.ProviderCall{Method: method, URL: e.baseURL + path + "?" + query.Encode(), Headers: headers, Body: body}
	raw, status, err := providers.DoProviderCall(ctx, e.client, call)
	if err != nil {
		return nil, providers.ProviderRedactError(err, auth.QueryValue)
	}
	payload, decodeErr := providers.ProviderJSONValue(raw)
	if decodeErr != nil {
		return nil, providers.ProviderRedactError(decodeErr, auth.QueryValue)
	}
	if status < 200 || status >= 300 {
		return nil, providers.ProviderRedactError(geoapifyError(status, payload), auth.QueryValue)
	}
	return payload, nil
}

func geoapifySetStrings(query url.Values, input map[string]any, keys ...string) {
	for _, key := range keys {
		if value := providers.ProviderOptionalString(input, key); value != "" {
			query.Set(key, value)
		}
	}
}

func geoapifyWaypoints(value any) (string, error) {
	items, ok := value.([]any)
	if !ok || len(items) == 0 {
		return "", contract.Errorf(contract.ErrInvalidInput, "waypoints must be an array of coordinate pairs.")
	}
	parts := make([]string, 0, len(items))
	for _, item := range items {
		pair, ok := item.([]any)
		if !ok || len(pair) != 2 {
			return "", contract.Errorf(contract.ErrInvalidInput, "waypoints entries must be coordinate pairs.")
		}
		lon, ok1 := pair[0].(float64)
		lat, ok2 := pair[1].(float64)
		if !ok1 || !ok2 {
			return "", contract.Errorf(contract.ErrInvalidInput, "waypoints entries must contain numbers.")
		}
		parts = append(parts, "lonlat:"+strconv.FormatFloat(lon, 'f', -1, 64)+","+strconv.FormatFloat(lat, 'f', -1, 64))
	}
	return strings.Join(parts, "|"), nil
}

func geoapifyCompact(fields map[string]any) map[string]any {
	out := make(map[string]any, len(fields))
	for key, value := range fields {
		if value == nil || value == "" {
			continue
		}
		out[key] = value
	}
	return out
}

func geoapifyError(status int, payload any) error {
	object, _ := payload.(map[string]any)
	message, _ := object["message"].(string)
	if message == "" {
		message, _ = object["error"].(string)
	}
	if message == "" {
		message = "Geoapify request failed"
	}
	if status == http.StatusTooManyRequests {
		return &contract.RuntimeError{Code: "rate_limited", Status: http.StatusTooManyRequests, Message: message}
	}
	return providers.ProviderStatusError(status, message)
}
