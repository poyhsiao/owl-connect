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

const tuskrAPIBaseURL = "https://api.tuskr.live/api"

type TuskrRoute struct {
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

var tuskrRequiredFields = map[string][]string{
	"tuskr.add_test_run_results": []string{"status", "testRun", "testCases"},
	"tuskr.create_project":       []string{"name"},
	"tuskr.create_test_case":     []string{"name", "project", "testSuite", "testSuiteSection"},
	"tuskr.create_test_run":      []string{"name", "project", "testCaseInclusionType"},
	"tuskr.list_projects":        nil,
	"tuskr.list_test_cases":      []string{"project"},
	"tuskr.list_test_runs":       []string{"project"},
}

var tuskrRoutes = map[string]TuskrRoute{
	"tuskr.add_test_run_results": {
		Method: "POST",
		Path:   "/test-run-result/bulk",
		Body:   []string{"status", "testRun", "testCases", "assignedTo", "comments", "timeSpentInMinutes", "customFields"},
	},
	"tuskr.create_project": {
		Method: "POST",
		Path:   "/project",
		Body:   []string{"name", "team", "status", "description", "externalId", "integrationData", "issueUrlTemplate", "referenceUrlTemplate"},
	},
	"tuskr.create_test_case": {
		Method: "POST",
		Path:   "/test-case",
		Body:   []string{"name", "project", "testSuite", "testSuiteSection", "description", "testCaseType", "estimatedTimeInMinutes", "customFields"},
	},
	"tuskr.create_test_run": {
		Method: "POST",
		Path:   "/test-run",
		Body:   []string{"name", "project", "testCaseInclusionType", "testCases", "description", "deadline", "assignedTo"},
	},
	"tuskr.list_projects": {
		Method: "GET",
		Path:   "/project",
		QueryMap: map[string]string{
			"filter[name]":   "name",
			"filter[status]": "status",
			"page":           "page",
		},
	},
	"tuskr.list_test_cases": {
		Method: "GET",
		Path:   "/test-case",
		QueryMap: map[string]string{
			"filter[key]":              "key",
			"filter[name]":             "name",
			"filter[project]":          "project",
			"filter[testCaseType]":     "testCaseType",
			"filter[testSuiteSection]": "testSuiteSection",
			"filter[testSuite]":        "testSuite",
			"page":                     "page",
		},
	},
	"tuskr.list_test_runs": {
		Method: "GET",
		Path:   "/test-run",
		QueryMap: map[string]string{
			"filter[assignedTo]": "assignedTo",
			"filter[key]":        "key",
			"filter[name]":       "name",
			"filter[project]":    "project",
			"filter[status]":     "status",
			"page":               "page",
		},
	},
}

type TuskrExecutor struct {
	client  *http.Client
	baseURL string
}

func NewTuskrExecutor() *TuskrExecutor {
	return &TuskrExecutor{client: http.DefaultClient, baseURL: tuskrAPIBaseURL}
}

func (e *TuskrExecutor) Execute(ctx context.Context, req contract.ExecuteRequest) (any, error) {
	route, ok := tuskrRoutes[req.ActionID]
	if !ok {
		return nil, contract.Errorf(contract.ErrActionNotFound, "Action %s is not supported.", req.ActionID)
	}
	secret, err := providers.ProviderAPIKey(req.Credentials, "tuskr", true)
	if err != nil {
		return nil, err
	}

	var credential struct {
		APIKey   string            `json:"apiKey"`
		Values   map[string]string `json:"values"`
		Metadata map[string]string `json:"metadata"`
	}
	if err := json.Unmarshal([]byte(req.Credentials), &credential); err != nil {
		return nil, contract.Errorf(contract.ErrCredentialInvalid, "The Tuskr Connection credential must be JSON with an apiKey.")
	}
	tenantID := strings.TrimSpace(credential.Values["tenantId"])
	if tenantID == "" {
		tenantID = strings.TrimSpace(credential.Metadata["tenantId"])
	}
	if tenantID == "" {
		return nil, contract.Errorf(contract.ErrCredentialInvalid, "The Tuskr Connection credential needs a tenantId.")
	}

	input := req.Input
	if input == nil {
		input = map[string]any{}
	}
	for _, field := range tuskrRequiredFields[req.ActionID] {
		if err := tuskrRequireField(input, field); err != nil {
			return nil, err
		}
	}
	for _, field := range route.ExtraRequired {
		if err := tuskrRequireField(input, field); err != nil {
			return nil, err
		}
	}

	path := route.Path
	for _, key := range route.PathKeys {
		value, err := tuskrPathValue(input, key)
		if err != nil {
			return nil, err
		}
		path = strings.ReplaceAll(path, "{"+key+"}", value)
	}
	for segment, key := range route.PathMap {
		value, err := tuskrPathValue(input, key)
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

	target := strings.TrimRight(e.baseURL+"/tenant/"+strings.ReplaceAll(url.QueryEscape(tenantID), "+", "%20"), "/") + path
	if len(query) > 0 {
		target += "?" + query.Encode()
	}
	method := route.Method
	if method == "" {
		method = http.MethodGet
	}
	headers := map[string]string{"accept": "application/json", "authorization": "Bearer " + secret}

	body, err := tuskrBuildBody(input, route, secret)
	if err != nil {
		return nil, providers.ProviderRedactError(err, secret)
	}
	if body != nil {
		body = map[string]any{"data": body}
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
		return nil, providers.ProviderRedactError(tuskrStatusError(status, providers.ProviderJSONErrorMessage(raw, "message", "error", "detail", "error_description", "title")), secret)
	}
	if parseErr != nil {
		if len(strings.TrimSpace(string(raw))) == 0 {
			return map[string]any{}, nil
		}
		return nil, providers.ProviderRedactError(contract.Errorf(contract.ErrProviderRequest, "tuskr"+" returned invalid JSON."), secret)
	}
	if route.OutputKey != "" {
		record, ok := payload.(map[string]any)
		if !ok {
			return nil, providers.ProviderRedactError(providers.ProviderStatusError(http.StatusBadGateway, "tuskr"+" returned invalid JSON."), secret)
		}
		payload = record[route.OutputKey]
	}

	return payload, nil
}

func tuskrBuildBody(input map[string]any, route TuskrRoute, secret string) (any, error) {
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

func tuskrRequireField(input map[string]any, name string) error {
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

func tuskrPathValue(input map[string]any, name string) (string, error) {
	if err := tuskrRequireField(input, name); err != nil {
		return "", err
	}
	return strings.ReplaceAll(url.QueryEscape(providers.ProviderStringValue(input[name])), "+", "%20"), nil
}

func tuskrStatusError(status int, message string) error {
	if status == http.StatusTooManyRequests {
		return &contract.RuntimeError{Code: "rate_limited", Status: status, Message: message}
	}
	if status == http.StatusBadRequest || status == http.StatusNotFound || status == http.StatusConflict || status == http.StatusUnprocessableEntity {
		return contract.Errorf(contract.ErrInvalidInput, "%s", message)
	}
	return providers.ProviderStatusError(status, message)
}
