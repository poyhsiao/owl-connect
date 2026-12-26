package geo

import (
	"context"
	"encoding/json"
	"net/http"
	"net/url"
	"strings"

	"app/services/contract"
	"app/services/providers"
)

const yelpAPIBaseURL = "https://api.yelp.com"

type YelpRoute struct {
	Method        string
	Path          string
	PathKeys      []string
	PathMap       map[string]string
	Query         []string
	QueryMap      map[string]string
	FixedQuery    map[string]string
	Body          []string
	BodyMap       map[string]string
	FixedBody     map[string]any
	BodyObject    string
	ExtraRequired []string
	OutputKey     string
	QueryJSON     []string
	QueryCSV      []string
	BodyCSV       []string
}

var yelpRequiredFields = map[string][]string{
	"yelp.get_business_details":       []string{"businessId"},
	"yelp.search_businesses":          nil,
	"yelp.search_businesses_by_phone": []string{"phone"},
}

var yelpRoutes = map[string]YelpRoute{
	"yelp.get_business_details": {
		Method:   "GET",
		Path:     "/v3/businesses/{businessId}",
		PathKeys: []string{"businessId"},
		Query:    []string{"locale"},
	},
	"yelp.search_businesses": {
		Method: "GET",
		Path:   "/v3/businesses/search",
		Query:  []string{"term", "location", "latitude", "longitude", "limit", "offset", "radius", "locale"},
		QueryMap: map[string]string{
			"open_at":  "openAt",
			"open_now": "openNow",
			"price":    "priceTiers",
			"sort_by":  "sortBy",
		},
		QueryCSV: []string{"categories", "attributes"},
	},
	"yelp.search_businesses_by_phone": {
		Method: "GET",
		Path:   "/v3/businesses/search/phone",
		Query:  []string{"phone"},
	},
}

type YelpExecutor struct {
	client  *http.Client
	baseURL string
}

func NewYelpExecutor() *YelpExecutor {
	return &YelpExecutor{client: http.DefaultClient, baseURL: yelpAPIBaseURL}
}

func (e *YelpExecutor) Execute(ctx context.Context, req contract.ExecuteRequest) (any, error) {
	route, ok := yelpRoutes[req.ActionID]
	if !ok {
		return nil, contract.Errorf(contract.ErrActionNotFound, "Action %s is not supported.", req.ActionID)
	}
	secret, err := providers.ProviderAPIKey(req.Credentials, "yelp", true)
	if err != nil {
		return nil, err
	}

	input := req.Input
	if input == nil {
		input = map[string]any{}
	}
	for _, field := range yelpRequiredFields[req.ActionID] {
		if err := yelpRequireField(input, field); err != nil {
			return nil, err
		}
	}
	for _, field := range route.ExtraRequired {
		if err := yelpRequireField(input, field); err != nil {
			return nil, err
		}
	}

	if req.ActionID == "yelp.search_businesses" {
		_, hasLocation := input["location"]
		_, hasLat := input["latitude"]
		_, hasLon := input["longitude"]
		if !hasLocation && !(hasLat && hasLon) {
			return nil, contract.Errorf(contract.ErrInvalidInput, "Provide location or both latitude and longitude.")
		}
		if (hasLat || hasLon) && !(hasLat && hasLon) {
			return nil, contract.Errorf(contract.ErrInvalidInput, "latitude and longitude must be provided together.")
		}
		if hasLocation && hasLat && hasLon {
			return nil, contract.Errorf(contract.ErrInvalidInput, "Provide location or latitude/longitude, not both.")
		}
	}

	path := route.Path
	for _, key := range route.PathKeys {
		value, err := yelpPathValue(input, key)
		if err != nil {
			return nil, err
		}
		path = strings.ReplaceAll(path, "{"+key+"}", value)
	}
	for segment, key := range route.PathMap {
		value, err := yelpPathValue(input, key)
		if err != nil {
			return nil, err
		}
		path = strings.ReplaceAll(path, "{"+segment+"}", value)
	}
	query := url.Values{}
	for key, value := range route.FixedQuery {
		query.Set(key, value)
	}
	for _, key := range route.Query {
		if value, ok := input[key]; ok && value != nil {
			query.Set(key, providers.ProviderStringValue(value))
		}
	}
	for key, field := range route.QueryMap {
		if value, ok := input[field]; ok && value != nil {
			query.Set(key, providers.ProviderStringValue(value))
		}
	}
	for _, key := range route.QueryJSON {
		if value, ok := input[key]; ok && value != nil {
			encoded, err := json.Marshal(value)
			if err != nil {
				return nil, contract.Errorf(contract.ErrInvalidInput, "%s must be JSON-serializable.", key)
			}
			query.Set(key, string(encoded))
		}
	}
	for _, key := range route.QueryCSV {
		if value, ok := input[key]; ok && value != nil {
			if items, ok := value.([]any); ok {
				parts := make([]string, 0, len(items))
				for _, item := range items {
					parts = append(parts, providers.ProviderStringValue(item))
				}
				query.Set(key, strings.Join(parts, ","))
			} else {
				query.Set(key, providers.ProviderStringValue(value))
			}
		}
	}

	target := strings.TrimRight(e.baseURL, "/") + path
	if len(query) > 0 {
		target += "?" + query.Encode()
	}
	method := route.Method
	if method == "" {
		method = http.MethodGet
	}
	headers := map[string]string{"accept": "application/json", "authorization": "Bearer " + secret}

	body, err := yelpBuildBody(input, route, secret)
	if err != nil {
		return nil, providers.ProviderRedactError(err, secret)
	}

	if body != nil {
		headers["content-type"] = "application/json"
	}
	raw, status, err := providers.DoProviderCall(ctx, e.client, providers.ProviderCall{
		Method: method, URL: target, Headers: headers, Body: body,
	})
	if err != nil {
		return nil, providers.ProviderRedactError(err, secret)
	}
	payload, parseErr := providers.ProviderJSONValue(raw)
	if status < 200 || status >= 300 {
		return nil, providers.ProviderRedactError(providers.ProviderStatusError(status, yelpErrorMessage(raw)), secret)
	}
	if parseErr != nil {
		if len(strings.TrimSpace(string(raw))) == 0 {
			return map[string]any{}, nil
		}
		return nil, providers.ProviderRedactError(contract.Errorf(contract.ErrProviderRequest, "yelp"+" returned invalid JSON."), secret)
	}
	if route.OutputKey != "" {
		record, ok := payload.(map[string]any)
		if !ok {
			return nil, providers.ProviderRedactError(providers.ProviderStatusError(http.StatusBadGateway, "yelp"+" returned invalid JSON."), secret)
		}
		payload = record[route.OutputKey]
	}

	return payload, nil
}

