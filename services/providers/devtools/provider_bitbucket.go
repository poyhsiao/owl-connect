package devtools

import (
	"context"
	"encoding/json"
	"net/http"
	"net/url"
	"sort"
	"strings"

	"app/services/contract"
	"app/services/providers"
)

const bitbucketAPIBaseURL = "https://api.bitbucket.org/2.0"

type BitbucketRoute struct {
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

var bitbucketRequiredFields = map[string][]string{
	"bitbucket.approve_pull_request":               nil,
	"bitbucket.create_branch":                      nil,
	"bitbucket.create_issue":                       []string{"workspace", "repository", "title"},
	"bitbucket.create_issue_comment":               nil,
	"bitbucket.create_pipeline_variable":           []string{"workspace", "repository", "key", "value"},
	"bitbucket.create_pull_request":                []string{"workspace", "repository", "title", "sourceBranch"},
	"bitbucket.create_pull_request_comment":        nil,
	"bitbucket.decline_pull_request":               nil,
	"bitbucket.delete_branch":                      nil,
	"bitbucket.delete_pipeline_variable":           nil,
	"bitbucket.delete_repository":                  nil,
	"bitbucket.get_branch":                         nil,
	"bitbucket.get_commit":                         nil,
	"bitbucket.get_current_user":                   nil,
	"bitbucket.get_issue":                          nil,
	"bitbucket.get_pipeline":                       nil,
	"bitbucket.get_pull_request":                   nil,
	"bitbucket.get_pull_request_merge_task_status": nil,
	"bitbucket.get_repository":                     nil,
	"bitbucket.get_snippet":                        nil,
	"bitbucket.get_workspace":                      nil,
	"bitbucket.list_branches":                      []string{"workspace", "repository"},
	"bitbucket.list_commits":                       []string{"workspace", "repository"},
	"bitbucket.list_issue_comments":                []string{"workspace", "repository", "issueId"},
	"bitbucket.list_issues":                        []string{"workspace", "repository"},
	"bitbucket.list_pipeline_variables":            []string{"workspace", "repository"},
	"bitbucket.list_pipelines":                     []string{"workspace", "repository"},
	"bitbucket.list_pull_request_comments":         []string{"workspace", "repository", "pullRequestId"},
	"bitbucket.list_pull_requests":                 []string{"workspace", "repository"},
	"bitbucket.list_repositories":                  []string{"workspace"},
	"bitbucket.list_repository_runners":            []string{"workspace", "repository"},
	"bitbucket.list_snippets":                      nil,
	"bitbucket.list_tags":                          []string{"workspace", "repository"},
	"bitbucket.list_workspace_members":             []string{"workspace"},
	"bitbucket.list_workspace_projects":            []string{"workspace"},
	"bitbucket.list_workspaces":                    nil,
	"bitbucket.merge_pull_request":                 []string{"workspace", "repository", "pullRequestId"},
	"bitbucket.run_pipeline":                       []string{"workspace", "repository", "refType"},
	"bitbucket.stop_pipeline":                      nil,
	"bitbucket.update_issue":                       []string{"workspace", "repository", "issueId"},
	"bitbucket.update_pipeline_variable":           []string{"workspace", "repository", "variableUuid", "key", "value"},
}

var bitbucketRoutes = map[string]BitbucketRoute{
	"bitbucket.approve_pull_request": {
		Method:   "POST",
		Path:     "/repositories/{workspace}/{repository}/pullrequests/{pullRequestId}/approve",
		PathKeys: []string{"workspace", "repository", "pullRequestId"},
	},
	"bitbucket.create_branch": {
		Method:   "POST",
		Path:     "/repositories/{workspace}/{repository}/refs/branches",
		PathKeys: []string{"workspace", "repository"},
	},
	"bitbucket.create_issue": {
		Method:   "POST",
		Path:     "/repositories/{workspace}/{repository}/issues",
		PathKeys: []string{"workspace", "repository"},
	},
	"bitbucket.create_issue_comment": {
		Method:   "POST",
		Path:     "/repositories/{workspace}/{repository}/issues/{issueId}/comments",
		PathKeys: []string{"workspace", "repository", "issueId"},
	},
	"bitbucket.create_pipeline_variable": {
		Method:   "POST",
		Path:     "/repositories/{workspace}/{repository}/pipelines_config/variables",
		PathKeys: []string{"workspace", "repository"},
	},
	"bitbucket.create_pull_request": {
		Method:   "POST",
		Path:     "/repositories/{workspace}/{repository}/pullrequests",
		PathKeys: []string{"workspace", "repository"},
	},
	"bitbucket.create_pull_request_comment": {
		Method:   "POST",
		Path:     "/repositories/{workspace}/{repository}/pullrequests/{pullRequestId}/comments",
		PathKeys: []string{"workspace", "repository", "pullRequestId"},
	},
	"bitbucket.decline_pull_request": {
		Method:   "POST",
		Path:     "/repositories/{workspace}/{repository}/pullrequests/{pullRequestId}/decline",
		PathKeys: []string{"workspace", "repository", "pullRequestId"},
	},
	"bitbucket.delete_branch": {
		Method:   "DELETE",
		Path:     "/repositories/{workspace}/{repository}/refs/branches/{branch}",
		PathKeys: []string{"workspace", "repository", "branch"},
	},
	"bitbucket.delete_pipeline_variable": {
		Method:   "DELETE",
		Path:     "/repositories/{workspace}/{repository}/pipelines_config/variables/{variableUuid}",
		PathKeys: []string{"workspace", "repository", "variableUuid"},
	},
	"bitbucket.delete_repository": {
		Method:   "DELETE",
		Path:     "/repositories/{workspace}/{repository}",
		PathKeys: []string{"workspace", "repository"},
	},
	"bitbucket.get_branch": {
		Method:   "GET",
		Path:     "/repositories/{workspace}/{repository}/refs/branches/{branch}",
		PathKeys: []string{"workspace", "repository", "branch"},
	},
	"bitbucket.get_commit": {
		Method:   "GET",
		Path:     "/repositories/{workspace}/{repository}/commit/{commit}",
		PathKeys: []string{"workspace", "repository", "commit"},
	},
	"bitbucket.get_current_user": {
		Method: "GET",
		Path:   "/user",
	},
	"bitbucket.get_issue": {
		Method:   "GET",
		Path:     "/repositories/{workspace}/{repository}/issues/{issueId}",
		PathKeys: []string{"workspace", "repository", "issueId"},
	},
	"bitbucket.get_pipeline": {
		Method:   "GET",
		Path:     "/repositories/{workspace}/{repository}/pipelines/{pipelineUuid}",
		PathKeys: []string{"workspace", "repository", "pipelineUuid"},
	},
	"bitbucket.get_pull_request": {
		Method:   "GET",
		Path:     "/repositories/{workspace}/{repository}/pullrequests/{pullRequestId}",
		PathKeys: []string{"workspace", "repository", "pullRequestId"},
	},
	"bitbucket.get_pull_request_merge_task_status": {
		Method:   "GET",
		Path:     "/repositories/{workspace}/{repository}/pullrequests/{pullRequestId}/merge/task-status/{taskId}",
		PathKeys: []string{"workspace", "repository", "pullRequestId", "taskId"},
	},
	"bitbucket.get_repository": {
		Method:   "GET",
		Path:     "/repositories/{workspace}/{repository}",
		PathKeys: []string{"workspace", "repository"},
	},
	"bitbucket.get_snippet": {
		Method:   "GET",
		Path:     "/snippets/{workspace}/{snippetId}",
		PathKeys: []string{"workspace", "snippetId"},
	},
	"bitbucket.get_workspace": {
		Method:   "GET",
		Path:     "/workspaces/{workspace}",
		PathKeys: []string{"workspace"},
	},
	"bitbucket.list_branches": {
		Method:   "GET",
		Path:     "/repositories/{workspace}/{repository}/refs/branches",
		PathKeys: []string{"workspace", "repository"},
		Query:    []string{"page", "pageLength", "query", "sort"},
	},
	"bitbucket.list_commits": {
		Method:   "GET",
		Path:     "/repositories/{workspace}/{repository}/commits",
		PathKeys: []string{"workspace", "repository"},
		Query:    []string{"include", "exclude", "page", "pageLength", "query", "sort"},
	},
	"bitbucket.list_issue_comments": {
		Method:   "GET",
		Path:     "/repositories/{workspace}/{repository}/issues/{issueId}/comments",
		PathKeys: []string{"workspace", "repository", "issueId"},
		Query:    []string{"page", "pageLength", "query", "sort"},
	},
	"bitbucket.list_issues": {
		Method:   "GET",
		Path:     "/repositories/{workspace}/{repository}/issues",
		PathKeys: []string{"workspace", "repository"},
		Query:    []string{"page", "pageLength", "query", "sort"},
	},
	"bitbucket.list_pipeline_variables": {
		Method:   "GET",
		Path:     "/repositories/{workspace}/{repository}/pipelines_config/variables",
		PathKeys: []string{"workspace", "repository"},
		Query:    []string{"page", "pageLength", "query", "sort"},
	},
	"bitbucket.list_pipelines": {
		Method:   "GET",
		Path:     "/repositories/{workspace}/{repository}/pipelines",
		PathKeys: []string{"workspace", "repository"},
		Query:    []string{"page", "pageLength", "query", "sort"},
	},
	"bitbucket.list_pull_request_comments": {
		Method:   "GET",
		Path:     "/repositories/{workspace}/{repository}/pullrequests/{pullRequestId}/comments",
		PathKeys: []string{"workspace", "repository", "pullRequestId"},
		Query:    []string{"page", "pageLength", "query", "sort"},
	},
	"bitbucket.list_pull_requests": {
		Method:   "GET",
		Path:     "/repositories/{workspace}/{repository}/pullrequests",
		PathKeys: []string{"workspace", "repository"},
		Query:    []string{"state", "page", "pageLength", "query", "sort"},
	},
	"bitbucket.list_repositories": {
		Method:   "GET",
		Path:     "/repositories/{workspace}",
		PathKeys: []string{"workspace"},
		Query:    []string{"page", "pageLength", "query", "sort"},
	},
	"bitbucket.list_repository_runners": {
		Method:   "GET",
		Path:     "/repositories/{workspace}/{repository}/pipelines-config/runners",
		PathKeys: []string{"workspace", "repository"},
		Query:    []string{"page", "pageLength", "query", "sort"},
	},
	"bitbucket.list_snippets": {
		Method:   "GET",
		Path:     "/snippets/{workspace}",
		PathKeys: []string{"workspace"},
		Query:    []string{"role", "page", "pageLength", "query", "sort"},
	},
	"bitbucket.list_tags": {
		Method:   "GET",
		Path:     "/repositories/{workspace}/{repository}/refs/tags",
		PathKeys: []string{"workspace", "repository"},
		Query:    []string{"page", "pageLength", "query", "sort"},
	},
	"bitbucket.list_workspace_members": {
		Method:   "GET",
		Path:     "/workspaces/{workspace}/members",
		PathKeys: []string{"workspace"},
		Query:    []string{"page", "pageLength", "query", "sort"},
	},
	"bitbucket.list_workspace_projects": {
		Method:   "GET",
		Path:     "/workspaces/{workspace}/projects",
		PathKeys: []string{"workspace"},
		Query:    []string{"page", "pageLength", "query", "sort"},
	},
	"bitbucket.list_workspaces": {
		Method: "GET",
		Path:   "/workspaces",
		Query:  []string{"page", "pageLength", "query", "sort"},
	},
	"bitbucket.merge_pull_request": {
		Method:   "POST",
		Path:     "/repositories/{workspace}/{repository}/pullrequests/{pullRequestId}/merge",
		PathKeys: []string{"workspace", "repository", "pullRequestId"},
	},
	"bitbucket.run_pipeline": {
		Method:   "POST",
		Path:     "/repositories/{workspace}/{repository}/pipelines",
		PathKeys: []string{"workspace", "repository"},
	},
	"bitbucket.stop_pipeline": {
		Method:   "POST",
		Path:     "/repositories/{workspace}/{repository}/pipelines/{pipelineUuid}/stopPipeline",
		PathKeys: []string{"workspace", "repository", "pipelineUuid"},
	},
	"bitbucket.update_issue": {
		Method:   "PUT",
		Path:     "/repositories/{workspace}/{repository}/issues/{issueId}",
		PathKeys: []string{"workspace", "repository", "issueId"},
	},
	"bitbucket.update_pipeline_variable": {
		Method:   "PUT",
		Path:     "/repositories/{workspace}/{repository}/pipelines_config/variables/{variableUuid}",
		PathKeys: []string{"workspace", "repository", "variableUuid"},
	},
}

type BitbucketExecutor struct {
	client  *http.Client
	baseURL string
}

func NewBitbucketExecutor() *BitbucketExecutor {
	return &BitbucketExecutor{client: http.DefaultClient, baseURL: bitbucketAPIBaseURL}
}

func (e *BitbucketExecutor) Execute(ctx context.Context, req contract.ExecuteRequest) (any, error) {
	route, ok := bitbucketRoutes[req.ActionID]
	if !ok {
		return nil, contract.Errorf(contract.ErrActionNotFound, "Action %s is not supported.", req.ActionID)
	}
	secret, tokenType, oauthValues, err := providers.ProviderOAuthCredential(req.Credentials, "Bitbucket")
	if err != nil {
		return nil, err
	}
	_, _ = tokenType, oauthValues

	input := req.Input
	if input == nil {
		input = map[string]any{}
	}
	for _, field := range bitbucketRequiredFields[req.ActionID] {
		if err := bitbucketRequireField(input, field); err != nil {
			return nil, err
		}
	}
	for _, field := range route.ExtraRequired {
		if err := bitbucketRequireField(input, field); err != nil {
			return nil, err
		}
	}

	path := route.Path

	for _, key := range route.PathKeys {
		value, err := bitbucketPathValue(input, key)
		if err != nil {
			return nil, err
		}
		path = strings.ReplaceAll(path, "{"+key+"}", value)
	}
	for segment, key := range route.PathMap {
		value, err := bitbucketPathValue(input, key)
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

	body, err := bitbucketBodyForAction(req.ActionID, input)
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
		return nil, providers.ProviderRedactError(bitbucketStatusError(status, providers.ProviderJSONErrorMessage(raw, "message", "error", "detail", "error_description", "title")), secret)
	}
	if parseErr != nil {
		if len(strings.TrimSpace(string(raw))) == 0 {
			return map[string]any{}, nil
		}
		return nil, providers.ProviderRedactError(contract.Errorf(contract.ErrProviderRequest, "Bitbucket"+" returned invalid JSON."), secret)
	}
	if route.OutputKey != "" {
		record, ok := payload.(map[string]any)
		if !ok {
			return nil, providers.ProviderRedactError(providers.ProviderStatusError(http.StatusBadGateway, "Bitbucket"+" returned invalid JSON."), secret)
		}
		payload = record[route.OutputKey]
	}

	if payload == nil {
		return map[string]any{}, nil
	}
	return payload, nil
}

func bitbucketBuildBody(input map[string]any, route BitbucketRoute, secret string) (any, error) {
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

func bitbucketRequireField(input map[string]any, name string) error {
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

func bitbucketPathValue(input map[string]any, name string) (string, error) {
	if err := bitbucketRequireField(input, name); err != nil {
		return "", err
	}
	return strings.ReplaceAll(url.QueryEscape(providers.ProviderStringValue(input[name])), "+", "%20"), nil
}

func bitbucketStatusError(status int, message string) error {
	if status == http.StatusTooManyRequests {
		return &contract.RuntimeError{Code: "rate_limited", Status: status, Message: message}
	}
	if status == http.StatusBadRequest || status == http.StatusNotFound || status == http.StatusConflict || status == http.StatusUnprocessableEntity {
		return contract.Errorf(contract.ErrInvalidInput, "%s", message)
	}
	return providers.ProviderStatusError(status, message)
}

func bitbucketBodyForAction(action string, input map[string]any) (any, error) {
	payload := map[string]any{}
	get := func(key string) any { return input[key] }
	switch action {
	case "bitbucket.create_branch":
		payload["name"] = get("name")
		payload["target"] = map[string]any{"hash": get("target")}
	case "bitbucket.create_pull_request":
		payload["title"] = get("title")
		payload["source"] = map[string]any{"branch": map[string]any{"name": get("sourceBranch")}}
		if v := providers.ProviderOptionalString(input, "destinationBranch"); v != "" {
			payload["destination"] = map[string]any{"branch": map[string]any{"name": v}}
		}
		for src, dst := range map[string]string{"description": "description", "closeSourceBranch": "close_source_branch", "draft": "draft"} {
			if v, ok := input[src]; ok && v != nil {
				payload[dst] = v
			}
		}
		if uuids, ok := input["reviewerUuids"].([]any); ok {
			reviewers := make([]any, 0, len(uuids))
			for _, uuid := range uuids {
				reviewers = append(reviewers, map[string]any{"uuid": uuid})
			}
			payload["reviewers"] = reviewers
		}
	case "bitbucket.merge_pull_request":
		payload["type"] = "pullrequest"
		for src, dst := range map[string]string{"message": "message", "closeSourceBranch": "close_source_branch", "mergeStrategy": "merge_strategy"} {
			if v, ok := input[src]; ok && v != nil {
				payload[dst] = v
			}
		}
	case "bitbucket.create_pull_request_comment", "bitbucket.create_issue_comment":
		payload["content"] = map[string]any{"raw": get("content")}
	case "bitbucket.create_issue", "bitbucket.update_issue":
		if v, ok := input["title"]; ok && v != nil {
			payload["title"] = v
		}
		if v := providers.ProviderOptionalString(input, "content"); v != "" {
			payload["content"] = map[string]any{"raw": v}
		}
		for _, key := range []string{"state", "kind", "priority"} {
			if v, ok := input[key]; ok && v != nil {
				payload[key] = v
			}
		}
	case "bitbucket.run_pipeline":
		refType := providers.ProviderStringValue(get("refType"))
		ref := map[string]any{"type": refType}
		if refType == "branch" || refType == "tag" {
			ref["name"] = get("refName")
		} else if refType == "commit" {
			ref["commit"] = map[string]any{"hash": get("commitHash")}
		}
		target := map[string]any{"ref_type": refType, "ref": ref}
		if selectorType := providers.ProviderOptionalString(input, "selectorType"); selectorType != "" {
			selector := map[string]any{"type": selectorType}
			if v := providers.ProviderOptionalString(input, "selectorPattern"); v != "" {
				selector["pattern"] = v
			}
			target["selector"] = selector
		}
		payload["target"] = target
		if vars, ok := input["variables"].(map[string]any); ok {
			keys := make([]string, 0, len(vars))
			for k := range vars {
				keys = append(keys, k)
			}
			sort.Strings(keys)
			items := make([]any, 0, len(keys))
			for _, k := range keys {
				items = append(items, map[string]any{"key": k, "value": vars[k]})
			}
			payload["variables"] = items
		}
	case "bitbucket.create_pipeline_variable", "bitbucket.update_pipeline_variable":
		for src, dst := range map[string]string{"key": "key", "value": "value", "secured": "secured"} {
			if v, ok := input[src]; ok && v != nil {
				payload[dst] = v
			}
		}
	default:
		return bitbucketDefaultBody(input)
	}
	if len(payload) == 0 {
		return nil, nil
	}
	return payload, nil
}

func bitbucketDefaultBody(input map[string]any) (any, error) {
	payload := map[string]any{}
	for key, value := range input {
		if value != nil {
			payload[key] = value
		}
	}
	if len(payload) == 0 {
		return nil, nil
	}
	return payload, nil
}
