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

const projectmanagerAPIBaseURL = "https://api.projectmanager.com"

type projectmanagerExecutor struct {
	client  *http.Client
	baseURL string
}

func NewProjectmanagerExecutor() *projectmanagerExecutor {
	return &projectmanagerExecutor{client: http.DefaultClient, baseURL: projectmanagerAPIBaseURL}
}

var projectmanagerActionNames = map[string]bool{
	"projectmanager.list_projects": true,
	"projectmanager.get_project":   true,
	"projectmanager.list_tasks":    true,
}

func (e *projectmanagerExecutor) Execute(ctx context.Context, req contract.ExecuteRequest) (any, error) {
	if !projectmanagerActionNames[req.ActionID] {
		return nil, contract.Errorf(contract.ErrActionNotFound, "Action %s is not supported.", req.ActionID)
	}
	auth, secret, err := providers.ResolveAPIKeySecret(req.Credentials, "ProjectManager", providers.APIKeyHeader("Authorization", "Bearer "))
	if err != nil {
		return nil, err
	}

	path := ""
	query := url.Values{}
	list := false
	switch req.ActionID {
	case "projectmanager.list_projects":
		path, list = "/api/data/projects", true
		projectmanagerOData(query, req.Input)
	case "projectmanager.list_tasks":
		path, list = "/api/data/tasks", true
		projectmanagerOData(query, req.Input)
	case "projectmanager.get_project":
		id := providers.ProviderStringOrEmpty(req.Input["projectId"])
		if strings.TrimSpace(id) == "" {
			return nil, contract.Errorf(contract.ErrInvalidInput, "projectId is required.")
		}
		path = "/api/data/projects/" + providers.JSEncode(id)
	}

	target := strings.TrimRight(e.baseURL, "/") + path
	if len(query) > 0 {
		target += "?" + query.Encode()
	}
	raw, status, err := providers.DoProviderCall(ctx, e.client, providers.ProviderCall{
		Method:  http.MethodGet,
		URL:     target,
		Headers: map[string]string{"accept": "application/json", "Authorization": auth.HeaderValue, "x-integration-name": "Oomol Connector"},
	})
	if err != nil {
		return nil, providers.ProviderRedactError(err, secret)
	}
	payload, parseErr := providers.ProviderJSONValue(raw)
	if status < 200 || status >= 300 {
		message := providers.ProviderExtractErrorMessage(raw)
		if message == "" {
			message = "ProjectManager request failed with HTTP " + strconv.Itoa(status)
		}
		return nil, providers.ProviderRedactError(providers.ProviderStatusError(status, message), secret)
	}
	if parseErr != nil {
		return nil, providers.ProviderRedactError(parseErr, secret)
	}
	if list {
		items := []any{}
		switch typed := payload.(type) {
		case []any:
			items = typed
		case map[string]any:
			for _, key := range []string{"value", "data", "results", "items"} {
				if values, ok := typed[key].([]any); ok {
					items = values
					break
				}
			}
		}
		return map[string]any{"items": items, "raw": payload}, nil
	}
	item := payload
	if record, ok := payload.(map[string]any); ok {
		for _, key := range []string{"value", "data", "result", "item"} {
			if value, ok := record[key]; ok {
				if nested, ok := value.(map[string]any); ok {
					item = nested
					break
				}
			}
		}
	}
	return map[string]any{"item": item, "raw": payload}, nil
}

func projectmanagerOData(query url.Values, input map[string]any) {
	for inputKey, queryKey := range map[string]string{
		"top": "$top", "skip": "$skip", "filter": "$filter", "orderby": "$orderby", "expand": "$expand",
	} {
		if value := providers.ProviderOptionalString(input, inputKey); value != "" {
			query.Set(queryKey, value)
		} else if number, ok, err := providers.ProviderOptionalInt(input, inputKey); err == nil && ok {
			query.Set(queryKey, strconv.Itoa(number))
		}
	}
}
