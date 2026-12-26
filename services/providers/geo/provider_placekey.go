package geo

import (
	"context"
	"encoding/json"
	"net/http"
	"strings"

	"app/services/contract"
	"app/services/providers"
)

const placekeyDefaultBaseURL = "https://api.placekey.io"

type placekeyExecutor struct {
	client  *http.Client
	baseURL string
}

func NewPlacekeyExecutor() *placekeyExecutor {
	return &placekeyExecutor{client: http.DefaultClient, baseURL: placekeyDefaultBaseURL}
}

func (e *placekeyExecutor) Execute(ctx context.Context, req contract.ExecuteRequest) (any, error) {
	secret, err := providers.ProviderAPIKey(req.Credentials, "Placekey", true)
	if err != nil {
		return nil, err
	}
	if secret == "" {
		return nil, contract.Errorf(contract.ErrCredentialInvalid, "The Placekey Connection credential needs an apiKey.")
	}
	input := req.Input
	if input == nil {
		input = map[string]any{}
	}
	var path string
	var body map[string]any
	switch req.ActionID {
	case "placekey.get_placekey":
		path = "/v1/placekey"
		body = placekeySingleQuery(input, true)
		body["options"] = placekeyOptions(input, true)
	case "placekey.get_placekeys_bulk":
		path = "/v1/placekeys"
		queries, ok := input["queries"].([]any)
		if !ok || len(queries) == 0 {
			return nil, contract.Errorf(contract.ErrInvalidInput, "queries must be a non-empty array.")
		}
		items := make([]any, 0, len(queries))
		for _, item := range queries {
			record, ok := item.(map[string]any)
			if !ok {
				return nil, contract.Errorf(contract.ErrInvalidInput, "queries must contain objects.")
			}
			items = append(items, placekeySingleQuery(record, false))
		}
		body = map[string]any{"queries": items}
		if options := placekeyOptions(input, false); options != nil {
			body["options"] = options
		}
	case "placekey.get_placekey_from_address":
		path = "/v1/placekey"
		body = placekeyAddressQuery(input, true)
	case "placekey.get_geocode_from_address":
		path = "/v1/placekey"
		body = placekeyAddressQuery(input, false)
		body["options"] = map[string]any{"fields": []string{"geocode"}}
	default:
		return nil, contract.Errorf(contract.ErrActionNotFound, "Action %s is not supported.", req.ActionID)
	}
	encoded, err := json.Marshal(body)
	if err != nil {
		return nil, contract.Errorf(contract.ErrInvalidInput, "Placekey request body is invalid.")
	}
	raw, status, err := providers.DoProviderCall(ctx, e.client, providers.ProviderCall{
		Method:  http.MethodPost,
		URL:     providers.ProviderURL(strings.TrimRight(e.baseURL, "/"), path, nil),
		Headers: map[string]string{"accept": "application/json", "apikey": secret, "content-type": "application/json"},
		RawBody: string(encoded),
	})
	if err != nil {
		return nil, providers.ProviderRedactError(err, secret)
	}
	if status < 200 || status >= 300 {
		return nil, providers.ProviderUpstreamError(raw, status, secret, "Placekey")
	}
	payload, err := providers.ProviderJSONValue(raw)
	if err != nil {
		return nil, contract.Errorf(contract.ErrProviderRequest, "Placekey returned invalid JSON.")
	}
	parse := func(value any, label string) (map[string]any, error) {
		record, ok := value.(map[string]any)
		if !ok {
			return nil, contract.Errorf(contract.ErrProviderRequest, "Placekey %s response must be an object.", label)
		}
		queryID, ok := record["query_id"].(string)
		if !ok || queryID == "" {
			return nil, contract.Errorf(contract.ErrProviderRequest, "Placekey %s response is missing query_id.", label)
		}
		out := map[string]any{
			"query_id":           queryID,
			"placekey":           providers.ProviderNullableString(record["placekey"]),
			"error":              providers.ProviderNullableString(record["error"]),
			"address_placekey":   providers.ProviderNullableString(record["address_placekey"]),
			"building_placekey":  providers.ProviderNullableString(record["building_placekey"]),
			"confidence_score":   providers.ProviderNullableString(record["confidence_score"]),
			"normalized_address": providers.ProviderNullableObject(record["normalized_address"]),
			"upi":                providers.ProviderNullableString(record["upi"]),
			"parcel":             providers.ProviderNullableString(record["parcel"]),
			"geoid":              providers.ProviderNullableString(record["geoid"]),
			"gers":               providers.ProviderNullableString(record["gers"]),
		}
		if geocode, ok := record["geocode"].(map[string]any); ok {
			location, ok := geocode["location"].(map[string]any)
			if !ok || location["lat"] == nil || location["lng"] == nil {
				return nil, contract.Errorf(contract.ErrProviderRequest, "Placekey %s geocode.location is invalid.", label)
			}
			locationType, ok := geocode["location_type"].(string)
			if !ok || locationType == "" {
				return nil, contract.Errorf(contract.ErrProviderRequest, "Placekey %s geocode.location_type is missing.", label)
			}
			out["geocode"] = map[string]any{"location": location, "location_type": locationType}
		}
		return out, nil
	}
	switch req.ActionID {
	case "placekey.get_placekeys_bulk":
		items, ok := payload.([]any)
		if !ok {
			return nil, contract.Errorf(contract.ErrProviderRequest, "Placekey bulk lookup response is invalid.")
		}
		out := make([]any, 0, len(items))
		for _, item := range items {
			parsed, err := parse(item, "bulk lookup item")
			if err != nil {
				return nil, err
			}
			out = append(out, parsed)
		}
		return out, nil
	case "placekey.get_placekey_from_address":
		parsed, err := parse(payload, "address lookup")
		if err != nil {
			return nil, err
		}
		return map[string]any{
			"query_id": parsed["query_id"],
			"placekey": parsed["placekey"],
			"error":    parsed["error"],
		}, nil
	case "placekey.get_geocode_from_address":
		parsed, err := parse(payload, "geocode lookup")
		if err != nil {
			return nil, err
		}
		if parsed["placekey"] == nil || parsed["geocode"] == nil {
			return nil, contract.Errorf(contract.ErrProviderRequest, "Placekey geocode lookup response is missing placekey or geocode.")
		}
		return map[string]any{
			"query_id": parsed["query_id"],
			"placekey": parsed["placekey"],
			"geocode":  parsed["geocode"],
		}, nil
	default:
		return parse(payload, "single lookup")
	}
}

