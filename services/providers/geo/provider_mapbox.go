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

const mapboxBaseURL = "https://api.mapbox.com"

type mapboxExecutor struct {
	client  *http.Client
	baseURL string
}

func NewMapboxExecutor() *mapboxExecutor {
	return &mapboxExecutor{client: http.DefaultClient, baseURL: mapboxBaseURL}
}

func (e *mapboxExecutor) Execute(ctx context.Context, req contract.ExecuteRequest) (any, error) {
	auth, secret, err := providers.ResolveAPIKeySecret(req.Credentials, "Mapbox", providers.APIKeyQuery("access_token"))
	if err != nil {
		return nil, err
	}

	call := providers.ProviderCall{Method: http.MethodGet}
	query := url.Values{"access_token": {auth.QueryValue}}
	switch req.ActionID {
	case "mapbox.forward_geocode":
		if err := mapboxAssertBBox(req.Input["bbox"]); err != nil {
			return nil, err
		}
		call.URL = e.baseURL + "/search/geocode/v6/forward"
		mapboxSetQuery(query, req.Input, map[string]string{
			"q": "q", "autocomplete": "autocomplete", "limit": "limit", "language": "language",
			"country": "country", "types": "types", "bbox": "bbox",
		})
		if proximity := mapboxCoordinateString(req.Input["proximity"]); proximity != "" {
			query.Set("proximity", proximity)
		}
	case "mapbox.reverse_geocode":
		call.URL = e.baseURL + "/search/geocode/v6/reverse"
		mapboxSetQuery(query, req.Input, map[string]string{
			"longitude": "longitude", "latitude": "latitude", "limit": "limit",
			"language": "language", "types": "types", "worldview": "worldview",
		})
	case "mapbox.batch_geocode":
		items, ok := req.Input["queries"].([]any)
		if !ok || len(items) == 0 {
			return nil, contract.Errorf(contract.ErrInvalidInput, "queries must be a non-empty array.")
		}
		queries := make([]any, 0, len(items))
		for i, item := range items {
			record, ok := item.(map[string]any)
			if !ok {
				return nil, contract.Errorf(contract.ErrInvalidInput, "queries[%d] must be an object.", i)
			}
			mode, err := providers.ProviderInputString(record, "mode")
			if err != nil {
				return nil, contract.Errorf(contract.ErrInvalidInput, "queries[%d].mode must be forward or reverse.", i)
			}
			switch mode {
			case "forward":
				queries = append(queries, providers.ProviderCompactMap(providers.ProviderPickMap(record, "q", "limit")))
			case "reverse":
				queries = append(queries, providers.ProviderCompactMap(providers.ProviderPickMap(record, "longitude", "latitude", "limit")))
			default:
				return nil, contract.Errorf(contract.ErrInvalidInput, "queries[%d].mode must be forward or reverse.", i)
			}
		}
		call.Method, call.URL, call.Body = http.MethodPost, e.baseURL+"/search/geocode/v6/batch", queries
	case "mapbox.get_directions", "mapbox.get_matrix":
		profile, err := providers.ProviderInputString(req.Input, "profile")
		if err != nil {
			return nil, err
		}
		coordinates, err := mapboxCoordinatesPath(req.Input["coordinates"])
		if err != nil {
			return nil, err
		}
		if req.ActionID == "mapbox.get_directions" {
			call.URL = e.baseURL + "/directions/v5/" + providers.JSEncode(profile) + "/" + coordinates
			mapboxSetQuery(query, req.Input, map[string]string{
				"alternatives": "alternatives", "annotations": "annotations",
				"continue_straight": "continue_straight", "exclude": "exclude", "geometries": "geometries",
				"language": "language", "overview": "overview", "roundabout_exits": "roundabout_exits",
				"steps": "steps", "voice_instructions": "voice_instructions",
				"banner_instructions": "banner_instructions", "avoid_maneuver_radius": "avoid_maneuver_radius",
				"depart_at": "depart_at", "arrive_by": "arrive_by", "waypoints": "waypoints",
			})
		} else {
			call.URL = e.baseURL + "/directions-matrix/v1/" + providers.JSEncode(profile) + "/" + coordinates
			mapboxSetQuery(query, req.Input, map[string]string{
				"annotations": "annotations", "approaches": "approaches", "bearings": "bearings",
				"fallback_speed": "fallback_speed", "sources": "sources", "destinations": "destinations",
			})
		}
	default:
		return nil, contract.Errorf(contract.ErrActionNotFound, "Action %s is not supported.", req.ActionID)
	}
	call.URL += "?" + query.Encode()

	raw, _, err := providers.ProviderRESTCall(ctx, e.client, call, "Mapbox", secret, true)
	if err != nil {
		// The access token travels in the query string, so echoed URLs must be scrubbed.
		return nil, providers.ProviderRedactError(err, secret)
	}

	return providers.ProviderJSONValue(raw)
}

