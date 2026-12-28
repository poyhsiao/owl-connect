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

const indeedAPIBaseURL = "https://apis.indeed.com"

type IndeedRoute struct {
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

var indeedRequiredFields = map[string][]string{
	"indeed.clear_sourced_job_posting_updates": nil,
	"indeed.find_employer_jobs":                nil,
	"indeed.get_current_user":                  nil,
	"indeed.get_job":                           nil,
	"indeed.get_jobs":                          nil,
	"indeed.update_sourced_job_postings":       nil,
}

var indeedRoutes = map[string]IndeedRoute{
	"indeed.clear_sourced_job_posting_updates": {
		Method:        "POST",
		Path:          "/graphql",
		ExtraRequired: []string{"sourcedPostingId"},
	},
	"indeed.find_employer_jobs": {
		Method: "POST",
		Path:   "/graphql",
	},
	"indeed.get_current_user": {
		Method: "GET",
		Path:   "/v2/api/userinfo",
	},
	"indeed.get_job": {
		Method:        "POST",
		Path:          "/graphql",
		ExtraRequired: []string{"id"},
	},
	"indeed.get_jobs": {
		Method:        "POST",
		Path:          "/graphql",
		ExtraRequired: []string{"ids"},
	},
	"indeed.update_sourced_job_postings": {
		Method:        "POST",
		Path:          "/graphql",
		ExtraRequired: []string{"update"},
	},
}

type IndeedExecutor struct {
	client  *http.Client
	baseURL string
}

func NewIndeedExecutor() *IndeedExecutor {
	return &IndeedExecutor{client: http.DefaultClient, baseURL: indeedAPIBaseURL}
}

func (e *IndeedExecutor) Execute(ctx context.Context, req contract.ExecuteRequest) (any, error) {
	route, ok := indeedRoutes[req.ActionID]
	if !ok {
		return nil, contract.Errorf(contract.ErrActionNotFound, "Action %s is not supported.", req.ActionID)
	}
	secret, tokenType, oauthValues, err := providers.ProviderOAuthCredential(req.Credentials, "Indeed")
	if err != nil {
		return nil, err
	}
	_, _ = tokenType, oauthValues

	input := req.Input
	if input == nil {
		input = map[string]any{}
	}
	for _, field := range indeedRequiredFields[req.ActionID] {
		if err := indeedRequireField(input, field); err != nil {
			return nil, err
		}
	}
	for _, field := range route.ExtraRequired {
		if err := indeedRequireField(input, field); err != nil {
			return nil, err
		}
	}

	path := route.Path
	base := e.baseURL
	if req.ActionID == "indeed.get_current_user" && base == indeedAPIBaseURL {
		base = "https://secure.indeed.com"
	}

	for _, key := range route.PathKeys {
		value, err := indeedPathValue(input, key)
		if err != nil {
			return nil, err
		}
		path = strings.ReplaceAll(path, "{"+key+"}", value)
	}
	for segment, key := range route.PathMap {
		value, err := indeedPathValue(input, key)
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

	body, err := indeedCustomBody(req.ActionID, input)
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
		return nil, providers.ProviderRedactError(indeedStatusError(status, providers.ProviderJSONErrorMessage(raw, "message", "error", "detail", "error_description", "title")), secret)
	}
	if parseErr != nil {
		if len(strings.TrimSpace(string(raw))) == 0 {
			return map[string]any{}, nil
		}
		return nil, providers.ProviderRedactError(contract.Errorf(contract.ErrProviderRequest, "Indeed"+" returned invalid JSON."), secret)
	}
	if route.OutputKey != "" {
		record, ok := payload.(map[string]any)
		if !ok {
			return nil, providers.ProviderRedactError(providers.ProviderStatusError(http.StatusBadGateway, "Indeed"+" returned invalid JSON."), secret)
		}
		payload = record[route.OutputKey]
	}

	if payload == nil {
		return map[string]any{}, nil
	}
	return payload, nil
}

func indeedBuildBody(input map[string]any, route IndeedRoute, secret string) (any, error) {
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

func indeedRequireField(input map[string]any, name string) error {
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

func indeedPathValue(input map[string]any, name string) (string, error) {
	if err := indeedRequireField(input, name); err != nil {
		return "", err
	}
	return strings.ReplaceAll(url.QueryEscape(providers.ProviderStringValue(input[name])), "+", "%20"), nil
}

func indeedStatusError(status int, message string) error {
	if status == http.StatusTooManyRequests {
		return &contract.RuntimeError{Code: "rate_limited", Status: status, Message: message}
	}
	if status == http.StatusBadRequest || status == http.StatusNotFound || status == http.StatusConflict || status == http.StatusUnprocessableEntity {
		return contract.Errorf(contract.ErrInvalidInput, "%s", message)
	}
	return providers.ProviderStatusError(status, message)
}

var indeedGraphQLOperations = map[string]string{
	"indeed.find_employer_jobs":                "query FindEmployerJobsPartner($first: Int!, $after: String, $before: String) { findEmployerJobsPartner(first: $first, after: $after, before: $before) { employerJobs { id } estimatedTotalResultsCount pageInfo { endCursor hasNextPage } } }",
	"indeed.get_job":                           "query GetEmployerJob($id: ID!) { node(id: $id) { ... on EmployerJob { id } } }",
	"indeed.get_jobs":                          "query GetEmployerJobs($ids: [ID!]!) { nodes(ids: $ids) { ... on EmployerJob { id } } }",
	"indeed.update_sourced_job_postings":       "mutation UpdateSourcedJobPostings($input: UpdateSourcedJobPostingsInput!) { jobsIngest { updateSourcedJobPostings(input: $input) { results { jobPosting { sourcedPostingId employerJobId } } } } }",
	"indeed.clear_sourced_job_posting_updates": "mutation ClearSourcedJobPostingUpdates($input: ClearSourcedJobPostingUpdatesInput!) { jobsIngest { clearSourcedJobPostingUpdates(input: $input) { results { jobPosting { sourcedPostingId employerJobId } } } } }",
}

func indeedCustomBody(action string, input map[string]any) (any, error) {
	query, ok := indeedGraphQLOperations[action]
	if !ok {
		return nil, nil
	}
	variables := providers.ProviderCompactMap(input)
	switch action {
	case "indeed.update_sourced_job_postings":
		if update, ok := input["update"].(map[string]any); ok {
			variables = map[string]any{"input": map[string]any{"updates": []any{update}}}
		}
	case "indeed.clear_sourced_job_posting_updates":
		variables = map[string]any{"input": map[string]any{"updates": []any{providers.ProviderCompactMap(map[string]any{"sourcedPostingId": input["sourcedPostingId"]})}}}
	}
	return map[string]any{"query": query, "variables": variables}, nil
}
