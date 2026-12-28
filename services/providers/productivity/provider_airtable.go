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

const airtableAPIBaseURL = "https://api.airtable.com"

type AirtableRoute struct {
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

var airtableRequiredFields = map[string][]string{
	"airtable.create_base":            []string{"name", "workspaceId", "tables"},
	"airtable.create_field":           []string{"baseId", "tableId", "name", "type"},
	"airtable.create_records":         []string{"baseId", "tableIdOrName", "records"},
	"airtable.create_table":           []string{"baseId", "name", "fields"},
	"airtable.delete_base":            []string{"baseId"},
	"airtable.delete_records":         []string{"baseId", "tableIdOrName", "recordIds"},
	"airtable.get_base_collaborators": []string{"baseId"},
	"airtable.get_base_schema":        []string{"baseId"},
	"airtable.get_record":             []string{"baseId", "tableIdOrName", "recordId"},
	"airtable.list_bases":             nil,
	"airtable.list_records":           []string{"baseId", "tableIdOrName"},
	"airtable.update_field":           []string{"baseId", "tableId", "columnId"},
	"airtable.update_records":         []string{"baseId", "tableIdOrName", "records"},
	"airtable.update_table":           []string{"baseId", "tableIdOrName"},
}

var airtableRoutes = map[string]AirtableRoute{
	"airtable.create_base": {
		Method: "POST",
		Path:   "/v0/meta/bases",
		Body:   []string{"name", "workspaceId", "tables"},
	},
	"airtable.create_field": {
		Method:   "POST",
		Path:     "/v0/meta/bases/{baseId}/tables/{tableId}/fields",
		PathKeys: []string{"baseId", "tableId"},
		Body:     []string{"name", "type", "description", "options"},
	},
	"airtable.create_records": {
		Method:   "POST",
		Path:     "/v0/{baseId}/{tableIdOrName}",
		PathKeys: []string{"baseId", "tableIdOrName"},
		Body:     []string{"records", "typecast", "returnFieldsByFieldId"},
	},
	"airtable.create_table": {
		Method:   "POST",
		Path:     "/v0/meta/bases/{baseId}/tables",
		PathKeys: []string{"baseId"},
		Body:     []string{"name", "description", "fields"},
	},
	"airtable.delete_base": {
		Method:   "DELETE",
		Path:     "/v0/meta/bases/{baseId}",
		PathKeys: []string{"baseId"},
	},
	"airtable.delete_records": {
		Method:    "DELETE",
		Path:      "/v0/{baseId}/{tableIdOrName}",
		PathKeys:  []string{"baseId", "tableIdOrName"},
		QueryJSON: []string{"recordIds"},
	},
	"airtable.get_base_collaborators": {
		Method:    "GET",
		Path:      "/v0/meta/bases/{baseId}",
		PathKeys:  []string{"baseId"},
		QueryJSON: []string{"include"},
	},
	"airtable.get_base_schema": {
		Method:    "GET",
		Path:      "/v0/meta/bases/{baseId}/tables",
		PathKeys:  []string{"baseId"},
		QueryJSON: []string{"include"},
	},
	"airtable.get_record": {
		Method:   "GET",
		Path:     "/v0/{baseId}/{tableIdOrName}/{recordId}",
		PathKeys: []string{"baseId", "tableIdOrName", "recordId"},
		Query:    []string{"cellFormat", "timeZone", "userLocale"},
	},
	"airtable.list_bases": {
		Method: "GET",
		Path:   "/v0/meta/bases",
		Query:  []string{"offset"},
	},
	"airtable.list_records": {
		Method:    "GET",
		Path:      "/v0/{baseId}/{tableIdOrName}",
		PathKeys:  []string{"baseId", "tableIdOrName"},
		Query:     []string{"cellFormat", "timeZone", "userLocale", "view", "filterByFormula", "maxRecords", "pageSize", "offset"},
		QueryJSON: []string{"fields", "sort", "recordMetadata"},
	},
	"airtable.update_field": {
		Method:   "PATCH",
		Path:     "/v0/meta/bases/{baseId}/tables/{tableId}/fields/{columnId}",
		PathKeys: []string{"baseId", "tableId", "columnId"},
		Body:     []string{"name", "description", "options"},
	},
	"airtable.update_records": {
		Method:   "PATCH",
		Path:     "/v0/{baseId}/{tableIdOrName}",
		PathKeys: []string{"baseId", "tableIdOrName"},
		Body:     []string{"records", "typecast", "returnFieldsByFieldId"},
	},
	"airtable.update_table": {
		Method:   "PATCH",
		Path:     "/v0/meta/bases/{baseId}/tables/{tableIdOrName}",
		PathKeys: []string{"baseId", "tableIdOrName"},
		Body:     []string{"name", "description", "dateDependencySettings"},
	},
}

type AirtableExecutor struct {
	client  *http.Client
	baseURL string
}

func NewAirtableExecutor() *AirtableExecutor {
	return &AirtableExecutor{client: http.DefaultClient, baseURL: airtableAPIBaseURL}
}

func (e *AirtableExecutor) Execute(ctx context.Context, req contract.ExecuteRequest) (any, error) {
	route, ok := airtableRoutes[req.ActionID]
	if !ok {
		return nil, contract.Errorf(contract.ErrActionNotFound, "Action %s is not supported.", req.ActionID)
	}
	secret, tokenType, oauthValues, err := providers.ProviderOAuthCredential(req.Credentials, "Airtable")
	if err != nil {
		return nil, err
	}
	_, _ = tokenType, oauthValues

	input := req.Input
	if input == nil {
		input = map[string]any{}
	}
	for _, field := range airtableRequiredFields[req.ActionID] {
		if err := airtableRequireField(input, field); err != nil {
			return nil, err
		}
	}
	for _, field := range route.ExtraRequired {
		if err := airtableRequireField(input, field); err != nil {
			return nil, err
		}
	}

	path := route.Path

	for _, key := range route.PathKeys {
		value, err := airtablePathValue(input, key)
		if err != nil {
			return nil, err
		}
		path = strings.ReplaceAll(path, "{"+key+"}", value)
	}
	for segment, key := range route.PathMap {
		value, err := airtablePathValue(input, key)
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

	body, err := airtableBuildBody(input, route, secret)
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
		return nil, providers.ProviderRedactError(airtableStatusError(status, providers.ProviderJSONErrorMessage(raw, "message", "error", "detail", "error_description", "title")), secret)
	}
	if parseErr != nil {
		if len(strings.TrimSpace(string(raw))) == 0 {
			return map[string]any{}, nil
		}
		return nil, providers.ProviderRedactError(contract.Errorf(contract.ErrProviderRequest, "Airtable"+" returned invalid JSON."), secret)
	}
	if route.OutputKey != "" {
		record, ok := payload.(map[string]any)
		if !ok {
			return nil, providers.ProviderRedactError(providers.ProviderStatusError(http.StatusBadGateway, "Airtable"+" returned invalid JSON."), secret)
		}
		payload = record[route.OutputKey]
	}

	if payload == nil {
		return map[string]any{}, nil
	}
	return payload, nil
}

func airtableBuildBody(input map[string]any, route AirtableRoute, secret string) (any, error) {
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

func airtableRequireField(input map[string]any, name string) error {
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

func airtablePathValue(input map[string]any, name string) (string, error) {
	if err := airtableRequireField(input, name); err != nil {
		return "", err
	}
	return strings.ReplaceAll(url.QueryEscape(providers.ProviderStringValue(input[name])), "+", "%20"), nil
}

func airtableStatusError(status int, message string) error {
	if status == http.StatusTooManyRequests {
		return &contract.RuntimeError{Code: "rate_limited", Status: status, Message: message}
	}
	if status == http.StatusBadRequest || status == http.StatusNotFound || status == http.StatusConflict || status == http.StatusUnprocessableEntity {
		return contract.Errorf(contract.ErrInvalidInput, "%s", message)
	}
	return providers.ProviderStatusError(status, message)
}
