package marketing

import (
	"context"
	"encoding/json"
	"net/http"
	"net/url"
	"strings"

	"app/services/contract"
	"app/services/providers"
)

const googleanalyticsAPIBaseURL = "https://analyticsadmin.googleapis.com/v1beta"

type GoogleAnalyticsRoute struct {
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

var googleanalyticsRequiredFields = map[string][]string{
	"google_analytics.archive_custom_dimension":       []string{"customDimensionName"},
	"google_analytics.archive_custom_metric":          []string{"customMetricName"},
	"google_analytics.batch_run_pivot_reports":        []string{"propertyId", "requests"},
	"google_analytics.batch_run_reports":              []string{"propertyId", "requests"},
	"google_analytics.check_compatibility":            []string{"propertyId"},
	"google_analytics.create_custom_dimension":        []string{"propertyId", "parameterName", "displayName", "scope"},
	"google_analytics.create_custom_metric":           []string{"propertyId", "parameterName", "displayName", "measurementUnit", "scope"},
	"google_analytics.get_metadata":                   []string{"propertyId"},
	"google_analytics.get_property_overview":          []string{"propertyId"},
	"google_analytics.get_property_quotas_snapshot":   []string{"propertyId"},
	"google_analytics.list_account_summaries":         nil,
	"google_analytics.list_custom_dimensions":         []string{"propertyId"},
	"google_analytics.list_custom_metrics":            []string{"propertyId"},
	"google_analytics.list_data_streams":              []string{"propertyId"},
	"google_analytics.list_properties":                nil,
	"google_analytics.list_properties_filtered":       []string{"filter"},
	"google_analytics.run_acquisition_report":         []string{"propertyId", "startDate", "endDate"},
	"google_analytics.run_engagement_report":          []string{"propertyId", "startDate", "endDate"},
	"google_analytics.run_events_report":              []string{"propertyId", "startDate", "endDate"},
	"google_analytics.run_geography_report":           []string{"propertyId", "startDate", "endDate"},
	"google_analytics.run_key_events_report":          []string{"propertyId", "startDate", "endDate"},
	"google_analytics.run_pages_report":               []string{"propertyId", "startDate", "endDate"},
	"google_analytics.run_pivot_report":               []string{"propertyId", "metrics", "pivots"},
	"google_analytics.run_realtime_report":            []string{"propertyId", "metrics"},
	"google_analytics.run_report":                     []string{"propertyId", "dateRanges", "metrics"},
	"google_analytics.run_technology_report":          []string{"propertyId", "startDate", "endDate"},
	"google_analytics.update_data_retention_settings": []string{"propertyId"},
	"google_analytics.update_property":                []string{"propertyId"},
}

var googleanalyticsRoutes = map[string]GoogleAnalyticsRoute{
	"google_analytics.archive_custom_dimension": {
		Method: "DELETE",
		Path:   "/{customDimensionName}:archive",
		PathMap: map[string]string{
			"{customDimensionName}": "customDimensionName",
		},
	},
	"google_analytics.archive_custom_metric": {
		Method: "DELETE",
		Path:   "/{customMetricName}:archive",
		PathMap: map[string]string{
			"{customMetricName}": "customMetricName",
		},
	},
	"google_analytics.batch_run_pivot_reports": {
		Method: "POST",
		Path:   "/{propertyName}:batchRunPivotReports",
		Body:   []string{"requests"},
	},
	"google_analytics.batch_run_reports": {
		Method: "POST",
		Path:   "/{propertyName}:batchRunReports",
		Body:   []string{"requests"},
	},
	"google_analytics.check_compatibility": {
		Method: "POST",
		Path:   "/{propertyName}:checkCompatibility",
		Body:   []string{"dimensions", "metrics", "dimensionFilter", "metricFilter", "compatibilityFilter"},
	},
	"google_analytics.create_custom_dimension": {
		Method: "POST",
		Path:   "/{propertyName}/customDimensions",
		Body:   []string{"parameterName", "displayName", "description", "scope", "disallowAdsPersonalization"},
	},
	"google_analytics.create_custom_metric": {
		Method: "POST",
		Path:   "/{propertyName}/customMetrics",
		Body:   []string{"parameterName", "displayName", "description", "measurementUnit", "scope", "restrictedMetricType"},
	},
	"google_analytics.get_metadata": {
		Method: "GET",
		Path:   "/{propertyName}/metadata",
	},
	"google_analytics.get_property_overview": {
		Method: "GET",
		Path:   "/{propertyName}",
	},
	"google_analytics.get_property_quotas_snapshot": {
		Method: "GET",
		Path:   "/{propertyName}/quotasSnapshot",
	},
	"google_analytics.list_account_summaries": {
		Method: "GET",
		Path:   "/accountSummaries",
		Query:  []string{"pageSize", "pageToken"},
	},
	"google_analytics.list_custom_dimensions": {
		Method: "GET",
		Path:   "/{propertyName}/customDimensions",
		Query:  []string{"pageSize", "pageToken"},
	},
	"google_analytics.list_custom_metrics": {
		Method: "GET",
		Path:   "/{propertyName}/customMetrics",
		Query:  []string{"pageSize", "pageToken"},
	},
	"google_analytics.list_data_streams": {
		Method: "GET",
		Path:   "/{propertyName}/dataStreams",
		Query:  []string{"pageSize", "pageToken"},
	},
	"google_analytics.list_properties": {
		Method: "GET",
		Path:   "/properties",
		Query:  []string{"pageSize", "pageToken"},
	},
	"google_analytics.list_properties_filtered": {
		Method: "GET",
		Path:   "/properties",
		Query:  []string{"filter", "showDeleted", "pageSize", "pageToken"},
	},
	"google_analytics.run_acquisition_report": {
		Method: "POST",
		Path:   "/{propertyName}:runReport",
		Body:   []string{"startDate", "endDate", "limit", "orderBy", "dimensionFilter", "metricFilter", "keepEmptyRows", "returnPropertyQuota"},
	},
	"google_analytics.run_engagement_report": {
		Method: "POST",
		Path:   "/{propertyName}:runReport",
		Body:   []string{"startDate", "endDate", "limit", "orderBy", "dimensionFilter", "metricFilter", "keepEmptyRows", "returnPropertyQuota"},
	},
	"google_analytics.run_events_report": {
		Method: "POST",
		Path:   "/{propertyName}:runReport",
		Body:   []string{"startDate", "endDate", "limit", "orderBy", "dimensionFilter", "metricFilter", "keepEmptyRows", "returnPropertyQuota"},
	},
	"google_analytics.run_geography_report": {
		Method: "POST",
		Path:   "/{propertyName}:runReport",
		Body:   []string{"startDate", "endDate", "limit", "orderBy", "dimensionFilter", "metricFilter", "keepEmptyRows", "returnPropertyQuota"},
	},
	"google_analytics.run_key_events_report": {
		Method: "POST",
		Path:   "/{propertyName}:runReport",
		Body:   []string{"startDate", "endDate", "limit", "orderBy", "dimensionFilter", "metricFilter", "keepEmptyRows", "returnPropertyQuota"},
	},
	"google_analytics.run_pages_report": {
		Method: "POST",
		Path:   "/{propertyName}:runReport",
		Body:   []string{"startDate", "endDate", "limit", "orderBy", "dimensionFilter", "metricFilter", "keepEmptyRows", "returnPropertyQuota"},
	},
	"google_analytics.run_pivot_report": {
		Method: "POST",
		Path:   "/{propertyName}:runPivotReport",
		Body:   []string{"dateRanges", "dimensions", "metrics", "pivots", "dimensionFilter", "metricFilter", "orderBys", "currencyCode", "cohortSpec", "keepEmptyRows", "comparisons", "returnPropertyQuota"},
	},
	"google_analytics.run_realtime_report": {
		Method: "POST",
		Path:   "/{propertyName}:runRealtimeReport",
		Body:   []string{"dimensions", "metrics", "dimensionFilter", "metricFilter", "orderBys", "limit", "metricAggregations", "minuteRanges", "returnPropertyQuota"},
	},
	"google_analytics.run_report": {
		Method: "POST",
		Path:   "/{propertyName}:runReport",
		Body:   []string{"dateRanges", "dimensions", "metrics", "dimensionFilter", "metricFilter", "orderBys", "currencyCode", "cohortSpec", "keepEmptyRows", "metricAggregations", "comparisons", "limit", "offset", "returnPropertyQuota"},
	},
	"google_analytics.run_technology_report": {
		Method: "POST",
		Path:   "/{propertyName}:runReport",
		Body:   []string{"startDate", "endDate", "limit", "orderBy", "dimensionFilter", "metricFilter", "keepEmptyRows", "returnPropertyQuota"},
	},
	"google_analytics.update_data_retention_settings": {
		Method: "PATCH",
		Path:   "/{propertyName}",
		Query:  []string{"eventDataRetention", "userDataRetention", "resetUserDataOnNewActivity"},
	},
	"google_analytics.update_property": {
		Method: "PATCH",
		Path:   "/{propertyName}",
		Query:  []string{"displayName", "industryCategory", "timeZone", "currencyCode", "serviceLevel"},
	},
}

type GoogleAnalyticsExecutor struct {
	client  *http.Client
	baseURL string
}

func NewGoogleAnalyticsExecutor() *GoogleAnalyticsExecutor {
	return &GoogleAnalyticsExecutor{client: http.DefaultClient, baseURL: googleanalyticsAPIBaseURL}
}

func (e *GoogleAnalyticsExecutor) Execute(ctx context.Context, req contract.ExecuteRequest) (any, error) {
	route, ok := googleanalyticsRoutes[req.ActionID]
	if !ok {
		return nil, contract.Errorf(contract.ErrActionNotFound, "Action %s is not supported.", req.ActionID)
	}
	secret, tokenType, _, err := providers.ProviderOAuthCredential(req.Credentials, "Google Analytics")
	if err != nil {
		return nil, err
	}

	input := req.Input
	if input == nil {
		input = map[string]any{}
	}
	for _, field := range googleanalyticsRequiredFields[req.ActionID] {
		if err := googleanalyticsRequireField(input, field); err != nil {
			return nil, err
		}
	}
	for _, field := range route.ExtraRequired {
		if err := googleanalyticsRequireField(input, field); err != nil {
			return nil, err
		}
	}

	path := route.Path

	if strings.Contains(path, "{propertyName}") {
		name := providers.ProviderOptionalString(input, "propertyId")
		if name != "" && !strings.HasPrefix(name, "properties/") {
			name = "properties/" + name
		}
		path = strings.ReplaceAll(path, "{propertyName}", providers.JSEncode(name))
	}

	for _, key := range route.PathKeys {
		value, err := googleanalyticsPathValue(input, key)
		if err != nil {
			return nil, err
		}
		path = strings.ReplaceAll(path, "{"+key+"}", value)
	}
	for segment, key := range route.PathMap {
		value, err := googleanalyticsPathValue(input, key)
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
	switch req.ActionID {
	case "google_analytics.get_metadata", "google_analytics.get_property_quotas_snapshot",
		"google_analytics.run_report", "google_analytics.check_compatibility",
		"google_analytics.run_pivot_report", "google_analytics.batch_run_reports",
		"google_analytics.batch_run_pivot_reports", "google_analytics.run_realtime_report",
		"google_analytics.run_acquisition_report", "google_analytics.run_engagement_report",
		"google_analytics.run_events_report", "google_analytics.run_geography_report",
		"google_analytics.run_key_events_report", "google_analytics.run_pages_report",
		"google_analytics.run_technology_report":
		target = strings.TrimRight(strings.Replace(e.baseURL, "analyticsadmin.googleapis.com", "analyticsdata.googleapis.com", 1), "/") + path
	}
	if len(query) > 0 {
		target += "?" + query.Encode()
	}
	method := route.Method
	if method == "" {
		method = http.MethodGet
	}
	headers := map[string]string{"accept": "application/json", "authorization": tokenType + " " + secret}

	body, err := googleanalyticsBuildBody(input, route, secret)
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
		return nil, providers.ProviderRedactError(googleanalyticsStatusError(status, providers.ProviderJSONErrorMessage(raw, "message", "error", "detail", "error_description", "title")), secret)
	}
	if parseErr != nil {
		if len(strings.TrimSpace(string(raw))) == 0 {
			return map[string]any{}, nil
		}
		return nil, providers.ProviderRedactError(contract.Errorf(contract.ErrProviderRequest, "Google Analytics"+" returned invalid JSON."), secret)
	}
	if route.OutputKey != "" {
		record, ok := payload.(map[string]any)
		if !ok {
			return nil, providers.ProviderRedactError(providers.ProviderStatusError(http.StatusBadGateway, "Google Analytics"+" returned invalid JSON."), secret)
		}
		payload = record[route.OutputKey]
	}

	return payload, nil
}

func googleanalyticsBuildBody(input map[string]any, route GoogleAnalyticsRoute, secret string) (any, error) {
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

func googleanalyticsRequireField(input map[string]any, name string) error {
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

func googleanalyticsPathValue(input map[string]any, name string) (string, error) {
	if err := googleanalyticsRequireField(input, name); err != nil {
		return "", err
	}
	return strings.ReplaceAll(url.QueryEscape(providers.ProviderStringValue(input[name])), "+", "%20"), nil
}

func googleanalyticsStatusError(status int, message string) error {
	if status == http.StatusTooManyRequests {
		return &contract.RuntimeError{Code: "rate_limited", Status: status, Message: message}
	}
	if status == http.StatusBadRequest || status == http.StatusNotFound || status == http.StatusConflict || status == http.StatusUnprocessableEntity {
		return contract.Errorf(contract.ErrInvalidInput, "%s", message)
	}
	return providers.ProviderStatusError(status, message)
}
