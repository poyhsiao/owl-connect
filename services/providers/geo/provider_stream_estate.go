package geo

import (
	"context"
	"encoding/json"
	"net/http"
	"net/url"
	"sort"
	"strconv"

	"app/services/contract"
	"app/services/providers"
)

const streamEstateAPIBaseURL = "https://api.stream.estate"

type streamEstateExecutor struct {
	client  *http.Client
	baseURL string
}

func NewStreamEstateExecutor() *streamEstateExecutor {
	return &streamEstateExecutor{client: http.DefaultClient, baseURL: streamEstateAPIBaseURL}
}

type streamEstateQueryField struct {
	input string
	query string
	array bool
}

var streamEstateQueryFields = map[string][]streamEstateQueryField{
	"stream_estate.list_properties": {
		{"propertyTypes", "propertyTypes[]", true},
		{"transactionType", "transactionType", false},
		{"includedCities", "includedCities[]", true},
		{"includedDepartments", "includedDepartments[]", true},
		{"budgetMin", "budgetMin", false},
		{"budgetMax", "budgetMax", false},
		{"surfaceMin", "surfaceMin", false},
		{"surfaceMax", "surfaceMax", false},
		{"fromDate", "fromDate", false},
		{"withCoherentPrice", "withCoherentPrice", false},
		{"itemsPerPage", "itemsPerPage", false},
		{"page", "page", false},
		{"orderCreatedAt", "order[createdAt]", false},
		{"orderUpdatedAt", "order[updatedAt]", false},
		{"orderPrice", "order[price]", false},
	},
	"stream_estate.list_similar_properties": {
		{"fromDate", "fromDate", false},
		{"itemsPerPage", "itemsPerPage", false},
		{"page", "page", false},
		{"orderCreatedAt", "order[createdAt]", false},
		{"orderUpdatedAt", "order[updatedAt]", false},
		{"orderPricePerMeter", "order[pricePerMeter]", false},
		{"orderPrice", "order[price]", false},
		{"orderSurface", "order[surface]", false},
	},
	"stream_estate.search_locations": {
		{"query", "query", false},
		{"excludedCityIds", "excludedCitiesIds[]", true},
		{"excludedDepartmentIds", "excludedDepartmentsIds[]", true},
	},
	"stream_estate.list_cities": {
		{"excludeGroupedCities", "excludeGroupedCities", false},
		{"insee", "insee[]", true},
		{"libelle", "libelle", false},
		{"name", "name", false},
		{"orderName", "order[name]", false},
		{"page", "page", false},
		{"slug", "slug", false},
		{"zipcode", "zipcode[]", true},
	},
}

func (e *streamEstateExecutor) Execute(ctx context.Context, req contract.ExecuteRequest) (any, error) {
	auth, secret, err := providers.ResolveAPIKeySecret(req.Credentials, "Stream Estate", providers.APIKeyHeader("x-api-key", ""))
	if err != nil {
		return nil, err
	}
	input := req.Input
	if input == nil {
		input = map[string]any{}
	}
	path := ""
	switch req.ActionID {
	case "stream_estate.list_properties":
		path = "/documents/properties"
	case "stream_estate.get_property":
		id, err := providers.ProviderInputString(input, "propertyId")
		if err != nil {
			return nil, err
		}
		path = "/documents/properties/" + providers.JSEncode(id)
	case "stream_estate.list_similar_properties":
		id, err := providers.ProviderInputString(input, "propertyId")
		if err != nil {
			return nil, err
		}
		path = "/documents/properties/" + providers.JSEncode(id) + "/similar-properties"
	case "stream_estate.search_locations":
		if _, err := providers.ProviderInputString(input, "query"); err != nil {
			return nil, err
		}
		path = "/public/location-autocomplete"
	case "stream_estate.list_cities":
		path = "/cities"
	default:
		return nil, contract.Errorf(contract.ErrActionNotFound, "Action %s is not supported.", req.ActionID)
	}

	query := url.Values{}
	if additional, ok, err := providers.ProviderOptionalObject(input, "additionalQuery"); err != nil {
		return nil, err
	} else if ok {
		streamEstateAppendQuery(query, additional)
	}
	for _, field := range streamEstateQueryFields[req.ActionID] {
		value := input[field.input]
		if value == nil {
			continue
		}
		if field.array {
			items, ok := value.([]any)
			if !ok {
				return nil, contract.Errorf(contract.ErrInvalidInput, "%s must be an array.", field.input)
			}
			for _, item := range items {
				query.Add(field.query, providers.ProviderQueryString(item))
			}
			continue
		}
		query.Set(field.query, providers.ProviderQueryString(value))
	}
	callURL := e.baseURL + path
	if len(query) > 0 {
		callURL += "?" + query.Encode()
	}

	raw, _, err := providers.ProviderRESTCall(ctx, e.client, providers.ProviderCall{
		Method:  http.MethodGet,
		URL:     callURL,
		Headers: map[string]string{auth.HeaderName: auth.HeaderValue, "accept": "application/json"},
	}, "Stream Estate", secret, false)
	if err != nil {
		return nil, err
	}
	payload, err := providers.ProviderJSONObjectExact(raw, "Stream Estate response")
	if err != nil {
		return nil, providers.ProviderRedactError(err, secret)
	}
	if req.ActionID == "stream_estate.get_property" {
		return map[string]any{"property": payload}, nil
	}
	items, ok := payload["hydra:member"].([]any)
	if !ok {
		return nil, providers.ProviderRedactError(contract.Errorf(contract.ErrProviderRequest, "Stream Estate response is missing hydra:member."), secret)
	}
	var totalItems any
	if total, ok := streamEstateInteger(payload["hydra:totalItems"]); ok {
		totalItems = total
	}
	pagination, _ := payload["hydra:view"].(map[string]any)
	if pagination == nil {
		pagination = map[string]any{}
	}
	return map[string]any{"items": items, "totalItems": totalItems, "pagination": pagination}, nil
}

func streamEstateInteger(value any) (int, bool) {
	if number, ok := value.(json.Number); ok {
		parsed, err := strconv.Atoi(number.String())
		return parsed, err == nil
	}
	return providers.ProviderInteger(value)
}

func streamEstateAppendQuery(query url.Values, values map[string]any) {
	keys := make([]string, 0, len(values))
	for key := range values {
		keys = append(keys, key)
	}
	sort.Strings(keys)
	for _, key := range keys {
		value := values[key]
		if value == nil {
			continue
		}
		if items, ok := value.([]any); ok {
			for _, item := range items {
				query.Add(key, providers.ProviderQueryString(item))
			}
			continue
		}
		query.Set(key, providers.ProviderQueryString(value))
	}
}
