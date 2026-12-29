package devtools

import (
	"context"
	"net/http"
	"net/url"
	"strconv"
	"strings"

	"app/services/contract"
	"app/services/providers"
)

const neonAPIBaseURL = "https://console.neon.tech/api/v2"

type neonExecutor struct {
	client  *http.Client
	baseURL string
}

func NewNeonExecutor() *neonExecutor {
	return &neonExecutor{client: http.DefaultClient, baseURL: neonAPIBaseURL}
}

var neonActionNames = map[string]bool{
	"neon.get_current_user": true,
	"neon.list_projects":    true,
	"neon.get_project":      true,
	"neon.create_project":   true,
	"neon.update_project":   true,
	"neon.delete_project":   true,
	"neon.list_branches":    true,
	"neon.get_branch":       true,
	"neon.create_branch":    true,
	"neon.update_branch":    true,
	"neon.delete_branch":    true,
	"neon.list_databases":   true,
	"neon.get_database":     true,
	"neon.create_database":  true,
	"neon.update_database":  true,
	"neon.delete_database":  true,
	"neon.list_operations":  true,
	"neon.get_operation":    true,
}

func (e *neonExecutor) Execute(ctx context.Context, req contract.ExecuteRequest) (any, error) {
	if !neonActionNames[req.ActionID] {
		return nil, contract.Errorf(contract.ErrActionNotFound, "Action %s is not supported.", req.ActionID)
	}
	auth, secret, err := providers.ResolveAPIKeySecret(req.Credentials, "Neon", providers.APIKeyHeader("Authorization", "Bearer "))
	if err != nil {
		return nil, err
	}

	method := http.MethodGet
	path := "/users/me"
	query := url.Values{}
	var body any
	switch req.ActionID {
	case "neon.get_current_user":
	case "neon.list_projects":
		path = "/projects"
		neonStringQuery(query, req.Input, "cursor", "search", "orgId:org_id")
		neonNumberQuery(query, req.Input, "limit")
		if value, ok := req.Input["recoverable"].(bool); ok {
			query.Set("recoverable", strconv.FormatBool(value))
		}
	case "neon.get_project", "neon.update_project", "neon.delete_project":
		projectID, err := providers.ProviderInputString(req.Input, "projectId")
		if err != nil {
			return nil, err
		}
		path = "/projects/" + providers.JSEncode(projectID)
		switch req.ActionID {
		case "neon.update_project":
			method = http.MethodPatch
			if _, hasName := req.Input["name"]; !hasName {
				if _, hasRetention := req.Input["historyRetentionSeconds"]; !hasRetention {
					return nil, contract.Errorf(contract.ErrInvalidInput, "name or historyRetentionSeconds is required.")
				}
			}
			project := neonCompact(map[string]any{
				"name":                      req.Input["name"],
				"history_retention_seconds": req.Input["historyRetentionSeconds"],
			})
			body = map[string]any{"project": project}
		case "neon.delete_project":
			method = http.MethodDelete
		}
	case "neon.create_project":
		method, path = http.MethodPost, "/projects"
		name, err := providers.ProviderInputString(req.Input, "name")
		if err != nil {
			return nil, err
		}
		project := neonCompact(map[string]any{
			"name":                      name,
			"org_id":                    req.Input["orgId"],
			"region_id":                 req.Input["regionId"],
			"pg_version":                req.Input["pgVersion"],
			"store_passwords":           req.Input["storePasswords"],
			"history_retention_seconds": req.Input["historyRetentionSeconds"],
			"branch": neonCompact(map[string]any{
				"name":          req.Input["branchName"],
				"database_name": req.Input["databaseName"],
				"role_name":     req.Input["roleName"],
			}),
		})
		body = map[string]any{"project": project}
	case "neon.list_branches", "neon.create_branch":
		projectID, err := providers.ProviderInputString(req.Input, "projectId")
		if err != nil {
			return nil, err
		}
		path = "/projects/" + providers.JSEncode(projectID) + "/branches"
		if req.ActionID == "neon.create_branch" {
			method = http.MethodPost
			name, err := providers.ProviderInputString(req.Input, "name")
			if err != nil {
				return nil, err
			}
			if providers.ProviderOptionalString(req.Input, "parentLsn") != "" &&
				providers.ProviderOptionalString(req.Input, "parentTimestamp") != "" {
				return nil, contract.Errorf(contract.ErrInvalidInput, "parentLsn and parentTimestamp cannot be used together.")
			}
			branch := neonCompact(map[string]any{
				"name":             name,
				"parent_id":        req.Input["parentId"],
				"parent_lsn":       req.Input["parentLsn"],
				"parent_timestamp": req.Input["parentTimestamp"],
				"protected":        req.Input["protected"],
				"init_source":      req.Input["initSource"],
			})
			body = map[string]any{"branch": branch}
		} else {
			neonStringQuery(query, req.Input, "search", "sortBy:sort_by", "sortOrder:sort_order", "cursor")
			neonNumberQuery(query, req.Input, "limit")
		}
	case "neon.get_branch", "neon.update_branch", "neon.delete_branch",
		"neon.list_databases", "neon.create_database":
		projectID, branchID, err := neonProjectBranch(req.Input)
		if err != nil {
			return nil, err
		}
		branchPath := "/projects/" + providers.JSEncode(projectID) + "/branches/" + providers.JSEncode(branchID)
		switch req.ActionID {
		case "neon.get_branch":
			path = branchPath
		case "neon.update_branch":
			method, path = http.MethodPatch, branchPath
			if _, hasName := req.Input["name"]; !hasName {
				if _, hasProtected := req.Input["protected"]; !hasProtected {
					return nil, contract.Errorf(contract.ErrInvalidInput, "name or protected is required.")
				}
			}
			body = map[string]any{"branch": neonCompact(map[string]any{
				"name":      req.Input["name"],
				"protected": req.Input["protected"],
			})}
		case "neon.delete_branch":
			method, path = http.MethodDelete, branchPath
		case "neon.list_databases":
			path = branchPath + "/databases"
		case "neon.create_database":
			method, path = http.MethodPost, branchPath+"/databases"
			name, err := providers.ProviderInputString(req.Input, "name")
			if err != nil {
				return nil, err
			}
			owner, err := providers.ProviderInputString(req.Input, "ownerName")
			if err != nil {
				return nil, err
			}
			body = map[string]any{"database": map[string]any{"name": name, "owner_name": owner}}
		}
	case "neon.get_database", "neon.update_database", "neon.delete_database":
		projectID, branchID, err := neonProjectBranch(req.Input)
		if err != nil {
			return nil, err
		}
		databaseName, err := providers.ProviderInputString(req.Input, "databaseName")
		if err != nil {
			return nil, err
		}
		path = "/projects/" + providers.JSEncode(projectID) + "/branches/" + providers.JSEncode(branchID) +
			"/databases/" + providers.JSEncode(databaseName)
		switch req.ActionID {
		case "neon.update_database":
			method = http.MethodPatch
			if _, hasNewName := req.Input["newName"]; !hasNewName {
				if _, hasOwner := req.Input["ownerName"]; !hasOwner {
					return nil, contract.Errorf(contract.ErrInvalidInput, "newName or ownerName is required.")
				}
			}
			body = map[string]any{"database": neonCompact(map[string]any{
				"name":       req.Input["newName"],
				"owner_name": req.Input["ownerName"],
			})}
		case "neon.delete_database":
			method = http.MethodDelete
		}
	case "neon.list_operations":
		projectID, err := providers.ProviderInputString(req.Input, "projectId")
		if err != nil {
			return nil, err
		}
		path = "/projects/" + providers.JSEncode(projectID) + "/operations"
		neonStringQuery(query, req.Input, "cursor")
		neonNumberQuery(query, req.Input, "limit")
	case "neon.get_operation":
		projectID, err := providers.ProviderInputString(req.Input, "projectId")
		if err != nil {
			return nil, err
		}
		operationID, err := providers.ProviderInputString(req.Input, "operationId")
		if err != nil {
			return nil, err
		}
		path = "/projects/" + providers.JSEncode(projectID) + "/operations/" + providers.JSEncode(operationID)
	}

	target := e.baseURL + path
	if len(query) > 0 {
		target += "?" + query.Encode()
	}
	call := providers.ProviderCall{
		Method:  method,
		URL:     target,
		Headers: map[string]string{"Authorization": auth.HeaderValue, "accept": "application/json"},
		Body:    body,
	}

	return providers.ProviderRequestJSON(ctx, e.client, call, secret)
}

