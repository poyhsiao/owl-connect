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

const jiraAPIBaseURL = "https://api.atlassian.com"

type JiraRoute struct {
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

var jiraRequiredFields = map[string][]string{
	"jira.add_comment":         []string{"issueIdOrKey"},
	"jira.create_issue":        []string{"summary"},
	"jira.get_issue":           []string{"issueIdOrKey"},
	"jira.get_project":         []string{"projectIdOrKey"},
	"jira.list_issue_comments": []string{"issueIdOrKey"},
	"jira.list_projects":       nil,
	"jira.search_issues":       []string{"jql"},
}

var jiraRoutes = map[string]JiraRoute{
	"jira.add_comment": {
		Method: "POST",
		Path:   "/issue/{issueIdOrKey}/comment",
		PathMap: map[string]string{
			"{issueIdOrKey}": "issueIdOrKey",
		},
	},
	"jira.create_issue": {
		Method: "POST",
		Path:   "/issue",
	},
	"jira.get_issue": {
		Method: "GET",
		Path:   "/issue/{issueIdOrKey}",
		PathMap: map[string]string{
			"{issueIdOrKey}": "issueIdOrKey",
		},
		QueryCSV: []string{"includeFields", "expand"},
	},
	"jira.get_project": {
		Method: "GET",
		Path:   "/project/{projectIdOrKey}",
		PathMap: map[string]string{
			"{projectIdOrKey}": "projectIdOrKey",
		},
		QueryCSV: []string{"expand"},
	},
	"jira.list_issue_comments": {
		Method: "GET",
		Path:   "/issue/{issueIdOrKey}/comment",
		PathMap: map[string]string{
			"{issueIdOrKey}": "issueIdOrKey",
		},
		Query: []string{"limit", "cursor"},
		QueryMap: map[string]string{
			"maxResults": "limit",
			"startAt":    "cursor",
		},
		QueryCSV: []string{"expand"},
	},
	"jira.list_projects": {
		Method: "GET",
		Path:   "/project/search",
		QueryMap: map[string]string{
			"maxResults": "limit",
			"startAt":    "cursor",
		},
		QueryCSV: []string{"expand"},
	},
	"jira.search_issues": {
		Method: "POST",
		Path:   "/search/jql",
		Body:   []string{"jql", "limit", "cursor"},
		BodyMap: map[string]string{
			"maxResults":    "limit",
			"nextPageToken": "cursor",
		},
		BodyCSV: []string{"includeFields", "expand"},
	},
}

type JiraExecutor struct {
	client  *http.Client
	baseURL string
}

func NewJiraExecutor() *JiraExecutor {
	return &JiraExecutor{client: http.DefaultClient, baseURL: jiraAPIBaseURL}
}

func (e *JiraExecutor) Execute(ctx context.Context, req contract.ExecuteRequest) (any, error) {
	route, ok := jiraRoutes[req.ActionID]
	if !ok {
		return nil, contract.Errorf(contract.ErrActionNotFound, "Action %s is not supported.", req.ActionID)
	}
	secret, tokenType, oauthValues, err := providers.ProviderOAuthCredential(req.Credentials, "Jira")
	if err != nil {
		return nil, err
	}
	_, _ = tokenType, oauthValues

	input := req.Input
	if input == nil {
		input = map[string]any{}
	}
	for _, field := range jiraRequiredFields[req.ActionID] {
		if err := jiraRequireField(input, field); err != nil {
			return nil, err
		}
	}
	for _, field := range route.ExtraRequired {
		if err := jiraRequireField(input, field); err != nil {
			return nil, err
		}
	}

	path := route.Path

	for _, key := range route.PathKeys {
		value, err := jiraPathValue(input, key)
		if err != nil {
			return nil, err
		}
		path = strings.ReplaceAll(path, "{"+key+"}", value)
	}
	for segment, key := range route.PathMap {
		value, err := jiraPathValue(input, key)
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

	target := strings.TrimRight(jiraBaseURL(oauthValues, e.baseURL), "/") + path
	if len(query) > 0 {
		target += "?" + query.Encode()
	}
	method := route.Method
	if method == "" {
		method = http.MethodGet
	}
	headers := map[string]string{"accept": "application/json", "authorization": tokenType + " " + secret}

	body, err := jiraCustomBody(req.ActionID, input)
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
		return nil, providers.ProviderRedactError(jiraStatusError(status, providers.ProviderJSONErrorMessage(raw, "message", "error", "detail", "error_description", "title")), secret)
	}
	if parseErr != nil {
		if len(strings.TrimSpace(string(raw))) == 0 {
			return map[string]any{}, nil
		}
		return nil, providers.ProviderRedactError(contract.Errorf(contract.ErrProviderRequest, "Jira"+" returned invalid JSON."), secret)
	}
	if route.OutputKey != "" {
		record, ok := payload.(map[string]any)
		if !ok {
			return nil, providers.ProviderRedactError(providers.ProviderStatusError(http.StatusBadGateway, "Jira"+" returned invalid JSON."), secret)
		}
		payload = record[route.OutputKey]
	}

	if payload == nil {
		return map[string]any{}, nil
	}
	return payload, nil
}

func jiraBuildBody(input map[string]any, route JiraRoute, secret string) (any, error) {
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

func jiraRequireField(input map[string]any, name string) error {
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

func jiraPathValue(input map[string]any, name string) (string, error) {
	if err := jiraRequireField(input, name); err != nil {
		return "", err
	}
	return strings.ReplaceAll(url.QueryEscape(providers.ProviderStringValue(input[name])), "+", "%20"), nil
}

func jiraStatusError(status int, message string) error {
	if status == http.StatusTooManyRequests {
		return &contract.RuntimeError{Code: "rate_limited", Status: status, Message: message}
	}
	if status == http.StatusBadRequest || status == http.StatusNotFound || status == http.StatusConflict || status == http.StatusUnprocessableEntity {
		return contract.Errorf(contract.ErrInvalidInput, "%s", message)
	}
	return providers.ProviderStatusError(status, message)
}

func jiraBaseURL(values map[string]string, fallback string) string {
	if fallback != jiraAPIBaseURL {
		return fallback
	}
	if cloud := strings.TrimSpace(values["cloudId"]); cloud != "" {
		return "https://api.atlassian.com/ex/jira/" + url.QueryEscape(cloud) + "/rest/api/3"
	}
	return fallback
}

func jiraCustomBody(action string, input map[string]any) (any, error) {
	switch action {
	case "jira.create_issue":
		fields := providers.ProviderCompactMap(map[string]any{
			"summary":     input["summary"],
			"project":     providers.ProviderCompactMap(map[string]any{"key": input["projectKey"], "id": input["projectId"]}),
			"issuetype":   providers.ProviderCompactMap(map[string]any{"id": input["issueTypeId"], "name": input["issueTypeName"]}),
			"description": input["description"],
			"labels":      input["labels"],
			"assignee":    providers.ProviderCompactMap(map[string]any{"accountId": input["assigneeAccountId"]}),
			"priority":    providers.ProviderCompactMap(map[string]any{"id": input["priorityId"]}),
			"duedate":     input["dueDate"],
			"parent":      providers.ProviderCompactMap(map[string]any{"key": input["parentIssueKey"]}),
		})
		if text, _ := input["descriptionText"].(string); text != "" {
			fields["description"] = map[string]any{"type": "doc", "version": 1, "content": []any{map[string]any{"type": "paragraph", "content": []any{map[string]any{"type": "text", "text": text}}}}}
		}
		return map[string]any{"fields": fields}, nil
	case "jira.add_comment":
		if raw, ok := input["body"].(map[string]any); ok {
			return map[string]any{"body": raw}, nil
		}
		text := providers.ProviderStringValue(input["bodyText"])
		if strings.TrimSpace(text) == "" {
			return nil, contract.Errorf(contract.ErrInvalidInput, "body or bodyText is required.")
		}
		return map[string]any{"body": map[string]any{"type": "doc", "version": 1, "content": []any{map[string]any{"type": "paragraph", "content": []any{map[string]any{"type": "text", "text": text}}}}}}, nil
	default:
		return nil, nil
	}
}
