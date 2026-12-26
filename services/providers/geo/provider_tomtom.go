package geo

import (
	"context"
	"fmt"
	"net/http"
	"strings"

	"app/services/contract"
	"app/services/providers"
)

const tomtomBaseURL = "https://api.tomtom.com"

type tomtomExecutor struct {
	client  *http.Client
	baseURL string
}

func NewTomtomExecutor() *tomtomExecutor {
	return &tomtomExecutor{client: http.DefaultClient, baseURL: tomtomBaseURL}
}

func (e *tomtomExecutor) Execute(ctx context.Context, req contract.ExecuteRequest) (any, error) {
	spec := providers.RESTSpec{
		Label:   "TomTom",
		BaseURL: e.baseURL,
		Auth:    providers.APIKeyQuery("key"),
		Headers: map[string]string{"accept": "application/json"},
		Message: func(payload any, status int) string {
			record, ok := payload.(map[string]any)
			if ok {
				if detail, ok := record["detailedError"].(map[string]any); ok {
					if message, ok := detail["message"].(string); ok && message != "" {
						return message
					}
				}
				for _, key := range []string{"errorDescription", "error", "message"} {
					if message, ok := record[key].(string); ok && message != "" {
						return message
					}
				}
			}
			return "TomTom request failed with HTTP " + http.StatusText(status)
		},
		StatusError: func(status int, message string) error {
			if status == http.StatusBadRequest {
				return contract.Errorf(contract.ErrInvalidInput, "%s", message)
			}
			if status == http.StatusTooManyRequests {
				return providers.ProviderStatusError(http.StatusTooManyRequests, message)
			}
			return providers.ProviderStatusError(status, message)
		},
		Validate: func(action string, input map[string]any) error {
			if action == "tomtom.reverse_geocode" {
				if _, ok := input["lat"]; !ok {
					return contract.Errorf(contract.ErrInvalidInput, "lat and lon are required.")
				}
				if _, ok := input["lon"]; !ok {
					return contract.Errorf(contract.ErrInvalidInput, "lat and lon are required.")
				}
				return nil
			}
			if action == "tomtom.fuzzy_search" || action == "tomtom.autocomplete" || action == "tomtom.geocode" {
				if _, err := providers.ProviderInputString(input, "query"); err != nil {
					return err
				}
			}
			_, hasLat := input["lat"]
			_, hasLon := input["lon"]
			if hasLat != hasLon {
				return contract.Errorf(contract.ErrInvalidInput, "lat and lon must be provided together.")
			}
			return nil
		},
		Prepare: func(_ string, input map[string]any) (map[string]any, error) {
			out := map[string]any{}
			for key, value := range input {
				out[key] = value
			}
			for _, key := range []string{"countrySet", "resultSet", "entityTypeSet", "brandSet", "categorySet"} {
				if items, ok := input[key].([]any); ok && len(items) > 0 {
					out[key] = tomtomJoinValues(items)
				} else {
					delete(out, key)
				}
			}
			return out, nil
		},
		ResolvePath: func(action, path string, input map[string]any) (string, error) {
			if action == "tomtom.reverse_geocode" {
				lat, _, err := providers.ProviderOptionalNumber(input, "lat")
				if err != nil {
					return "", contract.Errorf(contract.ErrInvalidInput, "lat and lon must be numbers.")
				}
				lon, _, err := providers.ProviderOptionalNumber(input, "lon")
				if err != nil {
					return "", contract.Errorf(contract.ErrInvalidInput, "lat and lon must be numbers.")
				}
				return fmt.Sprintf("/search/2/reverseGeocode/%s,%s.json", fmt.Sprint(lat), fmt.Sprint(lon)), nil
			}
			if !strings.Contains(path, "__QUERY__") {
				return path, nil
			}
			query, err := providers.ProviderInputString(input, "query")
			if err != nil {
				return "", err
			}
			return strings.ReplaceAll(path, "__QUERY__", providers.JSEncode(query)), nil
		},
		Routes: map[string]providers.RESTRoute{
			"tomtom.fuzzy_search": {
				Path: "/search/2/search/__QUERY__.json",
				Query: []string{
					"limit", "ofs", "countrySet", "lat", "lon", "radius", "language",
					"categorySet", "brandSet", "entityTypeSet", "view",
				},
			},
			"tomtom.autocomplete": {
				Path: "/search/2/autocomplete/__QUERY__.json",
				Query: []string{
					"language", "limit", "lat", "lon", "radius", "countrySet", "resultSet",
				},
			},
			"tomtom.nearby_search": {
				Path: "/search/2/nearbySearch/.json",
				Query: []string{
					"lat", "lon", "radius", "limit", "ofs", "countrySet", "language",
					"categorySet", "brandSet", "view",
				},
			},
			"tomtom.geocode": {
				Path: "/search/2/geocode/__QUERY__.json",
				Query: []string{
					"limit", "ofs", "lat", "lon", "radius", "countrySet", "language",
					"view", "entityTypeSet",
				},
			},
			"tomtom.reverse_geocode": {
				Path:  "/search/2/reverseGeocode/__POSITION__.json",
				Query: []string{"radius", "entityType", "language", "returnMatchType", "view"},
			},
		},
	}

	return providers.ExecuteREST(ctx, e.client, spec, req)
}

func tomtomJoinValues(items []any) string {
	parts := make([]string, 0, len(items))
	for _, item := range items {
		parts = append(parts, providers.ProviderQueryString(item))
	}
	return strings.Join(parts, ",")
}