func neonCompact(values map[string]any) map[string]any {
	out := map[string]any{}
	for key, value := range values {
		switch typed := value.(type) {
		case nil:
		case string:
			if typed != "" {
				out[key] = typed
			}
		case bool:
			out[key] = typed
		case map[string]any:
			if len(typed) > 0 {
				out[key] = typed
			}
		default:
			out[key] = value
		}
	}

	return out
}

func neonStringQuery(query url.Values, input map[string]any, specs ...string) {
	for _, spec := range specs {
		inputKey, queryKey, found := strings.Cut(spec, ":")
		if !found {
			queryKey = inputKey
		}
		if value := providers.ProviderOptionalString(input, inputKey); value != "" {
			query.Set(queryKey, value)
		}
	}
}

func neonNumberQuery(query url.Values, input map[string]any, names ...string) {
	for _, name := range names {
		if value, ok, err := providers.ProviderOptionalNumber(input, name); err == nil && ok {
			query.Set(name, strconv.FormatFloat(value, 'f', -1, 64))
		}
	}
}

func neonProjectBranch(input map[string]any) (string, string, error) {
	projectID, err := providers.ProviderInputString(input, "projectId")
	if err != nil {
		return "", "", err
	}
	branchID, err := providers.ProviderInputString(input, "branchId")
	if err != nil {
		return "", "", err
	}

	return projectID, branchID, nil
}
