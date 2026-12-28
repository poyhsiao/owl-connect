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

const gitlabAPIBaseURL = "https://gitlab.com/api/v4"

type GitlabRoute struct {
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

var gitlabRequiredFields = map[string][]string{
	"gitlab.create_merge_request":        []string{"projectId", "sourceBranch", "targetBranch", "title"},
	"gitlab.create_project":              []string{"name"},
	"gitlab.create_project_issue":        []string{"projectId", "title"},
	"gitlab.delete_project":              []string{"projectId"},
	"gitlab.delete_project_issue":        []string{"projectId", "issueIid"},
	"gitlab.get_current_user":            nil,
	"gitlab.get_project":                 []string{"projectId"},
	"gitlab.get_project_issue":           []string{"projectId", "issueIid"},
	"gitlab.list_project_issues":         []string{"projectId"},
	"gitlab.list_project_merge_requests": []string{"projectId"},
	"gitlab.list_projects":               nil,
	"gitlab.merge_merge_request":         []string{"projectId", "mergeRequestIid"},
	"gitlab.update_merge_request":        []string{"projectId", "mergeRequestIid"},
	"gitlab.update_project":              []string{"projectId"},
	"gitlab.update_project_issue":        []string{"projectId", "issueIid"},
}

var gitlabRoutes = map[string]GitlabRoute{
	"gitlab.create_merge_request": {
		Method: "POST",
		Path:   "/projects/{projectId}/merge_requests",
		PathMap: map[string]string{
			"{projectId}": "projectId",
		},
		Body: []string{"title", "description", "labels", "squash"},
		BodyMap: map[string]string{
			"assignee_ids":         "assigneeIds",
			"remove_source_branch": "removeSourceBranch",
			"reviewer_ids":         "reviewerIds",
			"source_branch":        "sourceBranch",
			"target_branch":        "targetBranch",
			"target_project_id":    "targetProjectId",
		},
	},
	"gitlab.create_project": {
		Method: "POST",
		Path:   "/projects",
		Body:   []string{"name", "path", "description", "visibility"},
		BodyMap: map[string]string{
			"default_branch":         "defaultBranch",
			"initialize_with_readme": "initializeWithReadme",
			"namespace_id":           "namespaceId",
		},
	},
	"gitlab.create_project_issue": {
		Method: "POST",
		Path:   "/projects/{projectId}/issues",
		PathMap: map[string]string{
			"{projectId}": "projectId",
		},
		Body: []string{"title", "description", "labels", "confidential"},
		BodyMap: map[string]string{
			"assignee_ids": "assigneeIds",
			"due_date":     "dueDate",
		},
	},
	"gitlab.delete_project": {
		Method: "DELETE",
		Path:   "/projects/{projectId}",
		PathMap: map[string]string{
			"{projectId}": "projectId",
		},
	},
	"gitlab.delete_project_issue": {
		Method: "DELETE",
		Path:   "/projects/{projectId}/issues/{issueIid}",
		PathMap: map[string]string{
			"{issueIid}":  "issueIid",
			"{projectId}": "projectId",
		},
	},
	"gitlab.get_current_user": {
		Method: "GET",
		Path:   "/user",
	},
	"gitlab.get_project": {
		Method: "GET",
		Path:   "/projects/{projectId}",
		PathMap: map[string]string{
			"{projectId}": "projectId",
		},
	},
	"gitlab.get_project_issue": {
		Method: "GET",
		Path:   "/projects/{projectId}/issues/{issueIid}",
		PathMap: map[string]string{
			"{issueIid}":  "issueIid",
			"{projectId}": "projectId",
		},
	},
	"gitlab.list_project_issues": {
		Method: "GET",
		Path:   "/projects/{projectId}/issues",
		PathMap: map[string]string{
			"{projectId}": "projectId",
		},
		Query: []string{"state", "labels", "search", "sort", "page"},
		QueryMap: map[string]string{
			"assignee_id": "assigneeId",
			"order_by":    "orderBy",
			"per_page":    "perPage",
		},
	},
	"gitlab.list_project_merge_requests": {
		Method: "GET",
		Path:   "/projects/{projectId}/merge_requests",
		PathMap: map[string]string{
			"{projectId}": "projectId",
		},
		Query: []string{"state", "search", "sort", "page"},
		QueryMap: map[string]string{
			"order_by":      "orderBy",
			"per_page":      "perPage",
			"source_branch": "sourceBranch",
			"target_branch": "targetBranch",
		},
	},
	"gitlab.list_projects": {
		Method: "GET",
		Path:   "/projects",
		Query:  []string{"search", "membership", "owned", "simple", "sort", "page"},
		QueryMap: map[string]string{
			"order_by": "orderBy",
			"per_page": "perPage",
		},
	},
	"gitlab.merge_merge_request": {
		Method: "PUT",
		Path:   "/projects/{projectId}/merge_requests/{mergeRequestIid}/merge",
		PathMap: map[string]string{
			"{mergeRequestIid}": "mergeRequestIid",
			"{projectId}":       "projectId",
		},
		Body: []string{"sha", "squash"},
		BodyMap: map[string]string{
			"auto_merge":                  "autoMerge",
			"merge_commit_message":        "mergeCommitMessage",
			"should_remove_source_branch": "shouldRemoveSourceBranch",
			"squash_commit_message":       "squashCommitMessage",
		},
	},
	"gitlab.update_merge_request": {
		Method: "PUT",
		Path:   "/projects/{projectId}/merge_requests/{mergeRequestIid}",
		PathMap: map[string]string{
			"{mergeRequestIid}": "mergeRequestIid",
			"{projectId}":       "projectId",
		},
		Body: []string{"title", "description", "targetBranch", "stateEvent", "labels", "squash", "allowCollaboration"},
		BodyMap: map[string]string{
			"allow_collaboration":  "allowCollaboration",
			"assignee_ids":         "assigneeIds",
			"milestone_id":         "milestoneId",
			"remove_source_branch": "removeSourceBranch",
			"reviewer_ids":         "reviewerIds",
			"state_event":          "stateEvent",
			"target_branch":        "targetBranch",
		},
	},
	"gitlab.update_project": {
		Method: "PUT",
		Path:   "/projects/{projectId}",
		PathMap: map[string]string{
			"{projectId}": "projectId",
		},
		Body: []string{"name", "path", "description", "visibility", "archived"},
		BodyMap: map[string]string{
			"default_branch":              "defaultBranch",
			"issues_access_level":         "issuesAccessLevel",
			"merge_requests_access_level": "mergeRequestsAccessLevel",
		},
	},
	"gitlab.update_project_issue": {
		Method: "PUT",
		Path:   "/projects/{projectId}/issues/{issueIid}",
		PathMap: map[string]string{
			"{issueIid}":  "issueIid",
			"{projectId}": "projectId",
		},
		Body: []string{"title", "description", "labels", "confidential", "discussionLocked"},
		BodyMap: map[string]string{
			"add_labels":    "addLabels",
			"assignee_ids":  "assigneeIds",
			"due_date":      "dueDate",
			"remove_labels": "removeLabels",
			"state_event":   "stateEvent",
		},
	},
}

type GitlabExecutor struct {
	client  *http.Client
	baseURL string
}

func NewGitlabExecutor() *GitlabExecutor {
	return &GitlabExecutor{client: http.DefaultClient, baseURL: gitlabAPIBaseURL}
}

func (e *GitlabExecutor) Execute(ctx context.Context, req contract.ExecuteRequest) (any, error) {
	route, ok := gitlabRoutes[req.ActionID]
	if !ok {
		return nil, contract.Errorf(contract.ErrActionNotFound, "Action %s is not supported.", req.ActionID)
	}
	secret, tokenType, oauthValues, err := providers.ProviderOAuthCredential(req.Credentials, "GitLab")
	if err != nil {
		return nil, err
	}

	gitlabBase := e.baseURL
	if custom := strings.TrimSpace(oauthValues["baseUrl"]); custom != "" {
		gitlabBase = strings.TrimRight(custom, "/") + "/api/v4"
	}

	input := req.Input
	if input == nil {
		input = map[string]any{}
	}
	for _, field := range gitlabRequiredFields[req.ActionID] {
		if err := gitlabRequireField(input, field); err != nil {
			return nil, err
		}
	}
	for _, field := range route.ExtraRequired {
		if err := gitlabRequireField(input, field); err != nil {
			return nil, err
		}
	}

	path := route.Path

	for _, key := range route.PathKeys {
		value, err := gitlabPathValue(input, key)
		if err != nil {
			return nil, err
		}
		path = strings.ReplaceAll(path, "{"+key+"}", value)
	}
	for segment, key := range route.PathMap {
		value, err := gitlabPathValue(input, key)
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

	target := strings.TrimRight(gitlabBase, "/") + path
	if len(query) > 0 {
		target += "?" + query.Encode()
	}
	method := route.Method
	if method == "" {
		method = http.MethodGet
	}
	headers := map[string]string{"accept": "application/json", "authorization": tokenType + " " + secret}

	body, err := gitlabBuildBody(input, route, secret)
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
		return nil, providers.ProviderRedactError(gitlabStatusError(status, providers.ProviderJSONErrorMessage(raw, "message", "error", "detail", "error_description", "title")), secret)
	}
	if parseErr != nil {
		if len(strings.TrimSpace(string(raw))) == 0 {
			return map[string]any{}, nil
		}
		return nil, providers.ProviderRedactError(contract.Errorf(contract.ErrProviderRequest, "GitLab"+" returned invalid JSON."), secret)
	}
	if route.OutputKey != "" {
		record, ok := payload.(map[string]any)
		if !ok {
			return nil, providers.ProviderRedactError(providers.ProviderStatusError(http.StatusBadGateway, "GitLab"+" returned invalid JSON."), secret)
		}
		payload = record[route.OutputKey]
	}

	return payload, nil
}

func gitlabBuildBody(input map[string]any, route GitlabRoute, secret string) (any, error) {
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

func gitlabRequireField(input map[string]any, name string) error {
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

func gitlabPathValue(input map[string]any, name string) (string, error) {
	if err := gitlabRequireField(input, name); err != nil {
		return "", err
	}
	return strings.ReplaceAll(url.QueryEscape(providers.ProviderStringValue(input[name])), "+", "%20"), nil
}

func gitlabStatusError(status int, message string) error {
	if status == http.StatusTooManyRequests {
		return &contract.RuntimeError{Code: "rate_limited", Status: status, Message: message}
	}
	if status == http.StatusBadRequest || status == http.StatusNotFound || status == http.StatusConflict || status == http.StatusUnprocessableEntity {
		return contract.Errorf(contract.ErrInvalidInput, "%s", message)
	}
	return providers.ProviderStatusError(status, message)
}
