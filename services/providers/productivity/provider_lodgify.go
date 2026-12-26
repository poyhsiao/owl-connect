package productivity

import (
	"context"
	"net/http"
	"net/url"
	"strconv"
	"strings"

	"app/services/contract"
	"app/services/providers"
)

const lodgifyDefaultBaseURL = "https://api.lodgify.com"

// lodgifyExecutor implements the Lodgify property, availability, quote and booking actions.
type lodgifyExecutor struct {
	client  *http.Client
	baseURL string
}

func NewLodgifyExecutor() *lodgifyExecutor {
	return &lodgifyExecutor{client: http.DefaultClient, baseURL: lodgifyDefaultBaseURL}
}

func (e *lodgifyExecutor) Execute(ctx context.Context, req contract.ExecuteRequest) (any, error) {
	auth, secret, err := providers.ResolveAPIKeySecret(req.Credentials, "Lodgify", providers.APIKeyHeader("X-ApiKey", ""))
	if err != nil {
		return nil, err
	}

	path, query, err := lodgifyRequestSpec(req.ActionID, req.Input)
	if err != nil {
		return nil, err
	}
	target := e.baseURL + path
	if len(query) > 0 {
		target += "?" + query.Encode()
	}
	raw, status, err := providers.DoProviderCall(ctx, e.client, providers.ProviderCall{
		Method:  http.MethodGet,
		URL:     target,
		Headers: map[string]string{auth.HeaderName: auth.HeaderValue},
	})
	if err != nil {
		return nil, providers.ProviderRedactError(err, secret)
	}
	if status < 200 || status >= 300 {
		return nil, providers.ProviderRedactError(providers.ProviderStatusError(status, lodgifyErrorMessage(raw, status)), secret)
	}

	return lodgifyShapeResponse(req.ActionID, raw)
}

func lodgifyRequestSpec(action string, input map[string]any) (string, url.Values, error) {
	query := url.Values{}
	switch action {
	case "lodgify.list_properties":
		if err := lodgifyOptionalPositiveInt(input, "page", query, "page"); err != nil {
			return "", nil, err
		}
		if err := lodgifyOptionalPositiveInt(input, "size", query, "size"); err != nil {
			return "", nil, err
		}
		if value, present := input["includeCount"]; present {
			flag, ok := value.(bool)
			if !ok {
				return "", nil, contract.Errorf(contract.ErrInvalidInput, "includeCount must be a boolean.")
			}
			query.Set("includeCount", strconv.FormatBool(flag))
		}
		return "/v2/properties", query, nil
	case "lodgify.get_property", "lodgify.list_property_rooms":
		id, err := lodgifyPositiveInt(input, "propertyId")
		if err != nil {
			return "", nil, err
		}
		if action == "lodgify.list_property_rooms" {
			return "/v2/properties/" + strconv.Itoa(id) + "/rooms", query, nil
		}
		return "/v2/properties/" + strconv.Itoa(id), query, nil
	case "lodgify.get_property_availability":
		id, err := lodgifyPositiveInt(input, "propertyId")
		if err != nil {
			return "", nil, err
		}
		from, err := lodgifyDate(input, "from")
		if err != nil {
			return "", nil, err
		}
		to, err := lodgifyDate(input, "to")
		if err != nil {
			return "", nil, err
		}
		query.Set("from", from)
		query.Set("to", to)
		return "/v2/availability/" + strconv.Itoa(id), query, nil
	case "lodgify.get_quote":
		id, err := lodgifyPositiveInt(input, "propertyId")
		if err != nil {
			return "", nil, err
		}
		from, err := lodgifyDate(input, "from")
		if err != nil {
			return "", nil, err
		}
		to, err := lodgifyDate(input, "to")
		if err != nil {
			return "", nil, err
		}
		roomTypeID, err := lodgifyPositiveInt(input, "roomTypeId")
		if err != nil {
			return "", nil, err
		}
		adults, err := lodgifyPositiveInt(input, "adults")
		if err != nil {
			return "", nil, err
		}
		query.Set("from", from)
		query.Set("to", to)
		query.Set("roomTypes[0].Id", strconv.Itoa(roomTypeID))
		query.Set("guest_breakdown[adults]", strconv.Itoa(adults))
		return "/v2/quote/" + strconv.Itoa(id), query, nil
	case "lodgify.list_bookings":
		if err := lodgifyOptionalPositiveInt(input, "page", query, "page"); err != nil {
			return "", nil, err
		}
		if err := lodgifyOptionalPositiveInt(input, "size", query, "size"); err != nil {
			return "", nil, err
		}
		if value, present := input["stayFilter"]; present {
			filter, ok := value.(string)
			if !ok {
				return "", nil, contract.Errorf(contract.ErrInvalidInput, "stayFilter must be Upcoming, Current, Historic, or All.")
			}
			switch filter {
			case "Upcoming", "Current", "Historic", "All":
				query.Set("stayFilter", filter)
			default:
				return "", nil, contract.Errorf(contract.ErrInvalidInput, "stayFilter must be Upcoming, Current, Historic, or All.")
			}
		}
		return "/v2/reservations/bookings", query, nil
	case "lodgify.get_booking":
		id, err := lodgifyPositiveInt(input, "bookingId")
		if err != nil {
			return "", nil, err
		}
		return "/v2/reservations/bookings/" + strconv.Itoa(id), query, nil
	default:
		return "", nil, contract.Errorf(contract.ErrActionNotFound, "Action %s is not supported.", action)
	}
}

