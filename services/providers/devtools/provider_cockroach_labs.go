package devtools

import (
	"context"
	"net/http"
	"net/url"
	"strconv"

	"app/services/contract"
	"app/services/providers"
)

const (
	cockroachLabsAPIBaseURL = "https://cockroachlabs.cloud"
	cockroachLabsAPIVersion = "2024-09-16"
)

// CockroachLabsExecutor implements CockroachDB Cloud organization, cluster,
// region, node, database and SQL user actions.
type CockroachLabsExecutor struct {
	client  *http.Client
	baseURL string
}

func NewCockroachLabsExecutor() *CockroachLabsExecutor {
	return &CockroachLabsExecutor{client: http.DefaultClient, baseURL: cockroachLabsAPIBaseURL}
}

func (e *CockroachLabsExecutor) Execute(ctx context.Context, req contract.ExecuteRequest) (any, error) {
	var path, key string
	var query url.Values
	switch req.ActionID {
	case "cockroach_labs.get_organization":
		path, key = "/api/v1/organization", "organization"
	case "cockroach_labs.list_clusters":
		path, key = "/api/v1/clusters", "clusters"
		query = cockroachLabsQuery(map[string]any{
			"show_inactive":         req.Input["showInactive"],
			"pagination.page":       req.Input["page"],
			"pagination.limit":      req.Input["limit"],
			"pagination.as_of_time": req.Input["asOfTime"],
			"pagination.sort_order": req.Input["sortOrder"],
			"pagination.sort_by":    req.Input["sortBy"],
		})
	case "cockroach_labs.list_available_regions":
		path, key = "/api/v1/clusters/available-regions", "regions"
		query = cockroachLabsQuery(map[string]any{
			"provider":              req.Input["provider"],
			"serverless":            req.Input["serverless"],
			"pagination.page":       req.Input["page"],
			"pagination.limit":      req.Input["limit"],
			"pagination.as_of_time": req.Input["asOfTime"],
			"pagination.sort_order": req.Input["sortOrder"],
		})
	default:
		clusterID, err := providers.ProviderInputString(req.Input, "clusterId")
		if err != nil {
			return nil, err
		}
		encoded := providers.JSEncode(clusterID)
		switch req.ActionID {
		case "cockroach_labs.get_cluster":
			path, key = "/api/v1/clusters/"+encoded, "cluster"
		case "cockroach_labs.list_cluster_nodes":
			path, key = "/api/v1/clusters/"+encoded+"/nodes", "nodes"
			query = cockroachLabsQuery(map[string]any{
				"region_name":           req.Input["regionName"],
				"pagination.page":       req.Input["page"],
				"pagination.limit":      req.Input["limit"],
				"pagination.as_of_time": req.Input["asOfTime"],
				"pagination.sort_order": req.Input["sortOrder"],
			})
		case "cockroach_labs.list_databases":
			path, key = "/api/v1/clusters/"+encoded+"/databases", "databases"
			query = cockroachLabsPagination(req.Input)
		case "cockroach_labs.list_sql_users":
			path, key = "/api/v1/clusters/"+encoded+"/sql-users", "users"
			query = cockroachLabsPagination(req.Input)
		default:
			return nil, contract.Errorf(contract.ErrActionNotFound, "Action %s is not supported.", req.ActionID)
		}
	}

	auth, secret, err := providers.ResolveAPIKeySecret(req.Credentials, "CockroachDB Cloud", providers.APIKeyHeader("authorization", "Bearer "))
	if err != nil {
		return nil, err
	}
	payload, err := providers.DoJSONAPIRequest(ctx, e.client, auth, secret, "CockroachDB Cloud", providers.JSONAPIRequest{
		Method:  http.MethodGet,
		BaseURL: e.baseURL,
		Path:    path,
		Query:   query,
		Headers: map[string]string{"cc-version": cockroachLabsAPIVersion},
	})
	if err != nil {
		return nil, err
	}

	if key == "organization" || key == "cluster" {
		return map[string]any{key: payload}, nil
	}
	record, ok := payload.(map[string]any)
	if !ok {
		return nil, contract.Errorf(contract.ErrProviderRequest, "CockroachDB Cloud returned a non-object JSON response.")
	}
	list, ok := record[key].([]any)
	if !ok {
		return nil, contract.Errorf(contract.ErrProviderRequest, "CockroachDB Cloud %s response is missing a %s array.", key, key)
	}
	out := map[string]any{key: list}
	if pagination, ok := record["pagination"].(map[string]any); ok {
		normalized := map[string]any{}
		if next, ok := pagination["next_page"].(string); ok && next != "" {
			normalized["nextPage"] = next
		}
		if prev, ok := pagination["previous_page"].(string); ok && prev != "" {
			normalized["previousPage"] = prev
		}
		out["pagination"] = normalized
	} else {
		out["pagination"] = nil
	}

	return out, nil
}

func cockroachLabsPagination(input map[string]any) url.Values {
	return cockroachLabsQuery(map[string]any{
		"pagination.page":       input["page"],
		"pagination.limit":      input["limit"],
		"pagination.as_of_time": input["asOfTime"],
		"pagination.sort_order": input["sortOrder"],
	})
}

func cockroachLabsQuery(values map[string]any) url.Values {
	query := url.Values{}
	for key, value := range values {
		if value == nil || value == "" {
			continue
		}
		switch typed := value.(type) {
		case string:
			query.Set(key, typed)
		case float64:
			query.Set(key, strconv.FormatFloat(typed, 'f', -1, 64))
		case bool:
			query.Set(key, strconv.FormatBool(typed))
		}
	}

	return query
}
