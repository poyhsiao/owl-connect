package productivity

import (
	"context"
	"encoding/json"
	"net/http"
	"net/url"
	"strings"

	"app/services/contract"
	"app/services/providers"
)

const apaleoAPIBaseURL = "https://api.apaleo.com"

type ApaleoRoute struct {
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

var apaleoRequiredFields = map[string][]string{
	"apaleo.archive_property":            nil,
	"apaleo.check_property_exists":       nil,
	"apaleo.check_unit_attribute_exists": nil,
	"apaleo.check_unit_exists":           nil,
	"apaleo.check_unit_group_exists":     nil,
	"apaleo.clone_property":              []string{"code", "name", "companyName", "commercialRegisterEntry", "taxId", "location", "paymentTerms", "timeZone", "defaultCheckInTime", "defaultCheckOutTime", "currencyCode", "id"},
	"apaleo.count_properties":            nil,
	"apaleo.count_unit_groups":           nil,
	"apaleo.count_units":                 nil,
	"apaleo.create_multiple_units":       []string{"units"},
	"apaleo.create_property":             []string{"code", "name", "companyName", "commercialRegisterEntry", "taxId", "location", "paymentTerms", "timeZone", "defaultCheckInTime", "defaultCheckOutTime", "currencyCode"},
	"apaleo.create_unit":                 []string{"propertyId", "name", "description", "maxPersons"},
	"apaleo.create_unit_attribute":       []string{"name"},
	"apaleo.create_unit_group":           []string{"code", "propertyId", "name", "description", "maxPersons"},
	"apaleo.delete_unit":                 nil,
	"apaleo.delete_unit_attribute":       nil,
	"apaleo.delete_unit_group":           nil,
	"apaleo.get_property":                []string{"id"},
	"apaleo.get_unit":                    []string{"id"},
	"apaleo.get_unit_attribute":          nil,
	"apaleo.get_unit_group":              []string{"id"},
	"apaleo.list_properties":             nil,
	"apaleo.list_supported_countries":    nil,
	"apaleo.list_unit_attributes":        nil,
	"apaleo.list_unit_groups":            nil,
	"apaleo.list_units":                  nil,
	"apaleo.move_property_to_live":       nil,
	"apaleo.replace_unit_group":          []string{"name", "description", "id"},
	"apaleo.reset_property_data":         nil,
}

var apaleoRoutes = map[string]ApaleoRoute{
	"apaleo.archive_property": {
		Method:   "POST",
		Path:     "/inventory/v1/property-actions/{id}/archive",
		PathKeys: []string{"id"},
	},
	"apaleo.check_property_exists": {
		Method:   "HEAD",
		Path:     "/inventory/v1/properties/{id}",
		PathKeys: []string{"id"},
	},
	"apaleo.check_unit_attribute_exists": {
		Method:   "HEAD",
		Path:     "/inventory/v1/unit-attributes/{id}",
		PathKeys: []string{"id"},
	},
	"apaleo.check_unit_exists": {
		Method:   "HEAD",
		Path:     "/inventory/v1/units/{id}",
		PathKeys: []string{"id"},
	},
	"apaleo.check_unit_group_exists": {
		Method:   "HEAD",
		Path:     "/inventory/v1/unit-groups/{id}",
		PathKeys: []string{"id"},
	},
	"apaleo.clone_property": {
		Method:   "POST",
		Path:     "/inventory/v1/property-actions/{id}/clone",
		PathKeys: []string{"id"},
		Body:     []string{"code", "name", "companyName", "managingDirectors", "commercialRegisterEntry", "taxId", "description", "location", "bankAccount", "paymentTerms", "timeZone", "defaultCheckInTime", "defaultCheckOutTime", "currencyCode"},
	},
	"apaleo.count_properties": {
		Method: "GET",
		Path:   "/inventory/v1/properties/$count",
	},
	"apaleo.count_unit_groups": {
		Method: "GET",
		Path:   "/inventory/v1/unit-groups/$count",
		Query:  []string{"propertyId", "unitGroupTypes"},
	},
	"apaleo.count_units": {
		Method: "GET",
		Path:   "/inventory/v1/units/$count",
		Query:  []string{"propertyId", "unitGroupId", "unitGroupIds", "unitAttributeIds", "isOccupied", "maintenanceType", "condition", "textSearch", "status"},
	},
	"apaleo.create_multiple_units": {
		Method: "POST",
		Path:   "/inventory/v1/units/bulk",
		Body:   []string{"units"},
	},
	"apaleo.create_property": {
		Method: "POST",
		Path:   "/inventory/v1/properties",
		Body:   []string{"code", "name", "companyName", "managingDirectors", "commercialRegisterEntry", "taxId", "description", "location", "bankAccount", "paymentTerms", "timeZone", "defaultCheckInTime", "defaultCheckOutTime", "currencyCode"},
	},
	"apaleo.create_unit": {
		Method: "POST",
		Path:   "/inventory/v1/units",
		Body:   []string{"propertyId", "name", "description", "unitGroupId", "maxPersons", "condition", "attributes", "connectedUnits"},
	},
	"apaleo.create_unit_attribute": {
		Method: "POST",
		Path:   "/inventory/v1/unit-attributes",
		Body:   []string{"name", "description"},
	},
	"apaleo.create_unit_group": {
		Method: "POST",
		Path:   "/inventory/v1/unit-groups",
		Body:   []string{"code", "propertyId", "name", "description", "maxPersons", "rank", "type", "connectedUnitGroups"},
	},
	"apaleo.delete_unit": {
		Method:   "DELETE",
		Path:     "/inventory/v1/units/{id}",
		PathKeys: []string{"id"},
	},
	"apaleo.delete_unit_attribute": {
		Method:   "DELETE",
		Path:     "/inventory/v1/unit-attributes/{id}",
		PathKeys: []string{"id"},
	},
	"apaleo.delete_unit_group": {
		Method:   "DELETE",
		Path:     "/inventory/v1/unit-groups/{id}",
		PathKeys: []string{"id"},
	},
	"apaleo.get_property": {
		Method:   "GET",
		Path:     "/inventory/v1/properties/{id}",
		PathKeys: []string{"id"},
		Query:    []string{"languages", "expand"},
	},
	"apaleo.get_unit": {
		Method:   "GET",
		Path:     "/inventory/v1/units/{id}",
		PathKeys: []string{"id"},
		Query:    []string{"languages", "expand"},
	},
	"apaleo.get_unit_attribute": {
		Method:   "GET",
		Path:     "/inventory/v1/unit-attributes/{id}",
		PathKeys: []string{"id"},
	},
	"apaleo.get_unit_group": {
		Method:   "GET",
		Path:     "/inventory/v1/unit-groups/{id}",
		PathKeys: []string{"id"},
		Query:    []string{"languages", "expand"},
	},
	"apaleo.list_properties": {
		Method: "GET",
		Path:   "/inventory/v1/properties",
		Query:  []string{"status", "includeArchived", "countryCode", "pageNumber", "pageSize", "expand"},
	},
	"apaleo.list_supported_countries": {
		Method: "GET",
		Path:   "/inventory/v1/types/countries",
	},
	"apaleo.list_unit_attributes": {
		Method: "GET",
		Path:   "/inventory/v1/unit-attributes",
		Query:  []string{"pageNumber", "pageSize"},
	},
	"apaleo.list_unit_groups": {
		Method: "GET",
		Path:   "/inventory/v1/unit-groups",
		Query:  []string{"propertyId", "unitGroupTypes", "pageNumber", "pageSize", "expand"},
	},
	"apaleo.list_units": {
		Method: "GET",
		Path:   "/inventory/v1/units",
		Query:  []string{"propertyId", "unitGroupId", "unitGroupIds", "unitAttributeIds", "isOccupied", "maintenanceType", "condition", "textSearch", "status", "pageNumber", "pageSize", "expand"},
	},
	"apaleo.move_property_to_live": {
		Method:   "PUT",
		Path:     "/inventory/v1/property-actions/{id}/set-live",
		PathKeys: []string{"id"},
	},
	"apaleo.replace_unit_group": {
		Method:   "PUT",
		Path:     "/inventory/v1/unit-groups/{id}",
		PathKeys: []string{"id"},
		Body:     []string{"name", "description", "maxPersons", "rank", "connectedUnitGroups"},
	},
	"apaleo.reset_property_data": {
		Method:   "PUT",
		Path:     "/inventory/v1/property-actions/{id}/reset",
		PathKeys: []string{"id"},
	},
}

type ApaleoExecutor struct {
	client  *http.Client
	baseURL string
}

func NewApaleoExecutor() *ApaleoExecutor {
	return &ApaleoExecutor{client: http.DefaultClient, baseURL: apaleoAPIBaseURL}
}

func (e *ApaleoExecutor) Execute(ctx context.Context, req contract.ExecuteRequest) (any, error) {
	route, ok := apaleoRoutes[req.ActionID]
	if !ok {
		return nil, contract.Errorf(contract.ErrActionNotFound, "Action %s is not supported.", req.ActionID)
	}
	secret, tokenType, oauthValues, err := providers.ProviderOAuthCredential(req.Credentials, "apaleo")
	if err != nil {
		return nil, err
	}
	_, _ = tokenType, oauthValues

	input := req.Input
	if input == nil {
		input = map[string]any{}
	}
	for _, field := range apaleoRequiredFields[req.ActionID] {
		if err := apaleoRequireField(input, field); err != nil {
			return nil, err
		}
	}
	for _, field := range route.ExtraRequired {
		if err := apaleoRequireField(input, field); err != nil {
			return nil, err
		}
	}

	path := route.Path

	for _, key := range route.PathKeys {
		value, err := apaleoPathValue(input, key)
		if err != nil {
			return nil, err
		}
		path = strings.ReplaceAll(path, "{"+key+"}", value)
	}
	for segment, key := range route.PathMap {
		value, err := apaleoPathValue(input, key)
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
	headers := map[string]string{"accept": "application/json", "authorization": tokenType + " " + secret}
	if key := providers.ProviderOptionalString(input, "idempotencyKey"); key != "" {
		headers["X-Apaleo-Idempotency-Key"] = key
	}

	body, err := apaleoBuildBody(input, route, secret)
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
		return nil, providers.ProviderRedactError(apaleoStatusError(status, providers.ProviderJSONErrorMessage(raw, "message", "error", "detail", "error_description", "title")), secret)
	}
	if parseErr != nil {
		if len(strings.TrimSpace(string(raw))) == 0 {
			return map[string]any{}, nil
		}
		return nil, providers.ProviderRedactError(contract.Errorf(contract.ErrProviderRequest, "apaleo"+" returned invalid JSON."), secret)
	}
	if route.OutputKey != "" {
		record, ok := payload.(map[string]any)
		if !ok {
			return nil, providers.ProviderRedactError(providers.ProviderStatusError(http.StatusBadGateway, "apaleo"+" returned invalid JSON."), secret)
		}
		payload = record[route.OutputKey]
	}

	if payload == nil {
		return map[string]any{}, nil
	}
	return payload, nil
}

func apaleoBuildBody(input map[string]any, route ApaleoRoute, secret string) (any, error) {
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

func apaleoRequireField(input map[string]any, name string) error {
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

func apaleoPathValue(input map[string]any, name string) (string, error) {
	if err := apaleoRequireField(input, name); err != nil {
		return "", err
	}
	return strings.ReplaceAll(url.QueryEscape(providers.ProviderStringValue(input[name])), "+", "%20"), nil
}

func apaleoStatusError(status int, message string) error {
	if status == http.StatusTooManyRequests {
		return &contract.RuntimeError{Code: "rate_limited", Status: status, Message: message}
	}
	if status == http.StatusBadRequest || status == http.StatusNotFound || status == http.StatusConflict || status == http.StatusUnprocessableEntity {
		return contract.Errorf(contract.ErrInvalidInput, "%s", message)
	}
	return providers.ProviderStatusError(status, message)
}
