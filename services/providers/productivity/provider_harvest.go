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

const harvestAPIBaseURL = "https://api.harvestapp.com"

type HarvestRoute struct {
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

var harvestRequiredFields = map[string][]string{
	"harvest.create_time_entry":             []string{"projectId", "taskId", "spentDate"},
	"harvest.delete_time_entry":             []string{"timeEntryId"},
	"harvest.get_client":                    []string{"clientId"},
	"harvest.get_current_user":              nil,
	"harvest.get_project":                   []string{"projectId"},
	"harvest.get_task":                      []string{"taskId"},
	"harvest.get_time_entry":                []string{"timeEntryId"},
	"harvest.list_clients":                  nil,
	"harvest.list_project_task_assignments": []string{"projectId"},
	"harvest.list_projects":                 nil,
	"harvest.list_tasks":                    nil,
	"harvest.list_time_entries":             nil,
	"harvest.restart_time_entry":            []string{"timeEntryId"},
	"harvest.stop_time_entry":               []string{"timeEntryId"},
	"harvest.update_time_entry":             []string{"timeEntryId"},
}

var harvestRoutes = map[string]HarvestRoute{
	"harvest.create_time_entry": {
		Method:        "POST",
		Path:          "/v2/time_entries",
		Body:          []string{"projectId", "taskId", "spentDate", "hours", "hoursDecimal", "durationSeconds", "notes", "isRunning", "billable"},
		ExtraRequired: []string{"projectId", "taskId", "spentDate"},
	},
	"harvest.delete_time_entry": {
		Method: "DELETE",
		Path:   "/v2/time_entries/{timeEntryId}",
		PathMap: map[string]string{
			"{timeEntryId}": "timeEntryId",
		},
		ExtraRequired: []string{"timeEntryId"},
	},
	"harvest.get_client": {
		Method: "GET",
		Path:   "/v2/clients/{clientId}",
		PathMap: map[string]string{
			"{clientId}": "clientId",
		},
		ExtraRequired: []string{"clientId"},
	},
	"harvest.get_current_user": {
		Method: "GET",
		Path:   "/v2/users/me",
	},
	"harvest.get_project": {
		Method: "GET",
		Path:   "/v2/projects/{projectId}",
		PathMap: map[string]string{
			"{projectId}": "projectId",
		},
		ExtraRequired: []string{"projectId"},
	},
	"harvest.get_task": {
		Method: "GET",
		Path:   "/v2/tasks/{taskId}",
		PathMap: map[string]string{
			"{taskId}": "taskId",
		},
		ExtraRequired: []string{"taskId"},
	},
	"harvest.get_time_entry": {
		Method: "GET",
		Path:   "/v2/time_entries/{timeEntryId}",
		PathMap: map[string]string{
			"{timeEntryId}": "timeEntryId",
		},
		ExtraRequired: []string{"timeEntryId"},
	},
	"harvest.list_clients": {
		Method: "GET",
		Path:   "/v2/clients",
		Query:  []string{"page", "per_page"},
	},
	"harvest.list_project_task_assignments": {
		Method: "GET",
		Path:   "/v2/projects/{projectId}/task_assignments",
		PathMap: map[string]string{
			"{projectId}": "projectId",
		},
		Query:         []string{"page", "per_page"},
		ExtraRequired: []string{"projectId"},
	},
	"harvest.list_projects": {
		Method: "GET",
		Path:   "/v2/projects",
		Query:  []string{"page", "per_page", "client_id", "is_active"},
	},
	"harvest.list_tasks": {
		Method: "GET",
		Path:   "/v2/tasks",
		Query:  []string{"page", "per_page", "is_active"},
	},
	"harvest.list_time_entries": {
		Method: "GET",
		Path:   "/v2/time_entries",
		Query:  []string{"page", "per_page", "from", "to", "project_id", "task_id", "user_id", "client_id"},
	},
	"harvest.restart_time_entry": {
		Method: "PATCH",
		Path:   "/v2/time_entries/{timeEntryId}/restart",
		PathMap: map[string]string{
			"{timeEntryId}": "timeEntryId",
		},
		ExtraRequired: []string{"timeEntryId"},
	},
	"harvest.stop_time_entry": {
		Method: "PATCH",
		Path:   "/v2/time_entries/{timeEntryId}/stop",
		PathMap: map[string]string{
			"{timeEntryId}": "timeEntryId",
		},
		ExtraRequired: []string{"timeEntryId"},
	},
	"harvest.update_time_entry": {
		Method: "PATCH",
		Path:   "/v2/time_entries/{timeEntryId}",
		PathMap: map[string]string{
			"{timeEntryId}": "timeEntryId",
		},
		Body:          []string{"projectId", "taskId", "spentDate", "hours", "hoursDecimal", "durationSeconds", "notes", "isRunning", "billable"},
		ExtraRequired: []string{"timeEntryId"},
	},
}

type HarvestExecutor struct {
	client  *http.Client
	baseURL string
}

func NewHarvestExecutor() *HarvestExecutor {
	return &HarvestExecutor{client: http.DefaultClient, baseURL: harvestAPIBaseURL}
}

func (e *HarvestExecutor) Execute(ctx context.Context, req contract.ExecuteRequest) (any, error) {
	route, ok := harvestRoutes[req.ActionID]
	if !ok {
		return nil, contract.Errorf(contract.ErrActionNotFound, "Action %s is not supported.", req.ActionID)
	}
	credential, err := providers.ReadOAuth2Credential(req.Credentials, "Harvest")
	if err != nil {
		return nil, err
	}
	secrets := credential.Secrets()
	tokenEndpoint := ""
	if credential.TokenURL != "" {
		tokenEndpoint = credential.TokenURL
	}
	token, err := providers.OAuth2AccessToken(ctx, e.client, "Harvest", providers.OAuth2TokenExchange{
		URL: tokenEndpoint,
	}, credential)
	if err != nil {
		return nil, err
	}

	input := req.Input
	if input == nil {
		input = map[string]any{}
	}
	for _, field := range harvestRequiredFields[req.ActionID] {
		if err := harvestRequireField(input, field); err != nil {
			return nil, err
		}
	}
	for _, field := range route.ExtraRequired {
		if err := harvestRequireField(input, field); err != nil {
			return nil, err
		}
	}

	path := route.Path

	for _, key := range route.PathKeys {
		value, err := harvestPathValue(input, key)
		if err != nil {
			return nil, err
		}
		path = strings.ReplaceAll(path, "{"+key+"}", value)
	}
	for segment, key := range route.PathMap {
		value, err := harvestPathValue(input, key)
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
	headers := map[string]string{"accept": "application/json", "authorization": "Bearer " + token}
	headers["harvest-account-id"] = ""

	body, err := harvestBuildBody(input, route)
	if err != nil {
		return nil, providers.ProviderRedactAll(err, secrets...)
	}

	if body != nil {
		headers["content-type"] = "application/json"
	}
	raw, status, err := providers.DoProviderCall(ctx, e.client, providers.ProviderCall{
		Method: method, URL: target, Headers: headers, Body: body,
	})
	if err != nil {
		return nil, providers.ProviderRedactAll(err, secrets...)
	}
	payload, parseErr := providers.ProviderJSONValue(raw)
	if status < 200 || status >= 300 {
		return nil, providers.ProviderRedactAll(providers.ProviderUpstreamError(raw, status, "", "Harvest"), secrets...)
	}
	if parseErr != nil {
		if len(strings.TrimSpace(string(raw))) == 0 {
			return map[string]any{}, nil
		}
		return nil, providers.ProviderRedactAll(contract.Errorf(contract.ErrProviderRequest, "Harvest"+" returned invalid JSON."), secrets...)
	}
	if route.OutputKey != "" {
		record, ok := payload.(map[string]any)
		if !ok {
			return nil, providers.ProviderRedactAll(providers.ProviderStatusError(http.StatusBadGateway, "Harvest"+" returned invalid JSON."), secrets...)
		}
		payload = record[route.OutputKey]
	}

	return payload, nil
}

func harvestBuildBody(input map[string]any, route HarvestRoute) (any, error) {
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

func harvestRequireField(input map[string]any, name string) error {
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

func harvestPathValue(input map[string]any, name string) (string, error) {
	if err := harvestRequireField(input, name); err != nil {
		return "", err
	}
	return strings.ReplaceAll(url.QueryEscape(providers.ProviderStringValue(input[name])), "+", "%20"), nil
}