func placekeySingleQuery(input map[string]any, includeMetadata bool) map[string]any {
	out := map[string]any{}
	for _, field := range []string{"query_id", "street_address", "city", "region", "postal_code", "iso_country_code", "location_name"} {
		if value := providers.ProviderOptionalString(input, field); value != "" {
			out[field] = value
		}
	}
	for _, field := range []string{"latitude", "longitude"} {
		if value, ok, err := providers.ProviderOptionalNumber(input, field); err == nil && ok {
			out[field] = value
		}
	}
	if includeMetadata {
		if metadata, ok, err := providers.ProviderObject(input, "place_metadata"); err == nil && ok {
			out["place_metadata"] = metadata
		}
	}
	return out
}

func placekeyAddressQuery(input map[string]any, includeLocationName bool) map[string]any {
	out := map[string]any{}
	for _, field := range []string{"street_address", "city", "region", "postal_code", "iso_country_code"} {
		if value := providers.ProviderOptionalString(input, field); value != "" {
			out[field] = value
		}
	}
	if includeLocationName {
		if value := providers.ProviderOptionalString(input, "location_name"); value != "" {
			out["location_name"] = value
		}
	}
	return out
}

func placekeyOptions(input map[string]any, includeFields bool) map[string]any {
	options, ok := input["options"].(map[string]any)
	if !ok {
		return nil
	}
	out := map[string]any{}
	if includeFields {
		if fields, ok := options["fields"].([]any); ok {
			items := make([]any, 0, len(fields))
			for _, field := range fields {
				if text, ok := field.(string); ok {
					items = append(items, text)
				}
			}
			out["fields"] = items
		}
	}
	for _, field := range []string{"strict_name_match", "strict_address_match"} {
		if value, ok := options[field].(bool); ok {
			out[field] = value
		}
	}
	if len(out) == 0 {
		return nil
	}
	return out
}
