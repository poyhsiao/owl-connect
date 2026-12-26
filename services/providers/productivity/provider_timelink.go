package productivity

import (
	"context"
	"net/http"
	"net/url"
	"strconv"
	"strings"

	"app/services/contract"
	"app/services/providers"
)

const timelinkBaseURL = "https://api.timelink.io/api/v1"

type timelinkExecutor struct {
	client  *http.Client
	baseURL string
}

func NewTimelinkExecutor() *timelinkExecutor {
	return &timelinkExecutor{client: http.DefaultClient, baseURL: timelinkBaseURL}
}

type timelinkRoute struct {
	path      string
	query     []string
	resultKey string
	array     bool
}

var timelinkRoutes = map[string]timelinkRoute{
	"timelink.get_client":                      {path: "/clients/{id}", resultKey: "client"},
	"timelink.get_company":                     {path: "/company", resultKey: "company"},
	"timelink.get_current_token":               {path: "/token", resultKey: "token"},
	"timelink.get_project":                     {path: "/projects/{id}", resultKey: "project"},
	"timelink.get_service":                     {path: "/services/{id}", resultKey: "service"},
	"timelink.get_time_entry":                  {path: "/timeEntries/{id}", resultKey: "timeEntry"},
	"timelink.get_user":                        {path: "/users/{id}", resultKey: "user"},
	"timelink.list_active_time_entries":        {path: "/timeEntries/active", query: []string{"limit", "withRelations"}, resultKey: "timeEntries", array: true},
	"timelink.list_clients":                    {path: "/clients", query: []string{"limit", "search", "ids", "orders", "active", "withLimitedPartOfProjects", "projectsLimit"}, resultKey: "clients", array: true},
	"timelink.list_projects":                   {path: "/projects", query: []string{"limit", "search", "ids", "orders", "active", "clientId"}, resultKey: "projects", array: true},
	"timelink.list_services":                   {path: "/services", query: []string{"limit", "search", "ids", "orders", "active"}, resultKey: "services", array: true},
	"timelink.list_time_entries":               {path: "/timeEntries", query: []string{"limit", "search", "ids", "orders", "withRelations", "start", "end", "onlyDeleted", "isInterrupt", "isBilled", "isBillable", "searchInDescription", "clientId", "projectId", "serviceId", "userId", "userIds", "extToolId", "exact"}, resultKey: "timeEntries", array: true},
	"timelink.list_time_entry_required_fields": {path: "/timeEntries/fieldsRequired", resultKey: "fields", array: true},
	"timelink.list_users":                      {path: "/users", query: []string{"limit", "search", "ids", "orders", "active"}, resultKey: "users", array: true},
}

func (e *timelinkExecutor) Execute(ctx context.Context, req contract.ExecuteRequest) (any, error) {
	route, ok := timelinkRoutes[req.ActionID]
	if !ok {
		return nil, contract.Errorf(contract.ErrActionNotFound, "Action %s is not supported.", req.ActionID)
	}
	auth, secret, err := providers.ResolveAPIKeySecret(req.Credentials, "timelink", providers.APIKeyHeader("Authorization", "Bearer "))
	if err != nil {
		return nil, err
	}
	input := req.Input
	if input == nil {
		input = map[string]any{}
	}
	path := route.path
	if strings.Contains(path, "{id}") {
		id, err := providers.ProviderInputString(input, "id")
		if err != nil {
			return nil, err
		}
		path = strings.ReplaceAll(path, "{id}", providers.JSEncode(id))
	}
	query := url.Values{}
	for _, key := range route.query {
		value := input[key]
		if value == nil {
			continue
		}
		switch typed := value.(type) {
		case []any:
			for _, item := range typed {
				query.Add(key, providers.ProviderQueryString(item))
			}
		case bool:
			query.Set(key, strconv.FormatBool(typed))
		default:
			query.Set(key, providers.ProviderQueryString(value))
		}
	}
	payload, err := providers.APIKeyCall(ctx, e.client, "timelink", auth, secret, providers.ProviderCall{
		Method: http.MethodGet, URL: providers.ProviderURL(e.baseURL, path, query),
	})
	if err != nil {
		return nil, err
	}
	record, ok := payload.(map[string]any)
	if !ok {
		return nil, contract.Errorf(contract.ErrProviderRequest, "timelink response must be an object.")
	}
	if req.ActionID == "timelink.list_time_entry_required_fields" {
		items, _ := record["data"].([]any)
		fields := make([]any, 0, len(items))
		for _, item := range items {
			if text, ok := item.(string); ok {
				fields = append(fields, text)
			}
		}
		return map[string]any{"fields": fields}, nil
	}
	if route.array {
		items, ok := record["data"].([]any)
		if !ok {
			return nil, contract.Errorf(contract.ErrProviderRequest, "timelink response data array is missing.")
		}
		return map[string]any{route.resultKey: items, "pagination": timelinkPagination(record["meta"])}, nil
	}
	data, ok := record["data"].(map[string]any)
	if !ok {
		return nil, contract.Errorf(contract.ErrProviderRequest, "timelink response data object is missing.")
	}

	return map[string]any{route.resultKey: data}, nil
}

func timelinkPagination(value any) map[string]any {
	meta, _ := value.(map[string]any)
	if meta == nil {
		meta = map[string]any{}
	}
	links, _ := meta["links"].([]any)
	if links == nil {
		links = []any{}
	}
	page := map[string]any{"links": links}
	for _, key := range []string{"current_page", "from", "last_page", "path", "per_page", "to", "total"} {
		outKey := strings.ReplaceAll(key, "_", "")
		if key == "current_page" {
			outKey = "currentPage"
		} else if key == "last_page" {
			outKey = "lastPage"
		} else if key == "per_page" {
			outKey = "perPage"
		}
		page[outKey] = meta[key]
	}
	if page["currentPage"] == nil {
		page["currentPage"] = 1
	}
	if page["lastPage"] == nil {
		page["lastPage"] = 1
	}
	for _, key := range []string{"from", "to", "total", "perPage"} {
		if page[key] == nil {
			page[key] = 0
		}
	}
	if page["path"] == nil {
		page["path"] = ""
	}

	return page
}
