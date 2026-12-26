package devtools

import (
	"context"
	"encoding/json"
	"net/http"
	"net/url"
	"strconv"
	"strings"

	"app/services/contract"
	"app/services/providers"
)

const kadoaDefaultBaseURL = "https://api.kadoa.com"

// KadoaExecutor implements the Kadoa v4 workflow and data API actions.
type KadoaExecutor struct {
	Client  *http.Client
	BaseURL string
}

func NewKadoaExecutor() *KadoaExecutor {
	return &KadoaExecutor{Client: http.DefaultClient, BaseURL: kadoaDefaultBaseURL}
}

func (e *KadoaExecutor) baseURL() string {
	if strings.TrimSpace(e.BaseURL) == "" {
		return kadoaDefaultBaseURL
	}
	return strings.TrimRight(e.BaseURL, "/")
}

func (e *KadoaExecutor) Execute(ctx context.Context, req contract.ExecuteRequest) (any, error) {
	auth, apiKey, err := providers.ResolveAPIKeySecret(req.Credentials, "Kadoa", providers.APIKeyHeader("x-api-key", ""))
	if err != nil {
		return nil, err
	}
	action := strings.TrimPrefix(req.ActionID, "kadoa.")
	path, query, err := kadoaRequest(action, req.Input)
	if err != nil {
		return nil, err
	}
	target := e.baseURL() + path
	if len(query) > 0 {
		target += "?" + query.Encode()
	}
	client := e.Client
	if client == nil {
		client = http.DefaultClient
	}
	raw, status, err := providers.DoProviderCall(ctx, client, providers.ProviderCall{
		Method:  http.MethodGet,
		URL:     target,
		Headers: map[string]string{"x-api-key": auth.HeaderValue},
	})
	if err != nil {
		return nil, providers.ProviderRedactError(err, apiKey)
	}
	payload, err := providers.ProviderJSONValue(raw)
	if err != nil {
		return nil, providers.ProviderRedactError(err, apiKey)
	}
	if status < 200 || status >= 300 {
		return nil, providers.ProviderRedactError(providers.ProviderStatusError(status, kadoaErrorMessage(payload)), apiKey)
	}
	if _, ok := payload.(map[string]any); !ok {
		return nil, contract.Errorf(contract.ErrProviderRequest, "Kadoa returned a non-object response.")
	}
	return payload, nil
}

func kadoaRequest(action string, input map[string]any) (string, url.Values, error) {
	query := url.Values{}
	switch action {
	case "list_workflows":
		for _, key := range []string{
			"search", "skip", "limit", "state", "runState", "displayState", "monitoring",
			"updateInterval", "scheduleType", "includeDeleted",
		} {
			if value, ok := input[key]; ok && value != nil {
				query.Set(key, kadoaStringValue(value))
			}
		}
		return "/v4/workflows", query, nil
	case "get_workflow", "get_workflow_data", "export_workflow_data":
		workflowID, err := kadoaWorkflowID(input)
		if err != nil {
			return "", nil, err
		}
		path := "/v4/workflows/" + workflowID
		switch action {
		case "get_workflow_data":
			path += "/data"
			query.Set("format", "json")
		case "export_workflow_data":
			path += "/data/export"
		}
		for _, key := range []string{"runId", "sortBy", "order", "page", "limit", "includeAnomalies"} {
			if value, ok := input[key]; ok && value != nil {
				query.Set(key, kadoaStringValue(value))
			}
		}
		if action == "export_workflow_data" {
			if value := providers.ProviderOptionalString(input, "format"); value != "" {
				query.Set("format", value)
			}
		}
		if filters, ok := input["filters"].([]any); ok {
			encoded, err := json.Marshal(filters)
			if err != nil {
				return "", nil, contract.Errorf(contract.ErrInvalidInput, "filters is not JSON serializable.")
			}
			query.Set("filters", string(encoded))
		}
		if rowIDs, ok := input["rowIds"].([]any); ok {
			parts := make([]string, 0, len(rowIDs))
			for _, item := range rowIDs {
				parts = append(parts, providers.ProviderStringValue(item))
			}
			query.Set("rowIds", strings.Join(parts, ","))
		}
		return path, query, nil
	}
	return "", nil, contract.Errorf(contract.ErrActionNotFound, "Action %s is not supported.", action)
}

func kadoaWorkflowID(input map[string]any) (string, error) {
	id, err := providers.ProviderInputString(input, "workflowId")
	if err != nil {
		return "", err
	}
	if strings.ContainsAny(id, "/\\?#") || strings.Contains(id, "..") {
		return "", contract.Errorf(contract.ErrInvalidInput, "workflowId contains invalid path characters.")
	}
	return url.PathEscape(id), nil
}

func kadoaErrorMessage(payload any) string {
	record, ok := payload.(map[string]any)
	if !ok {
		if text, ok := payload.(string); ok && strings.TrimSpace(text) != "" {
			return text
		}
		return ""
	}
	for _, key := range []string{"message", "error"} {
		switch value := record[key].(type) {
		case string:
			if strings.TrimSpace(value) != "" {
				return value
			}
		case map[string]any:
			if text, ok := value["message"].(string); ok && strings.TrimSpace(text) != "" {
				return text
			}
		}
	}
	return ""
}

func kadoaStringValue(value any) string {
	switch typed := value.(type) {
	case int:
		return strconv.Itoa(typed)
	default:
		return providers.ProviderStringValue(value)
	}
}
