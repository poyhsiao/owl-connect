package geo

import (
	"context"
	"net/http"
	"strconv"
	"strings"

	"app/services/contract"
	"app/services/providers"
)

const tripadvisorBaseURL = "https://api.content.tripadvisor.com/api/v1"

type tripadvisorExecutor struct {
	client  *http.Client
	baseURL string
}

func NewTripadvisorExecutor() *tripadvisorExecutor {
	return &tripadvisorExecutor{client: http.DefaultClient, baseURL: tripadvisorBaseURL}
}

func (e *tripadvisorExecutor) Execute(ctx context.Context, req contract.ExecuteRequest) (any, error) {
	input := req.Input
	if input == nil {
		input = map[string]any{}
	}
	spec := providers.RESTSpec{
		Label:   "Tripadvisor",
		BaseURL: e.baseURL,
		Auth:    providers.APIKeyQuery("key"),
		Headers: map[string]string{"accept": "application/json"},
		Message: func(payload any, status int) string {
			record, ok := payload.(map[string]any)
			if ok {
				for _, key := range []string{"message", "error"} {
					if text, ok := record[key].(string); ok && text != "" {
						return text
					}
				}
				if nested, ok := record["error"].(map[string]any); ok {
					for _, key := range []string{"message", "detail"} {
						if text, ok := nested[key].(string); ok && text != "" {
							return text
						}
					}
				}
				if errors, ok := record["errors"].([]any); ok {
					for _, item := range errors {
						if object, ok := item.(map[string]any); ok {
							for _, key := range []string{"detail", "message"} {
								if text, ok := object[key].(string); ok && text != "" {
									return text
								}
							}
						}
					}
				}
			}
			return "Tripadvisor request failed with HTTP " + strconv.Itoa(status)
		},
		StatusError: func(status int, message string) error {
			if status == http.StatusTooManyRequests {
				return providers.ProviderStatusError(http.StatusTooManyRequests, message)
			}
			if status == http.StatusBadRequest || status == http.StatusNotFound || status == http.StatusUnprocessableEntity {
				return contract.Errorf(contract.ErrInvalidInput, "%s", message)
			}
			return providers.ProviderStatusError(http.StatusBadGateway, message)
		},
		Validate: func(action string, input map[string]any) error {
			_, hasLat := input["latitude"]
			_, hasLon := input["longitude"]
			switch action {
			case "tripadvisor.search_locations":
				if _, err := providers.ProviderInputString(input, "searchQuery"); err != nil {
					return err
				}
				if hasLat != hasLon {
					return contract.Errorf(contract.ErrInvalidInput, "latitude and longitude must be provided together.")
				}
				if input["radius"] != nil && !(hasLat && hasLon) {
					return contract.Errorf(contract.ErrInvalidInput, "radius requires both latitude and longitude.")
				}
				if input["radiusUnit"] != nil && input["radius"] == nil {
					return contract.Errorf(contract.ErrInvalidInput, "radiusUnit requires radius.")
				}
			case "tripadvisor.search_nearby_locations":
				if !(hasLat && hasLon) {
					return contract.Errorf(contract.ErrInvalidInput, "latitude and longitude are required.")
				}
				if input["radiusUnit"] != nil && input["radius"] == nil {
					return contract.Errorf(contract.ErrInvalidInput, "radiusUnit requires radius.")
				}
			case "tripadvisor.get_location_details", "tripadvisor.get_location_photos":
				if _, err := providers.ProviderInputString(input, "locationId"); err != nil {
					return err
				}
			}
			return nil
		},
		Prepare: func(action string, input map[string]any) (map[string]any, error) {
			out := map[string]any{}
			for key, value := range input {
				out[key] = value
			}
			switch action {
			case "tripadvisor.search_locations", "tripadvisor.search_nearby_locations":
				lat := providers.ProviderQueryString(input["latitude"])
				lon := providers.ProviderQueryString(input["longitude"])
				if action == "tripadvisor.search_nearby_locations" || (lat != "" && lon != "") {
					out["latLong"] = lat + "," + lon
				}
				if radius := tripadvisorNumberString(input["radius"]); radius != "" {
					out["radius"] = radius
				} else {
					delete(out, "radius")
				}
			case "tripadvisor.get_location_photos":
				if sources, ok := input["sources"].([]any); ok {
					parts := make([]string, 0, len(sources))
					for _, item := range sources {
						if text, ok := item.(string); ok && strings.TrimSpace(text) != "" {
							parts = append(parts, strings.TrimSpace(text))
						}
					}
					if len(parts) > 0 {
						out["source"] = strings.Join(parts, ",")
					}
				}
				if limit := tripadvisorNumberString(input["limit"]); limit != "" {
					out["limit"] = limit
				}
				if offset := tripadvisorNumberString(input["offset"]); offset != "" {
					out["offset"] = offset
				}
			}
			return out, nil
		},
		Transform: func(action string, payload any, _ http.Header, _ map[string]any) (any, error) {
			record, ok := payload.(map[string]any)
			if !ok {
				return nil, contract.Errorf(contract.ErrProviderRequest, "Tripadvisor response must be an object.")
			}
			data, ok := record["data"].([]any)
			if !ok {
				return nil, contract.Errorf(contract.ErrProviderRequest, "Tripadvisor response missing data.")
			}
			for _, item := range data {
				if _, ok := item.(map[string]any); !ok {
					return nil, contract.Errorf(contract.ErrProviderRequest, "Tripadvisor data items must be objects.")
				}
			}
			switch action {
			case "tripadvisor.search_locations", "tripadvisor.search_nearby_locations":
				locations := make([]any, 0, len(data))
				for _, item := range data {
					locations = append(locations, tripadvisorLocationSummary(item.(map[string]any)))
				}
				return map[string]any{"locations": locations}, nil
			case "tripadvisor.get_location_details":
				return map[string]any{"location": tripadvisorLocationDetails(data)}, nil
			default:
				photos := make([]any, 0, len(data))
				for _, item := range data {
					photos = append(photos, tripadvisorPhoto(item.(map[string]any)))
				}
				out := map[string]any{"photos": photos}
				if paging, ok := record["paging"].(map[string]any); ok {
					out["paging"] = tripadvisorCompactMap(map[string]any{
						"next": paging["next"], "previous": paging["previous"],
						"results": paging["results"], "skipped": paging["skipped"],
						"totalResults": paging["total_results"],
					})
				}
				return out, nil
			}
		},
		Routes: map[string]providers.RESTRoute{
			"tripadvisor.search_locations": {
				Path: "/location/search",
				Query: []string{
					"searchQuery", "category", "phone", "address", "latLong",
					"radius", "radiusUnit", "language",
				},
			},
			"tripadvisor.search_nearby_locations": {
				Path: "/location/nearby_search",
				Query: []string{
					"latLong", "category", "phone", "address", "radius", "radiusUnit", "language",
				},
			},
			"tripadvisor.get_location_details": {
				Path: "/location/{locationId}/details", PathParams: map[string]string{"locationId": "locationId"},
				Query: []string{"language", "currency"},
			},
			"tripadvisor.get_location_photos": {
				Path: "/location/{locationId}/photos", PathParams: map[string]string{"locationId": "locationId"},
				Query: []string{"language", "limit", "offset", "source"},
			},
		},
	}
	return providers.ExecuteREST(ctx, e.client, spec, req)
}

