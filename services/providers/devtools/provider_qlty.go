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

const qltyAPIBaseURL = "https://api.qlty.sh"

type qltyExecutor struct {
	client  *http.Client
	baseURL string
}

func NewQltyExecutor() *qltyExecutor {
	return &qltyExecutor{client: http.DefaultClient, baseURL: qltyAPIBaseURL}
}

type qltyRoute struct {
	segments []string
	listKey  string
	query    []string
	rawKey   string
}

var qltyRoutes = map[string]qltyRoute{
	"qlty.get_authenticated_user": {segments: []string{"user"}},
	"qlty.list_workspaces":        {segments: []string{"workspaces"}, listKey: "workspaces", query: []string{"page[limit]", "page[offset]"}},
	"qlty.get_workspace":          {segments: []string{"workspaces", "{keyOrId}"}},
	"qlty.list_projects":          {segments: []string{"gh", "{ownerKeyOrId}", "projects"}, listKey: "projects", query: []string{"page[limit]", "page[offset]"}},
	"qlty.get_project":            {segments: []string{"gh", "{ownerKeyOrId}", "projects", "{keyOrId}"}},
	"qlty.list_issues":            {segments: []string{"gh", "{ownerKeyOrId}", "projects", "{projectKeyOrId}", "issues"}, listKey: "issues", query: []string{"page[limit]", "page[offset]", "category", "level", "status", "tool"}},
	"qlty.get_project_metrics":    {segments: []string{"gh", "{ownerKeyOrId}", "projects", "{projectKeyOrId}", "metrics"}, rawKey: "metrics"},
	"qlty.get_rate_limit_status":  {segments: []string{"rate_limit"}, rawKey: "resources"},
}

func (e *qltyExecutor) Execute(ctx context.Context, req contract.ExecuteRequest) (any, error) {
	route, ok := qltyRoutes[req.ActionID]
	if !ok {
		return nil, contract.Errorf(contract.ErrActionNotFound, "Action %s is not supported.", req.ActionID)
	}
	auth, secret, err := providers.ResolveAPIKeySecret(req.Credentials, "Qlty", providers.APIKeyHeader("Authorization", "Bearer "))
	if err != nil {
		return nil, err
	}
	input := req.Input
	if input == nil {
		input = map[string]any{}
	}
	parts := make([]string, 0, len(route.segments))
	for _, segment := range route.segments {
		if strings.HasPrefix(segment, "{") && strings.HasSuffix(segment, "}") {
			key := strings.Trim(segment, "{}")
			value, err := providers.ProviderInputString(input, key)
			if err != nil {
				return nil, err
			}
			if len(value) < 3 {
				return nil, contract.Errorf(contract.ErrInvalidInput, "%s must be at least 3 characters.", key)
			}
			parts = append(parts, providers.JSEncode(value))
			continue
		}
		parts = append(parts, segment)
	}
	path := "/" + strings.Join(parts, "/")
	query := url.Values{}
	for _, key := range route.query {
		value, ok := input[key]
		if !ok || value == nil {
			continue
		}
		if key == "page[limit]" || key == "page[offset]" {
			if n, ok, err := providers.ProviderOptionalInt(input, key); err == nil && ok {
				query.Set(key, strconv.Itoa(n))
			}
			continue
		}
		if key == "tool" {
			if text := strings.TrimSpace(providers.ProviderStringValue(value)); text != "" {
				query.Set(key, text)
			}
			continue
		}
		if text := providers.ProviderStringValue(value); text != "" {
			query.Set(key, text)
		}
	}
	target := e.baseURL + path
	if len(query) > 0 {
		target += "?" + query.Encode()
	}
	raw, status, err := providers.DoProviderCall(ctx, e.client, providers.ProviderCall{
		Method:  http.MethodGet,
		URL:     target,
		Headers: map[string]string{"Authorization": auth.HeaderValue, "accept": "application/json"},
	})
	if err != nil {
		return nil, providers.ProviderRedactAll(err, secret)
	}
	payload, _ := providers.ProviderJSONValue(raw)
	if status < 200 || status >= 300 {
		return nil, providers.ProviderRedactError(qltyStatusError(status, payload), secret)
	}
	record, ok := payload.(map[string]any)
	if !ok {
		return nil, contract.Errorf(contract.ErrProviderRequest, "Qlty returned an invalid response object.")
	}
	if route.listKey != "" {
		items, ok := record["data"].([]any)
		if !ok {
			return nil, contract.Errorf(contract.ErrProviderRequest, "Qlty returned invalid data.")
		}
		meta, _ := record["meta"].(map[string]any)
		hasMore, _ := meta["hasMore"].(bool)
		return map[string]any{route.listKey: items, "hasMore": hasMore, "raw": record}, nil
	}
	if route.rawKey == "metrics" {
		items, ok := record["data"].([]any)
		if !ok {
			return nil, contract.Errorf(contract.ErrProviderRequest, "Qlty returned invalid data.")
		}
		return map[string]any{"metrics": items, "raw": record}, nil
	}
	if route.rawKey == "resources" {
		resources, ok := record["resources"].(map[string]any)
		if !ok {
			return nil, contract.Errorf(contract.ErrProviderRequest, "Qlty returned invalid resources.")
		}
		return map[string]any{"resources": resources, "raw": record}, nil
	}
	return map[string]any{route.singleKey(): record, "raw": record}, nil
}

func (r qltyRoute) singleKey() string {
	if len(r.segments) == 1 && r.segments[0] == "user" {
		return "user"
	}
	if len(r.segments) > 0 && r.segments[0] == "workspaces" {
		return "workspace"
	}
	return "project"
}

func qltyStatusError(status int, payload any) error {
	message := ""
	if record, ok := payload.(map[string]any); ok {
		if errors, ok := record["errors"].([]any); ok && len(errors) > 0 {
			if first, ok := errors[0].(map[string]any); ok {
				message = providers.ProviderOptionalString(first, "detail")
				if message == "" {
					message = providers.ProviderOptionalString(first, "title")
				}
			}
		}
		if message == "" {
			message = providers.ProviderErrorMessage(record)
		}
	}
	if status == http.StatusTooManyRequests {
		return providers.ProviderStatusError(http.StatusTooManyRequests, message)
	}
	if status == http.StatusBadRequest {
		return contract.Errorf(contract.ErrInvalidInput, "%s", message)
	}
	if status == http.StatusUnauthorized || status == http.StatusForbidden || status >= 500 {
		return providers.ProviderStatusError(http.StatusBadGateway, message)
	}
	return providers.ProviderStatusError(status, message)
}