func mapboxSetQuery(query url.Values, input map[string]any, mapping map[string]string) {
	for inputKey, queryKey := range mapping {
		value, exists := input[inputKey]
		if !exists || value == nil {
			continue
		}
		if items, ok := value.([]any); ok {
			separator := ","
			if inputKey == "waypoints" || inputKey == "approaches" || inputKey == "bearings" ||
				inputKey == "sources" || inputKey == "destinations" {
				separator = ";"
			}
			parts := make([]string, 0, len(items))
			for _, item := range items {
				parts = append(parts, providers.ProviderQueryString(item))
			}
			if len(parts) > 0 {
				query.Set(queryKey, strings.Join(parts, separator))
			}
			continue
		}
		query.Set(queryKey, providers.ProviderQueryString(value))
	}
}

func mapboxCoordinateString(value any) string {
	items, ok := value.([]any)
	if !ok || len(items) != 2 {
		return ""
	}
	longitude, okLon := mapboxNumber(items[0], -180, 180)
	latitude, okLat := mapboxNumber(items[1], -90, 90)
	if !okLon || !okLat {
		return ""
	}

	return mapboxFormatNumber(longitude) + "," + mapboxFormatNumber(latitude)
}

func mapboxCoordinatesPath(value any) (string, error) {
	items, ok := value.([]any)
	if !ok || len(items) == 0 {
		return "", contract.Errorf(contract.ErrInvalidInput, "coordinates are required.")
	}
	parts := make([]string, 0, len(items))
	for _, item := range items {
		pair, ok := item.([]any)
		if !ok || len(pair) != 2 {
			return "", contract.Errorf(contract.ErrInvalidInput, "coordinates must be [longitude, latitude] pairs.")
		}
		longitude, okLon := mapboxNumber(pair[0], -180, 180)
		latitude, okLat := mapboxNumber(pair[1], -90, 90)
		if !okLon || !okLat {
			return "", contract.Errorf(contract.ErrInvalidInput, "coordinates must be valid [longitude, latitude] pairs.")
		}
		parts = append(parts, mapboxFormatNumber(longitude)+","+mapboxFormatNumber(latitude))
	}

	return strings.Join(parts, ";"), nil
}

func mapboxAssertBBox(value any) error {
	if value == nil {
		return nil
	}
	items, ok := value.([]any)
	if !ok || len(items) != 4 {
		return contract.Errorf(contract.ErrInvalidInput, "bbox must be [minLon, minLat, maxLon, maxLat].")
	}
	values := make([]float64, 4)
	for i, item := range items {
		min, max := -180.0, 180.0
		if i%2 == 1 {
			min, max = -90.0, 90.0
		}
		number, ok := mapboxNumber(item, min, max)
		if !ok {
			return contract.Errorf(contract.ErrInvalidInput, "bbox values are outside valid longitude or latitude ranges.")
		}
		values[i] = number
	}
	if values[0] > values[2] || values[1] > values[3] {
		return contract.Errorf(contract.ErrInvalidInput, "The bounding box minimums must be less than or equal to the maximums.")
	}

	return nil
}

func mapboxNumber(value any, min, max float64) (float64, bool) {
	switch typed := value.(type) {
	case int:
		return mapboxNumber(float64(typed), min, max)
	case float64:
		if typed >= min && typed <= max {
			return typed, true
		}
	}

	return 0, false
}

func mapboxFormatNumber(value float64) string {
	return strconv.FormatFloat(value, 'f', -1, 64)
}
