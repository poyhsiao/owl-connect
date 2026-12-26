package geo

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"strings"

	"app/services/contract"
	"app/services/providers"
)

const foursquareDefaultBaseURL = "https://api.foursquare.com"

type foursquareExecutor struct {
	client  *http.Client
	baseURL string
}

func NewFoursquareExecutor() *foursquareExecutor {
	return &foursquareExecutor{client: http.DefaultClient, baseURL: foursquareDefaultBaseURL}
}

func (e *foursquareExecutor) Execute(ctx context.Context, req contract.ExecuteRequest) (any, error) {
	spec := providers.RESTSpec{
		Label:   "Foursquare",
		BaseURL: e.baseURL,
		Auth:    providers.APIKeyHeader("Authorization", "fsq3 "),
		Routes: map[string]providers.RESTRoute{
			"foursquare.search_places":     {Path: "/v3/places/search"},
			"foursquare.get_nearby_places": {Path: "/v3/places/nearby"},
			"foursquare.get_place": {
				Path:       "/v3/places/{fsqId}",
				PathParams: map[string]string{"fsqId": "fsqId"},
			},
			"foursquare.get_place_photos": {
				Path:       "/v3/places/{fsqId}/photos",
				PathParams: map[string]string{"fsqId": "fsqId"},
			},
			"foursquare.get_place_tips": {
				Path:       "/v3/places/{fsqId}/tips",
				PathParams: map[string]string{"fsqId": "fsqId"},
			},
		},
		Validate: func(action string, input map[string]any) error {
			switch action {
			case "foursquare.search_places":
				hasLat, hasLon := input["latitude"] != nil, input["longitude"] != nil
				if hasLat != hasLon {
					return contract.Errorf(contract.ErrInvalidInput, "latitude and longitude must be provided together.")
				}
				if providers.ProviderOptionalString(input, "query") == "" &&
					providers.ProviderOptionalString(input, "near") == "" && !hasLat {
					return contract.Errorf(contract.ErrInvalidInput, "query, near, or latitude/longitude is required.")
				}
				if openNow, _, _ := providers.ProviderOptionalBool(input, "openNow"); openNow && providers.ProviderOptionalString(input, "openAt") != "" {
					return contract.Errorf(contract.ErrInvalidInput, "openNow and openAt cannot be used together.")
				}
				minPrice, hasMin, err := providers.ProviderOptionalNumber(input, "minPrice")
				if err != nil {
					return err
				}
				maxPrice, hasMax, err := providers.ProviderOptionalNumber(input, "maxPrice")
				if err != nil {
					return err
				}
				if hasMin && hasMax && minPrice > maxPrice {
					return contract.Errorf(contract.ErrInvalidInput, "minPrice must be less than or equal to maxPrice.")
				}
			case "foursquare.get_nearby_places":
				if input["latitude"] == nil || input["longitude"] == nil {
					return contract.Errorf(contract.ErrInvalidInput, "latitude and longitude are required.")
				}
			case "foursquare.get_place", "foursquare.get_place_photos", "foursquare.get_place_tips":
				if providers.ProviderOptionalString(input, "fsqId") == "" {
					return contract.Errorf(contract.ErrInvalidInput, "fsqId is required.")
				}
			}
			return nil
		},
		ExtraQuery: func(action string, input map[string]any) map[string]string {
			query := map[string]string{}
			switch action {
			case "foursquare.search_places":
				foursquareQuery(query, "near", input["near"])
				foursquareQuery(query, "query", input["query"])
				foursquareQuery(query, "fields", foursquareFields(input["fields"], []string{"fsq_id", "name"}))
				foursquareQuery(query, "radius", input["radius"])
				foursquareQuery(query, "limit", input["limit"])
				foursquareQuery(query, "ll", foursquareLatLng(input))
				foursquareQuery(query, "open_now", input["openNow"])
				foursquareQuery(query, "open_at", input["openAt"])
				foursquareQuery(query, "min_price", input["minPrice"])
				foursquareQuery(query, "max_price", input["maxPrice"])
				foursquareQuery(query, "exclude_all_chains", input["excludeAllChains"])
			case "foursquare.get_nearby_places":
				foursquareQuery(query, "ll", foursquareLatLng(input))
				foursquareQuery(query, "hacc", input["hacc"])
				foursquareQuery(query, "altitude", input["altitude"])
				foursquareQuery(query, "limit", input["limit"])
				foursquareQuery(query, "fields", foursquareFields(input["fields"], []string{"fsq_id", "name"}))
			case "foursquare.get_place":
				foursquareQuery(query, "fields", foursquareFields(input["fields"], []string{"fsq_id", "name"}))
			case "foursquare.get_place_photos":
				foursquareQuery(query, "sort", input["sort"])
				foursquareQuery(query, "classifications", foursquareArray(input["classifications"]))
				foursquareQuery(query, "limit", input["limit"])
			case "foursquare.get_place_tips":
				foursquareQuery(query, "sort", input["sort"])
				foursquareQuery(query, "limit", input["limit"])
				foursquareQuery(query, "fields", foursquareArray(input["fields"]))
			}
			return query
		},
		Message:     foursquareErrorMessage,
		StatusError: foursquareStatusError,
		Transform: func(action string, payload any, _ http.Header, _ map[string]any) (any, error) {
			switch action {
			case "foursquare.search_places":
				record, ok := payload.(map[string]any)
				if !ok {
					return nil, contract.Errorf(contract.ErrProviderRequest, "Foursquare search response must be an object.")
				}
				return map[string]any{
					"context": record["context"],
					"results": foursquareObjectArray(record["results"]),
				}, nil
			case "foursquare.get_nearby_places":
				record, ok := payload.(map[string]any)
				if !ok {
					return nil, contract.Errorf(contract.ErrProviderRequest, "Foursquare nearby response must be an object.")
				}
				return map[string]any{"results": foursquareObjectArray(record["results"])}, nil
			case "foursquare.get_place":
				record, ok := payload.(map[string]any)
				if !ok {
					return nil, contract.Errorf(contract.ErrProviderRequest, "Foursquare place response must be an object.")
				}
				return record, nil
			case "foursquare.get_place_photos":
				return map[string]any{"photos": foursquareObjectArray(payload)}, nil
			case "foursquare.get_place_tips":
				record, ok := payload.(map[string]any)
				if !ok {
					return nil, contract.Errorf(contract.ErrProviderRequest, "Foursquare tips response must be an object.")
				}
				return map[string]any{"tips": foursquareObjectArray(record["results"])}, nil
			default:
				return payload, nil
			}
		},
	}

	return providers.ExecuteREST(ctx, e.client, spec, req)
}