func yelpBuildBody(input map[string]any, route YelpRoute, secret string) (any, error) {
	var payload map[string]any
	if route.BodyObject != "" {
		value, ok := input[route.BodyObject].(map[string]any)
		if !ok {
			return nil, contract.Errorf(contract.ErrInvalidInput, "%s must be an object.", route.BodyObject)
		}
		payload = map[string]any{}
		for k, v := range value {
			payload[k] = v
		}
	} else {
		payload = map[string]any{}
	}
	for key, value := range route.FixedBody {
		payload[key] = value
	}
	for _, key := range route.Body {
		if value, ok := input[key]; ok && value != nil {
			payload[key] = value
		}
	}
	for key, field := range route.BodyMap {
		if value, ok := input[field]; ok && value != nil {
			payload[key] = value
		}
	}
	for _, key := range route.BodyCSV {
		if value, ok := payload[key].([]any); ok {
			parts := make([]string, 0, len(value))
			for _, item := range value {
				parts = append(parts, providers.ProviderStringValue(item))
			}
			payload[key] = strings.Join(parts, ",")
		}
	}

	if len(payload) == 0 {
		return nil, nil
	}
	return payload, nil
}

func yelpRequireField(input map[string]any, name string) error {
	value, ok := input[name]
	if !ok || value == nil {
		return contract.Errorf(contract.ErrInvalidInput, "%s is required.", name)
	}
	switch typed := value.(type) {
	case string:
		if strings.TrimSpace(typed) == "" {
			return contract.Errorf(contract.ErrInvalidInput, "%s is required.", name)
		}
	case []any:
		if len(typed) == 0 {
			return contract.Errorf(contract.ErrInvalidInput, "%s must not be empty.", name)
		}
	case map[string]any:
		if len(typed) == 0 {
			return contract.Errorf(contract.ErrInvalidInput, "%s must not be empty.", name)
		}
	}
	return nil
}

func yelpPathValue(input map[string]any, name string) (string, error) {
	if err := yelpRequireField(input, name); err != nil {
		return "", err
	}
	return strings.ReplaceAll(url.QueryEscape(providers.ProviderStringValue(input[name])), "+", "%20"), nil
}

func yelpStatusError(status int, message string) error {
	if status == http.StatusTooManyRequests {
		return &contract.RuntimeError{Code: "rate_limited", Status: status, Message: message}
	}
	if status == http.StatusBadRequest || status == http.StatusNotFound || status == http.StatusConflict || status == http.StatusUnprocessableEntity {
		return contract.Errorf(contract.ErrInvalidInput, "%s", message)
	}
	return providers.ProviderStatusError(status, message)
}

func yelpErrorMessage(raw []byte) string {
	if msg := providers.ProviderJSONErrorMessage(raw, "description", "text", "message"); msg != "" {
		return msg
	}
	return "Yelp request failed"
}
