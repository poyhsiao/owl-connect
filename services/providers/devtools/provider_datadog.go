package devtools

import (
	"context"
	"encoding/json"
	"net/http"
	"net/url"
	"strings"

	"app/services/contract"
	"app/services/providers"
)

const datadogAPIBaseURL = "https://api.datadoghq.com"

type DatadogRoute struct {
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

var datadogRequiredFields = map[string][]string{
	"datadog.get_metric_metadata":     []string{"metricName"},
	"datadog.get_monitor":             []string{"monitorId"},
	"datadog.list_metrics":            []string{"from"},
	"datadog.list_monitors":           nil,
	"datadog.query_timeseries_points": []string{"from", "to", "query"},
	"datadog.search_monitors":         nil,
	"datadog.validate_api_key":        nil,
}

var datadogRoutes = map[string]DatadogRoute{
	"datadog.get_metric_metadata": {
		Method: "GET",
		Path:   "/api/v1/metrics/{metricName}",
		PathMap: map[string]string{
			"{metricName}": "metricName",
		},
	},
	"datadog.get_monitor": {
		Method: "GET",
		Path:   "/api/v1/monitor/{monitorId}",
		PathMap: map[string]string{
			"{monitorId}": "monitorId",
		},
		Query:    []string{"withDowntimes"},
		QueryCSV: []string{"groupStates"},
	},
	"datadog.list_metrics": {
		Method:   "GET",
		Path:     "/api/v1/metrics",
		Query:    []string{"from", "host"},
		QueryCSV: []string{"tagFilter"},
	},
	"datadog.list_monitors": {
		Method:   "GET",
		Path:     "/api/v1/monitor",
		Query:    []string{"name", "tags", "monitorTags", "withDowntimes"},
		QueryCSV: []string{"groupStates"},
	},
	"datadog.query_timeseries_points": {
		Method: "GET",
		Path:   "/api/v1/query",
		Query:  []string{"from", "to", "query"},
	},
	"datadog.search_monitors": {
		Method: "GET",
		Path:   "/api/v1/monitor/search",
		Query:  []string{"query", "page", "perPage", "sort"},
	},
	"datadog.validate_api_key": {
		Method: "GET",
		Path:   "/api/v2/current_user",
	},
}

type DatadogExecutor struct {
	client  *http.Client
	baseURL string
}

func NewDatadogExecutor() *DatadogExecutor {
	return &DatadogExecutor{client: http.DefaultClient, baseURL: datadogAPIBaseURL}
}

func (e *DatadogExecutor) Execute(ctx context.Context, req contract.ExecuteRequest) (any, error) {
	route, ok := datadogRoutes[req.ActionID]
	if !ok {
		return nil, contract.Errorf(contract.ErrActionNotFound, "Action %s is not supported.", req.ActionID)
	}
	secret, tokenType, oauthValues, err := providers.ProviderOAuthCredential(req.Credentials, "Datadog")
	if err != nil {
		return nil, err
	}

	site := strings.TrimSpace(oauthValues["site"])
	base := e.baseURL
	if site != "" && site != "datadoghq.com" {
		base = "https://api." + site
	}

	input := req.Input
	if input == nil {
		input = map[string]any{}
	}
	for _, field := range datadogRequiredFields[req.ActionID] {
		if err := datadogRequireField(input, field); err != nil {
			return nil, err
		}
	}
	for _, field := range route.ExtraRequired {
		if err := datadogRequireField(input, field); err != nil {
			return nil, err
		}
	}

	path := route.Path

	for _, key := range route.PathKeys {
		value, err := datadogPathValue(input, key)
		if err != nil {
			return nil, err
		}
		path = strings.ReplaceAll(path, "{"+key+"}", value)
	}
	for segment, key := range route.PathMap {
		value, err := datadogPathValue(input, key)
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

	apiBase := e.baseURL
	if site != "" && site != "datadoghq.com" {
		apiBase = "https://api." + site
	}
	target := strings.TrimRight(apiBase, "/") + path
	if len(query) > 0 {
		target += "?" + query.Encode()
	}
	method := route.Method
	if method == "" {
		method = http.MethodGet
	}
	headers := map[string]string{"accept": "application/json", "authorization": tokenType + " " + secret}

	body, err := datadogBuildBody(input, route, secret)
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
		return nil, providers.ProviderRedactError(datadogStatusError(status, providers.ProviderJSONErrorMessage(raw, "message", "error", "detail", "error_description", "title")), secret)
	}
	if parseErr != nil {
		if len(strings.TrimSpace(string(raw))) == 0 {
			return map[string]any{}, nil
		}
		return nil, providers.ProviderRedactError(contract.Errorf(contract.ErrProviderRequest, "Datadog"+" returned invalid JSON."), secret)
	}
	if route.OutputKey != "" {
		record, ok := payload.(map[string]any)
		if !ok {
			return nil, providers.ProviderRedactError(providers.ProviderStatusError(http.StatusBadGateway, "Datadog"+" returned invalid JSON."), secret)
		}
		payload = record[route.OutputKey]
	}

	return payload, nil
}

func datadogBuildBody(input map[string]any, route DatadogRoute, secret string) (any, error) {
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

func datadogRequireField(input map[string]any, name string) error {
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

func datadogPathValue(input map[string]any, name string) (string, error) {
	if err := datadogRequireField(input, name); err != nil {
		return "", err
	}
	return strings.ReplaceAll(url.QueryEscape(providers.ProviderStringValue(input[name])), "+", "%20"), nil
}

func datadogStatusError(status int, message string) error {
	if status == http.StatusTooManyRequests {
		return &contract.RuntimeError{Code: "rate_limited", Status: status, Message: message}
	}
	if status == http.StatusBadRequest || status == http.StatusNotFound || status == http.StatusConflict || status == http.StatusUnprocessableEntity {
		return contract.Errorf(contract.ErrInvalidInput, "%s", message)
	}
	return providers.ProviderStatusError(status, message)
}
