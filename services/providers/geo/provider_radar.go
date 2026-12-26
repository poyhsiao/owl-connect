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

const radarDefaultBaseURL = "https://api.radar.io"

type radarExecutor struct {
	client  *http.Client
	baseURL string
}

func NewRadarExecutor() *radarExecutor {
	return &radarExecutor{client: http.DefaultClient, baseURL: radarDefaultBaseURL}
}

var (
	radarLayers    = []string{"place", "address", "postalCode", "locality", "county", "state", "country", "coarse", "fine"}
	radarLanguages = []string{"ar", "de", "en", "es", "fr", "ja", "ko", "pt", "ru", "zh"}
)

type radarRoute struct {
	path     string
	query    []string
	required []string
}

var radarRoutes = map[string]radarRoute{
	"radar.forward_geocode": {path: "/v1/geocode/forward", query: []string{"query", "layers", "country", "lang"}, required: []string{"query"}},
	"radar.reverse_geocode": {path: "/v1/geocode/reverse", query: []string{"coordinates", "layers"}, required: []string{"latitude", "longitude"}},
	"radar.ip_geocode":      {path: "/v1/geocode/ip"},
	"radar.autocomplete":    {path: "/v1/search/autocomplete", query: []string{"query", "near", "layers", "limit", "countryCode"}, required: []string{"query"}},
	"radar.search_places":   {path: "/v1/search/places", query: []string{"near", "chains", "categories", "radius", "limit"}, required: []string{"latitude", "longitude"}},
}

func (e *radarExecutor) Execute(ctx context.Context, req contract.ExecuteRequest) (any, error) {
	route, ok := radarRoutes[req.ActionID]
	if !ok {
		return nil, contract.Errorf(contract.ErrActionNotFound, "Action %s is not supported.", req.ActionID)
	}
	auth, secret, err := providers.ResolveAPIKeySecret(req.Credentials, "Radar", providers.APIKeyHeader("Authorization", ""))
	if err != nil {
		return nil, err
	}
	input := req.Input
	if input == nil {
		input = map[string]any{}
	}
	for _, name := range route.required {
		if name == "latitude" || name == "longitude" {
			continue
		}
		if _, err := providers.ProviderInputString(input, name); err != nil {
			return nil, err
		}
	}
	if req.ActionID == "radar.search_places" {
		chains, err := radarCommaList(input, "chains")
		if err != nil {
			return nil, err
		}
		categories, err := radarCommaList(input, "categories")
		if err != nil {
			return nil, err
		}
		if chains == "" && categories == "" {
			return nil, contract.Errorf(contract.ErrInvalidInput, "chains or categories is required.")
		}
	}
	if req.ActionID == "radar.reverse_geocode" || req.ActionID == "radar.search_places" {
		if _, err := radarCoordinates(input, true); err != nil {
			return nil, err
		}
	}
	query := url.Values{}
	for _, key := range route.query {
		value, err := radarQueryValue(key, input)
		if err != nil {
			return nil, err
		}
		if value != "" {
			query.Set(key, value)
		}
	}
	target := strings.TrimRight(e.baseURL, "/") + route.path
	if len(query) > 0 {
		target += "?" + query.Encode()
	}
	raw, status, err := providers.DoProviderCall(ctx, e.client, providers.ProviderCall{
		Method:  http.MethodGet,
		URL:     target,
		Headers: map[string]string{"Authorization": auth.HeaderValue},
	})
	if err != nil {
		return nil, providers.ProviderRedactError(err, secret)
	}
	if status < 200 || status >= 300 {
		return nil, radarStatusError(raw, status, secret)
	}
	if status == http.StatusNoContent || len(strings.TrimSpace(string(raw))) == 0 {
		return map[string]any{}, nil
	}
	payload, err := providers.ProviderJSONObject(raw, "Radar")
	if err != nil {
		return nil, providers.ProviderRedactError(contract.Errorf(contract.ErrProviderRequest, "Radar returned invalid JSON."), secret)
	}
	return payload, nil
}

func radarStatusError(raw []byte, status int, secret string) error {
	var envelope map[string]any
	if json.Unmarshal(raw, &envelope) == nil {
		if meta, ok := envelope["meta"].(map[string]any); ok {
			if message, ok := meta["message"].(string); ok && message != "" {
				if rewritten, err := json.Marshal(map[string]any{"message": message}); err == nil {
					raw = rewritten
				}
			}
		}
	}

	return providers.ProviderUpstreamError(raw, status, secret, "Radar")
}

func radarQueryValue(key string, input map[string]any) (string, error) {
	switch key {
	case "query":
		return providers.ProviderOptionalString(input, key), nil
	case "lang":
		lang := providers.ProviderOptionalString(input, key)
		if lang != "" && !radarAllowed(lang, radarLanguages) {
			return "", contract.Errorf(contract.ErrInvalidInput, "lang must be one of %s.", strings.Join(radarLanguages, ", "))
		}
		return lang, nil
	case "layers":
		values, err := radarCommaList(input, key)
		if err != nil {
			return "", err
		}
		if values != "" {
			for _, layer := range strings.Split(values, ",") {
				if !radarAllowed(layer, radarLayers) {
					return "", contract.Errorf(contract.ErrInvalidInput, "layers contains unsupported value %q.", layer)
				}
			}
		}
		return values, nil
	case "country", "countryCode", "chains", "categories":
		return radarCommaList(input, key)
	case "coordinates", "near":
		return radarCoordinates(input, key == "coordinates")
	case "limit", "radius":
		value, ok, err := providers.ProviderOptionalInt(input, key)
		if err != nil {
			return "", err
		}
		if !ok {
			return "", nil
		}
		if key == "radius" && (value < 1 || value > 10000) {
			return "", contract.Errorf(contract.ErrInvalidInput, "radius must be between 1 and 10000.")
		}
		if key == "limit" && (value < 1 || value > 100) {
			return "", contract.Errorf(contract.ErrInvalidInput, "limit must be between 1 and 100.")
		}
		return strconv.Itoa(value), nil
	default:
		return "", nil
	}
}

func radarCoordinates(input map[string]any, required bool) (string, error) {
	lat, hasLat, err := providers.ProviderOptionalNumber(input, "latitude")
	if err != nil {
		return "", err
	}
	lon, hasLon, err := providers.ProviderOptionalNumber(input, "longitude")
	if err != nil {
		return "", err
	}
	if !hasLat && !hasLon && !required {
		return "", nil
	}
	if !hasLat || lat < -90 || lat > 90 {
		return "", contract.Errorf(contract.ErrInvalidInput, "latitude must be a number between -90 and 90.")
	}
	if !hasLon || lon < -180 || lon > 180 {
		return "", contract.Errorf(contract.ErrInvalidInput, "longitude must be a number between -180 and 180.")
	}
	return strconv.FormatFloat(lat, 'f', -1, 64) + "," + strconv.FormatFloat(lon, 'f', -1, 64), nil
}

func radarAllowed(value string, allowed []string) bool {
	for _, candidate := range allowed {
		if candidate == value {
			return true
		}
	}
	return false
}

func radarCommaList(input map[string]any, name string) (string, error) {
	values, ok, err := providers.ProviderOptionalStrings(input, name)
	if err != nil {
		return "", err
	}
	if !ok || len(values) == 0 {
		return "", nil
	}
	return strings.Join(values, ","), nil
}