func foursquareQuery(query map[string]string, key string, value any) {
	if text := providers.ProviderStringValue(value); text != "" {
		query[key] = text
	}
}

func foursquareArray(value any) string {
	items, ok := value.([]any)
	if !ok || len(items) == 0 {
		return ""
	}
	parts := make([]string, 0, len(items))
	for _, item := range items {
		parts = append(parts, providers.ProviderStringValue(item))
	}
	return strings.Join(parts, ",")
}

func foursquareFields(value any, required []string) string {
	fields := foursquareArray(value)
	present := map[string]bool{}
	for _, field := range strings.Split(fields, ",") {
		present[field] = true
	}
	if fields == "" && len(required) == 0 {
		return ""
	}
	parts := make([]string, 0)
	if fields != "" {
		parts = append(parts, fields)
	}
	for _, field := range required {
		if !present[field] {
			parts = append(parts, field)
		}
	}
	return strings.Join(parts, ",")
}

func foursquareLatLng(input map[string]any) string {
	lat, okLat, _ := providers.ProviderOptionalNumber(input, "latitude")
	lon, okLon, _ := providers.ProviderOptionalNumber(input, "longitude")
	if !okLat || !okLon {
		return ""
	}
	return fmt.Sprintf("%s,%s", providers.ProviderStringValue(lat), providers.ProviderStringValue(lon))
}

func foursquareObjectArray(value any) []any {
	items, ok := value.([]any)
	if !ok {
		return []any{}
	}
	out := make([]any, 0, len(items))
	for _, item := range items {
		if _, ok := item.(map[string]any); ok {
			out = append(out, item)
		}
	}
	return out
}

func foursquareErrorMessage(payload any, status int) string {
	record, ok := payload.(map[string]any)
	if !ok {
		return ""
	}
	for _, key := range []string{"message", "error"} {
		if value, ok := record[key].(string); ok && value != "" {
			return value
		}
	}
	encoded, _ := json.Marshal(payload)
	if len(encoded) > 0 && string(encoded) != "{}" {
		return string(encoded)
	}
	return fmt.Sprintf("Foursquare request failed with HTTP %d", status)
}

func foursquareStatusError(status int, message string) error {
	if status == http.StatusTooManyRequests {
		return &contract.RuntimeError{Code: "rate_limited", Status: http.StatusTooManyRequests, Message: message}
	}
	if status == http.StatusBadRequest || status == http.StatusUnprocessableEntity || status == http.StatusNotFound {
		return contract.Errorf(contract.ErrInvalidInput, "%s", message)
	}
	return providers.ProviderStatusError(http.StatusBadGateway, message)
}