func lodgifyPositiveInt(input map[string]any, name string) (int, error) {
	value, ok, err := providers.ProviderOptionalInt(input, name)
	if err != nil || !ok || value <= 0 {
		return 0, contract.Errorf(contract.ErrInvalidInput, "%s must be a positive integer.", name)
	}

	return value, nil
}

func lodgifyOptionalPositiveInt(input map[string]any, name string, query url.Values, key string) error {
	if _, present := input[name]; !present {
		return nil
	}
	value, err := lodgifyPositiveInt(input, name)
	if err != nil {
		return err
	}
	query.Set(key, strconv.Itoa(value))

	return nil
}

func lodgifyDate(input map[string]any, name string) (string, error) {
	text, err := providers.ProviderInputString(input, name)
	if err != nil {
		return "", contract.Errorf(contract.ErrInvalidInput, "%s must be a date string.", name)
	}

	return text, nil
}

func lodgifyShapeResponse(action string, raw []byte) (any, error) {
	value, err := providers.ProviderJSONValue(raw)
	if err != nil {
		return nil, err
	}
	switch action {
	case "lodgify.list_properties", "lodgify.list_bookings":
		body, err := providers.ProviderJSONObject(raw, "Lodgify")
		if err != nil {
			return nil, err
		}
		items, _ := body["items"].([]any)
		normalized := make([]any, 0, len(items))
		for _, item := range items {
			record, ok := item.(map[string]any)
			if !ok {
				continue
			}
			if action == "lodgify.list_properties" {
				normalized = append(normalized, lodgifyNormalize("id", "name", record))
			} else {
				normalized = append(normalized, lodgifyNormalize("id", "status", record))
			}
		}
		out := map[string]any{"raw": body}
		if action == "lodgify.list_properties" {
			out["properties"] = normalized
		} else {
			out["bookings"] = normalized
		}
		if count, ok := body["count"].(float64); ok && count == float64(int(count)) {
			out["count"] = int(count)
		} else {
			out["count"] = nil
		}
		return out, nil
	case "lodgify.get_property", "lodgify.get_booking":
		body, err := providers.ProviderJSONObject(raw, "Lodgify")
		if err != nil {
			return nil, err
		}
		if action == "lodgify.get_property" {
			return map[string]any{"property": lodgifyNormalize("id", "name", body), "raw": body}, nil
		}
		return map[string]any{"booking": lodgifyNormalize("id", "status", body), "raw": body}, nil
	case "lodgify.list_property_rooms":
		items, ok := value.([]any)
		if !ok {
			return nil, contract.Errorf(contract.ErrProviderRequest, "Lodgify returned an invalid array payload.")
		}
		rooms := make([]any, 0, len(items))
		for _, item := range items {
			record, ok := item.(map[string]any)
			if !ok {
				return nil, contract.Errorf(contract.ErrProviderRequest, "Lodgify returned an invalid array item.")
			}
			rooms = append(rooms, lodgifyNormalize("id", "name", record))
		}
		return map[string]any{"rooms": rooms, "raw": items}, nil
	case "lodgify.get_property_availability":
		items, ok := value.([]any)
		if !ok {
			return nil, contract.Errorf(contract.ErrProviderRequest, "Lodgify returned an invalid array payload.")
		}
		periods := make([]any, 0, len(items))
		for _, item := range items {
			record, ok := item.(map[string]any)
			if !ok {
				return nil, contract.Errorf(contract.ErrProviderRequest, "Lodgify returned an invalid array item.")
			}
			roomTypeID := lodgifyNullableField(record, "room_type_id", "roomTypeId")
			start := providers.ProviderNullableString(record["start"])
			end := providers.ProviderNullableString(record["end"])
			var available any
			if number, ok := record["available"].(float64); ok {
				available = number
			}
			periods = append(periods, map[string]any{
				"roomTypeId": roomTypeID, "start": start, "end": end, "available": available, "raw": record,
			})
		}
		return map[string]any{"availability": periods, "raw": items}, nil
	default:
		body, err := providers.ProviderJSONObject(raw, "Lodgify")
		if err != nil {
			return nil, err
		}
		quote := map[string]any{
			"totalIncludingVat": lodgifyNullableField(body, "total_including_vat", "totalIncludingVat"),
			"currencyCode":      providers.ProviderNullableString(lodgifyNullableField(body, "currency_code", "currencyCode")),
			"raw":               body,
		}
		return map[string]any{"quote": quote, "raw": body}, nil
	}
}

func lodgifyNormalize(idKey, textKey string, record map[string]any) map[string]any {
	return map[string]any{
		"id":    lodgifyNullableField(record, idKey, idKey),
		textKey: providers.ProviderNullableString(record[textKey]),
		"raw":   record,
	}
}

func lodgifyNullableField(record map[string]any, keys ...string) any {
	for _, key := range keys {
		if value, ok := record[key]; ok {
			return value
		}
	}
	return nil
}

func lodgifyErrorMessage(raw []byte, status int) string {
	object, err := providers.ProviderJSONObject(raw, "Lodgify")
	if err != nil {
		return strings.TrimSpace(string(raw))
	}
	for _, key := range []string{"message", "error", "title", "detail"} {
		if text := providers.ProviderStringOrEmpty(object[key]); text != "" {
			return text
		}
	}
	if nested, ok := object["error"].(map[string]any); ok {
		return providers.ProviderStringOrEmpty(nested["message"])
	}

	return http.StatusText(status)
}
