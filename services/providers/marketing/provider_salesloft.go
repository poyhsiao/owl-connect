package marketing

import (
	"context"
	"net/http"
	"net/url"
	"strings"

	"app/services/contract"
	"app/services/providers"
)

const salesloftAPIBaseURL = "https://api.salesloft.com"

type salesloftExecutor struct {
	client  *http.Client
	baseURL string
}

func NewSalesloftExecutor() *salesloftExecutor {
	return &salesloftExecutor{client: http.DefaultClient, baseURL: salesloftAPIBaseURL}
}

type salesloftRoute struct {
	path    string
	output  string
	list    bool
	idInput bool
}

var salesloftRoutes = map[string]salesloftRoute{
	"salesloft.get_current_user": {path: "/v2/me", output: "user"},
	"salesloft.list_people":      {path: "/v2/people", output: "people", list: true},
	"salesloft.get_person":       {path: "/v2/people/", output: "person", idInput: true},
	"salesloft.list_accounts":    {path: "/v2/accounts", output: "accounts", list: true},
	"salesloft.get_account":      {path: "/v2/accounts/", output: "account", idInput: true},
	"salesloft.list_cadences":    {path: "/v2/cadences", output: "cadences", list: true},
	"salesloft.get_cadence":      {path: "/v2/cadences/", output: "cadence", idInput: true},
}

func (e *salesloftExecutor) Execute(ctx context.Context, req contract.ExecuteRequest) (any, error) {
	route, ok := salesloftRoutes[req.ActionID]
	if !ok {
		return nil, contract.Errorf(contract.ErrActionNotFound, "Action %s is not supported.", req.ActionID)
	}
	auth, secret, err := providers.ResolveAPIKeySecret(req.Credentials, "Salesloft", providers.APIKeyHeader("Authorization", "Bearer "))
	if err != nil {
		return nil, err
	}
	input := req.Input
	if input == nil {
		input = map[string]any{}
	}
	path := route.path
	if route.idInput {
		id, err := providers.ProviderInputString(input, "id")
		if err != nil {
			return nil, err
		}
		path += url.PathEscape(id)
	}
	query := url.Values{}
	if route.list {
		for key, inputKey := range map[string]string{"page": "page", "per_page": "perPage", "sort_by": "sortBy", "sort_direction": "sortDirection"} {
			if value, ok := input[inputKey]; ok && value != nil {
				query.Set(key, providers.ProviderStringValue(value))
			}
		}
		if filters, ok, err := providers.ProviderOptionalObject(input, "filters"); err != nil {
			return nil, err
		} else if ok {
			salesloftAppendQuery(query, "", filters)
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
	payload, err := providers.ProviderJSONObject(raw, "Salesloft")
	if err != nil {
		if status < 200 || status >= 300 {
			return nil, providers.ProviderRedactError(providers.ProviderUpstreamError(raw, status, secret, "Salesloft"), secret)
		}
		return nil, err
	}
	if status < 200 || status >= 300 {
		return nil, providers.ProviderRedactError(providers.ProviderUpstreamError(raw, status, secret, "Salesloft"), secret)
	}
	out := map[string]any{"metadata": payload["metadata"]}
	if route.list {
		data, ok := payload["data"].([]any)
		if !ok {
			return nil, contract.Errorf(contract.ErrProviderRequest, "Salesloft response omitted data array.")
		}
		items := make([]map[string]any, 0, len(data))
		for _, item := range data {
			record, ok := item.(map[string]any)
			if !ok {
				return nil, contract.Errorf(contract.ErrProviderRequest, "Salesloft response contained an invalid record.")
			}
			items = append(items, record)
		}
		out[route.output] = items
	} else {
		record, ok := payload["data"].(map[string]any)
		if !ok {
			return nil, contract.Errorf(contract.ErrProviderRequest, "Salesloft response omitted data object.")
		}
		out[route.output] = record
	}
	return out, nil
}

func salesloftAppendQuery(query url.Values, prefix string, values map[string]any) {
	for key, value := range values {
		if value == nil {
			continue
		}
		name := key
		if prefix != "" {
			name = prefix + "[" + key + "]"
		}
		salesloftAppendValue(query, name, value)
	}
}

func salesloftAppendValue(query url.Values, name string, value any) {
	switch typed := value.(type) {
	case map[string]any:
		salesloftAppendQuery(query, name, typed)
	case []any:
		for _, item := range typed {
			salesloftAppendValue(query, name, item)
		}
	default:
		text := providers.ProviderStringValue(value)
		if strings.TrimSpace(text) != "" {
			query.Add(name, text)
		}
	}
}