func tripadvisorNumberString(value any) string {
	switch number := value.(type) {
	case int:
		return strconv.Itoa(number)
	case float64:
		return strconv.FormatFloat(number, 'f', -1, 64)
	case string:
		return strings.TrimSpace(number)
	default:
		return ""
	}
}

func tripadvisorCompactMap(values map[string]any) map[string]any {
	out := map[string]any{}
	for key, value := range values {
		if value != nil {
			out[key] = value
		}
	}
	return out
}

func tripadvisorLocationSummary(record map[string]any) map[string]any {
	id := providers.ProviderQueryString(record["location_id"])
	name, _ := record["name"].(string)
	out := map[string]any{"locationId": id, "name": name}
	if distance, ok := record["distance"].(string); ok {
		out["distance"] = distance
	}
	if bearing, ok := record["bearing"].(string); ok {
		out["bearing"] = bearing
	}
	if address, ok := record["address_obj"].(map[string]any); ok {
		out["addressObj"] = tripadvisorAddress(address)
	}
	return out
}

func tripadvisorLocationDetails(data []any) map[string]any {
	if len(data) == 0 {
		return map[string]any{}
	}
	record, _ := data[0].(map[string]any)
	if record == nil {
		return map[string]any{}
	}
	out := map[string]any{"locationId": providers.ProviderQueryString(record["location_id"])}
	for inputKey, outputKey := range map[string]string{
		"name": "name", "description": "description", "web_url": "webUrl",
		"website": "website", "phone": "phone", "email": "email",
		"rating": "rating", "num_reviews": "numReviews",
		"latitude": "latitude", "longitude": "longitude", "timezone": "timezone",
	} {
		if value, ok := record[inputKey]; ok && value != nil {
			out[outputKey] = value
		}
	}
	if address, ok := record["address_obj"].(map[string]any); ok {
		out["addressObj"] = tripadvisorAddress(address)
	}
	return out
}

func tripadvisorAddress(record map[string]any) map[string]any {
	return tripadvisorCompactMap(map[string]any{
		"street1": record["street1"], "street2": record["street2"], "city": record["city"],
		"state": record["state"], "country": record["country"],
		"postalCode": record["postalcode"], "addressString": record["address_string"],
	})
}

func tripadvisorPhoto(record map[string]any) map[string]any {
	images, _ := record["images"].(map[string]any)
	variants := map[string]any{}
	for key, value := range images {
		if object, ok := value.(map[string]any); ok {
			variants[key] = tripadvisorCompactMap(map[string]any{
				"url": object["url"], "width": object["width"], "height": object["height"],
			})
		}
	}
	out := map[string]any{"images": variants}
	if id, ok := providers.ProviderInteger(record["id"]); ok {
		out["id"] = id
	}
	for inputKey, outputKey := range map[string]string{
		"album": "album", "caption": "caption", "published_date": "publishedDate",
	} {
		if value, ok := record[inputKey]; ok && value != nil {
			out[outputKey] = value
		}
	}
	if blessed, ok := record["is_blessed"].(bool); ok {
		out["isBlessed"] = blessed
	}
	return out
}
