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

const rollbarAPIBaseURL = "https://api.rollbar.com/api/1"

type rollbarExecutor struct {
	client  *http.Client
	baseURL string
}

func NewRollbarExecutor() *rollbarExecutor {
	return &rollbarExecutor{client: http.DefaultClient, baseURL: rollbarAPIBaseURL}
}

type rollbarRoute struct {
	path    string
	idKey   string
	suffix  string
	listKey string
	query   map[string]string
	arrays  map[string]string
}

var rollbarRoutes = map[string]rollbarRoute{
	"rollbar.get_project": {
		path: "/project/", idKey: "projectId",
	},
	"rollbar.list_items": {
		path: "/items", listKey: "items",
		query: map[string]string{
			"assignedUser": "assigned_user", "assignedTeam": "assigned_team", "environment": "environment",
			"framework": "framework", "itemIds": "ids", "level": "level", "page": "page",
			"query": "query", "status": "status", "isSnoozed": "is_snoozed",
		},
		arrays: map[string]string{
			"assignedTeam": "assigned_team", "environment": "environment", "framework": "framework",
			"itemIds": "ids", "level": "level", "status": "status",
		},
	},
	"rollbar.get_item": {path: "/item/", idKey: "itemId"},
	"rollbar.list_item_occurrences": {
		path: "/item/", idKey: "itemId", listKey: "occurrences", suffix: "/instances",
		query: map[string]string{"lastId": "lastId", "page": "page", "limit": "limit"},
	},
	"rollbar.get_occurrence":    {path: "/instance/", idKey: "occurrenceId"},
	"rollbar.list_environments": {path: "/environments", listKey: "environments", query: map[string]string{"page": "page", "limit": "limit"}},
	"rollbar.list_deploys":      {path: "/deploys", listKey: "deploys", query: map[string]string{"page": "page", "limit": "limit"}},
	"rollbar.get_deploy":        {path: "/deploy/", idKey: "deployId"},
}

func (e *rollbarExecutor) Execute(ctx context.Context, req contract.ExecuteRequest) (any, error) {
	route, ok := rollbarRoutes[req.ActionID]
	if !ok {
		return nil, contract.Errorf(contract.ErrActionNotFound, "Action %s is not supported.", req.ActionID)
	}
	auth, secret, err := providers.ResolveAPIKeySecret(req.Credentials, "Rollbar", providers.APIKeyHeader("X-Rollbar-Access-Token", ""))
	if err != nil {
		return nil, err
	}
	input := req.Input
	if input == nil {
		input = map[string]any{}
	}
	path := route.path
	if route.idKey != "" {
		id, err := providers.ProviderRequiredInt(input, route.idKey)
		if err != nil {
			return nil, err
		}
		path += strconv.Itoa(id)
	}
	path += route.suffix
	query := url.Values{}
	for inputKey, queryKey := range route.query {
		value, exists := input[inputKey]
		if !exists || value == nil {
			continue
		}
		if _, isArray := route.arrays[inputKey]; isArray {
			var items []string
			switch typed := value.(type) {
			case []any:
				for _, item := range typed {
					items = append(items, providers.ProviderStringValue(item))
				}
			case []string:
				items = typed
			default:
				return nil, contract.Errorf(contract.ErrInvalidInput, "%s must be an array.", inputKey)
			}
			for _, item := range items {
				if strings.TrimSpace(item) != "" {
					query.Add(queryKey, item)
				}
			}
			continue
		}
		switch typed := value.(type) {
		case bool:
			query.Set(queryKey, strconv.FormatBool(typed))
		case string:
			if strings.TrimSpace(typed) != "" {
				query.Set(queryKey, typed)
			}
		case int:
			query.Set(queryKey, strconv.Itoa(typed))
		case float64:
			query.Set(queryKey, strconv.FormatFloat(typed, 'f', -1, 64))
		default:
			return nil, contract.Errorf(contract.ErrInvalidInput, "%s must be a scalar.", inputKey)
		}
	}
	raw, status, err := providers.DoProviderCall(ctx, e.client, providers.ProviderCall{
		Method:  http.MethodGet,
		URL:     providers.ProviderURL(e.baseURL, path, query),
		Headers: map[string]string{auth.HeaderName: auth.HeaderValue},
	})
	if err != nil {
		return nil, providers.ProviderRedactError(err, secret)
	}
	payload, err := providers.ProviderJSONObject(raw, "Rollbar")
	if err != nil {
		if status < 200 || status >= 300 {
			return nil, providers.ProviderRedactError(providers.ProviderUpstreamError(raw, status, secret, "Rollbar"), secret)
		}
		return nil, err
	}
	if status < 200 || status >= 300 {
		return nil, providers.ProviderRedactError(providers.ProviderUpstreamError(raw, status, secret, "Rollbar"), secret)
	}
	result, ok := payload["result"].(map[string]any)
	if !ok {
		return nil, contract.Errorf(contract.ErrProviderRequest, "Rollbar response omitted result.")
	}
	switch req.ActionID {
	case "rollbar.get_project":
		return map[string]any{"project": result}, nil
	case "rollbar.get_item":
		return map[string]any{"item": result}, nil
	case "rollbar.get_occurrence":
		return map[string]any{"occurrence": result}, nil
	case "rollbar.get_deploy":
		return map[string]any{"deploy": result}, nil
	default:
		sourceKey := route.listKey
		if sourceKey == "occurrences" {
			sourceKey = "instances"
		}
		items, _ := result[sourceKey].([]any)
		out := make([]map[string]any, 0, len(items))
		for _, item := range items {
			entry, ok := item.(map[string]any)
			if !ok {
				return nil, contract.Errorf(contract.ErrProviderRequest, "Rollbar returned an invalid list item.")
			}
			out = append(out, entry)
		}
		response := map[string]any{route.listKey: out, "page": result["page"]}
		if route.listKey == "items" {
			response["totalCount"] = result["total_count"]
		}
		return response, nil
	}
}
