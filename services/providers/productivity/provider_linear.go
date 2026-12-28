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

const linearAPIBaseURL = "https://api.linear.app"

type LinearRoute struct {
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

var linearRequiredFields = map[string][]string{
	"linear.create_attachment":            []string{"issue_id", "title", "url"},
	"linear.create_comment_reaction":      []string{"comment_id", "emoji"},
	"linear.create_linear_comment":        []string{"issueId", "body"},
	"linear.create_linear_issue":          []string{"title", "team_id"},
	"linear.create_linear_issue_relation": []string{"issue_id", "related_issue_id", "relation_type"},
	"linear.create_linear_label":          []string{"team_id", "name", "color"},
	"linear.create_linear_project":        []string{"name", "team_ids"},
	"linear.create_project_milestone":     []string{"name", "project_id"},
	"linear.create_project_update":        []string{"body", "project_id"},
	"linear.delete_linear_issue":          []string{"issue_id"},
	"linear.get_all_linear_teams":         nil,
	"linear.get_attachment":               []string{"issue_id"},
	"linear.get_current_user":             nil,
	"linear.get_cycles_by_team_id":        []string{"team_id"},
	"linear.get_issue_defaults":           []string{"team_id"},
	"linear.get_linear_issue":             []string{"issue_id"},
	"linear.get_linear_project":           []string{"project_id"},
	"linear.list_issue_drafts":            nil,
	"linear.list_issues_by_team_id":       []string{"team_id"},
	"linear.list_linear_cycles":           nil,
	"linear.list_linear_issues":           nil,
	"linear.list_linear_labels":           nil,
	"linear.list_linear_projects":         nil,
	"linear.list_linear_states":           []string{"team_id"},
	"linear.list_linear_teams":            nil,
	"linear.list_linear_users":            nil,
	"linear.remove_issue_label":           []string{"issue_id", "label_id"},
	"linear.remove_reaction":              []string{"reaction_id"},
	"linear.run_mutation":                 []string{"mutation"},
	"linear.run_query":                    []string{"query"},
	"linear.search_issues":                []string{"query"},
	"linear.update_issue":                 []string{"issueId"},
	"linear.update_linear_comment":        []string{"comment_id", "body"},
	"linear.update_linear_project":        []string{"project_id"},
}

var linearRoutes = map[string]LinearRoute{
	"linear.create_attachment": {
		Method: "POST",
		Path:   "/graphql",
	},
	"linear.create_comment_reaction": {
		Method: "POST",
		Path:   "/graphql",
	},
	"linear.create_linear_comment": {
		Method: "POST",
		Path:   "/graphql",
	},
	"linear.create_linear_issue": {
		Method: "POST",
		Path:   "/graphql",
	},
	"linear.create_linear_issue_relation": {
		Method: "POST",
		Path:   "/graphql",
	},
	"linear.create_linear_label": {
		Method: "POST",
		Path:   "/graphql",
	},
	"linear.create_linear_project": {
		Method: "POST",
		Path:   "/graphql",
	},
	"linear.create_project_milestone": {
		Method: "POST",
		Path:   "/graphql",
	},
	"linear.create_project_update": {
		Method: "POST",
		Path:   "/graphql",
	},
	"linear.delete_linear_issue": {
		Method: "POST",
		Path:   "/graphql",
	},
	"linear.get_all_linear_teams": {
		Method: "POST",
		Path:   "/graphql",
	},
	"linear.get_attachment": {
		Method: "POST",
		Path:   "/graphql",
	},
	"linear.get_current_user": {
		Method: "POST",
		Path:   "/graphql",
	},
	"linear.get_cycles_by_team_id": {
		Method: "POST",
		Path:   "/graphql",
	},
	"linear.get_issue_defaults": {
		Method: "POST",
		Path:   "/graphql",
	},
	"linear.get_linear_issue": {
		Method: "POST",
		Path:   "/graphql",
	},
	"linear.get_linear_project": {
		Method: "POST",
		Path:   "/graphql",
	},
	"linear.list_issue_drafts": {
		Method: "POST",
		Path:   "/graphql",
	},
	"linear.list_issues_by_team_id": {
		Method: "POST",
		Path:   "/graphql",
	},
	"linear.list_linear_cycles": {
		Method: "POST",
		Path:   "/graphql",
	},
	"linear.list_linear_issues": {
		Method: "POST",
		Path:   "/graphql",
	},
	"linear.list_linear_labels": {
		Method: "POST",
		Path:   "/graphql",
	},
	"linear.list_linear_projects": {
		Method: "POST",
		Path:   "/graphql",
	},
	"linear.list_linear_states": {
		Method: "POST",
		Path:   "/graphql",
	},
	"linear.list_linear_teams": {
		Method: "POST",
		Path:   "/graphql",
	},
	"linear.list_linear_users": {
		Method: "POST",
		Path:   "/graphql",
	},
	"linear.remove_issue_label": {
		Method: "POST",
		Path:   "/graphql",
	},
	"linear.remove_reaction": {
		Method: "POST",
		Path:   "/graphql",
	},
	"linear.run_mutation": {
		Method: "POST",
		Path:   "/graphql",
	},
	"linear.run_query": {
		Method: "POST",
		Path:   "/graphql",
	},
	"linear.search_issues": {
		Method: "POST",
		Path:   "/graphql",
	},
	"linear.update_issue": {
		Method: "POST",
		Path:   "/graphql",
	},
	"linear.update_linear_comment": {
		Method: "POST",
		Path:   "/graphql",
	},
	"linear.update_linear_project": {
		Method: "POST",
		Path:   "/graphql",
	},
}

type LinearExecutor struct {
	client  *http.Client
	baseURL string
}

func NewLinearExecutor() *LinearExecutor {
	return &LinearExecutor{client: http.DefaultClient, baseURL: linearAPIBaseURL}
}

func (e *LinearExecutor) Execute(ctx context.Context, req contract.ExecuteRequest) (any, error) {
	route, ok := linearRoutes[req.ActionID]
	if !ok {
		return nil, contract.Errorf(contract.ErrActionNotFound, "Action %s is not supported.", req.ActionID)
	}
	secret, tokenType, oauthValues, err := providers.ProviderOAuthCredential(req.Credentials, "Linear")
	if err != nil {
		return nil, err
	}
	_, _ = tokenType, oauthValues

	input := req.Input
	if input == nil {
		input = map[string]any{}
	}
	for _, field := range linearRequiredFields[req.ActionID] {
		if err := linearRequireField(input, field); err != nil {
			return nil, err
		}
	}
	for _, field := range route.ExtraRequired {
		if err := linearRequireField(input, field); err != nil {
			return nil, err
		}
	}

	path := route.Path

	for _, key := range route.PathKeys {
		value, err := linearPathValue(input, key)
		if err != nil {
			return nil, err
		}
		path = strings.ReplaceAll(path, "{"+key+"}", value)
	}
	for segment, key := range route.PathMap {
		value, err := linearPathValue(input, key)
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

	body, err := linearCustomBody(req.ActionID, input)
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
		return nil, providers.ProviderRedactError(linearStatusError(status, providers.ProviderJSONErrorMessage(raw, "message", "error", "detail", "error_description", "title")), secret)
	}
	if parseErr != nil {
		if len(strings.TrimSpace(string(raw))) == 0 {
			return map[string]any{}, nil
		}
		return nil, providers.ProviderRedactError(contract.Errorf(contract.ErrProviderRequest, "Linear"+" returned invalid JSON."), secret)
	}
	if route.OutputKey != "" {
		record, ok := payload.(map[string]any)
		if !ok {
			return nil, providers.ProviderRedactError(providers.ProviderStatusError(http.StatusBadGateway, "Linear"+" returned invalid JSON."), secret)
		}
		payload = record[route.OutputKey]
	}

	if payload == nil {
		return map[string]any{}, nil
	}
	return payload, nil
}

func linearBuildBody(input map[string]any, route LinearRoute, secret string) (any, error) {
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

func linearRequireField(input map[string]any, name string) error {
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

func linearPathValue(input map[string]any, name string) (string, error) {
	if err := linearRequireField(input, name); err != nil {
		return "", err
	}
	return strings.ReplaceAll(url.QueryEscape(providers.ProviderStringValue(input[name])), "+", "%20"), nil
}

func linearStatusError(status int, message string) error {
	if status == http.StatusTooManyRequests {
		return &contract.RuntimeError{Code: "rate_limited", Status: status, Message: message}
	}
	if status == http.StatusBadRequest || status == http.StatusNotFound || status == http.StatusConflict || status == http.StatusUnprocessableEntity {
		return contract.Errorf(contract.ErrInvalidInput, "%s", message)
	}
	return providers.ProviderStatusError(status, message)
}

var linearGraphQLOperations = map[string]string{
	"linear.create_attachment":            "mutation CreateAttachment($input: AttachmentCreateInput!) { attachmentCreate(input: $input) { success attachment { id } } }",
	"linear.create_comment_reaction":      "mutation CreateCommentReaction($input: ReactionCreateInput!) { reactionCreate(input: $input) { success reaction { id } } }",
	"linear.create_linear_comment":        "mutation CreateComment($input: CommentCreateInput!) { commentCreate(input: $input) { success comment { id } } }",
	"linear.create_linear_issue":          "mutation CreateIssue($input: IssueCreateInput!) { issueCreate(input: $input) { success issue { id } } }",
	"linear.create_linear_issue_relation": "mutation CreateIssueRelation($input: IssueRelationCreateInput!) { issueRelationCreate(input: $input) { success issueRelation { id } } }",
	"linear.create_linear_label":          "mutation CreateIssueLabel($input: IssueLabelCreateInput!) { issueLabelCreate(input: $input) { success issueLabel { id } } }",
	"linear.create_linear_project":        "mutation CreateProject($input: ProjectCreateInput!) { projectCreate(input: $input) { success project { id } } }",
	"linear.create_project_milestone":     "mutation CreateProjectMilestone($input: ProjectMilestoneCreateInput!) { projectMilestoneCreate(input: $input) { success projectMilestone { id } } }",
	"linear.create_project_update":        "mutation CreateProjectUpdate($input: ProjectUpdateCreateInput!) { projectUpdateCreate(input: $input) { success projectUpdate { id } } }",
	"linear.delete_linear_issue":          "mutation DeleteIssue($id: String!) { issueDelete(id: $id) { success entity { id } } }",
	"linear.get_all_linear_teams":         "query ListTeams { teams { nodes { id name key } } }",
	"linear.get_attachment":               "query GetAttachment($id: String!) { attachment(id: $id) { id title url subtitle } }",
	"linear.get_current_user":             "query Viewer { viewer { id name displayName email } }",
	"linear.get_cycles_by_team_id":        "query GetTeamCycles($id: String!) { team(id: $id) { cycles { nodes { id name number } } } }",
	"linear.get_issue_defaults":           "query GetIssueDefaults($id: String!) { team(id: $id) { defaultIssueEstimate defaultIssueState { id name } } }",
	"linear.get_linear_issue":             "query GetIssue($id: String!) { issue(id: $id) { id identifier title description } }",
	"linear.get_linear_project":           "query GetProject($id: String!) { project(id: $id) { id name description } }",
	"linear.list_issue_drafts":            "query ListIssueDrafts($after: String, $first: Int) { viewer { drafts(after: $after, first: $first, includeArchived: false) { nodes { id data bodyData createdAt updatedAt isAutogenerated team { id } issue { id } project { id } projectUpdate { id } user { id } } pageInfo { id } } } }",
	"linear.list_issues_by_team_id":       "query ListIssuesByTeamId($id: String!, $after: String, $first: Int, $includeArchived: Boolean) { team(id: $id) { id issues(after: $after, first: $first, includeArchived: $includeArchived) { nodes { id } pageInfo { id } } } }",
	"linear.list_linear_cycles":           "query ListCycles { cycles { nodes { id name number } } }",
	"linear.list_linear_issues":           "query ListLinearIssues($after: String, $first: Int, $filter: IssueFilter, $includeArchived: Boolean, $orderBy: PaginationOrderBy) { issues(after: $after, first: $first, includeArchived: $includeArchived, filter: $filter, orderBy: $orderBy) { nodes { id } pageInfo { id } } }",
	"linear.list_linear_labels":           "query ListWorkspaceLabels($after: String) { issueLabels(after: $after, first: 100, includeArchived: false) { nodes { id team { id } } pageInfo { id } } }",
	"linear.list_linear_projects":         "query ListProjects { projects { nodes { id name description } } }",
	"linear.list_linear_states":           "query ListWorkflowStates($teamId: String) { workflowStates(filter: { team: { id: { eq: $teamId } } }) { nodes { id name type } } }",
	"linear.list_linear_teams":            "query ListTeams($after: String) { teams(after: $after, first: 100, includeArchived: false) { nodes { id } pageInfo { id } } }",
	"linear.list_linear_users":            "query ListUsers($after: String, $first: Int) { users( after: $after first: $first includeArchived: false includeDisabled: true ) { nodes { id } pageInfo { id } } }",
	"linear.remove_issue_label":           "mutation RemoveIssueLabel($id: String!, $labelId: String!) { issueRemoveLabel(id: $id, labelId: $labelId) { success issue { id } } }",
	"linear.remove_reaction":              "mutation RemoveReaction($id: String!) { reactionDelete(id: $id) { success entityId } }",
	"linear.run_mutation":                 "mutation CustomMutation { success }",
	"linear.run_query":                    "query CustomQuery { viewer { id } }",
	"linear.search_issues":                "query SearchIssues($after: String, $first: Int, $includeArchived: Boolean, $term: String!) { searchIssues( after: $after first: $first includeArchived: $includeArchived term: $term ) { nodes { id } pageInfo { id } totalCount } }",
	"linear.update_issue":                 "mutation UpdateIssue($id: String!, $input: IssueUpdateInput!) { issueUpdate(id: $id, input: $input) { success issue { id } } }",
	"linear.update_linear_comment":        "mutation UpdateComment($id: String!, $input: CommentUpdateInput!) { commentUpdate(id: $id, input: $input) { success comment { id } } }",
	"linear.update_linear_project":        "mutation UpdateProject($id: String!, $input: ProjectUpdateInput!) { projectUpdate(id: $id, input: $input) { success project { id } } }",
}

func linearCustomBody(action string, input map[string]any) (any, error) {
	if action == "linear.run_query" || action == "linear.run_mutation" {
		query := strings.TrimSpace(providers.ProviderStringValue(input["query"]))
		if query == "" {
			return nil, contract.Errorf(contract.ErrInvalidInput, "query is required.")
		}
		variables := map[string]any{}
		if record, ok := input["variables"].(map[string]any); ok {
			variables = record
		}
		return map[string]any{"query": query, "variables": variables}, nil
	}
	query, ok := linearGraphQLOperations[action]
	if !ok {
		return nil, contract.Errorf(contract.ErrActionNotFound, "Action %s is not supported.", action)
	}
	return map[string]any{"query": query, "variables": providers.ProviderCompactMap(input)}, nil
}
