package productivity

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

const jobnimbusDefaultBaseURL = "https://app.jobnimbus.com/api1"

// JobnimbusExecutor implements the JobNimbus contacts and jobs API actions.
type JobnimbusExecutor struct {
	Client  *http.Client
	BaseURL string
}

func NewJobnimbusExecutor() *JobnimbusExecutor {
	return &JobnimbusExecutor{Client: http.DefaultClient, BaseURL: jobnimbusDefaultBaseURL}
}

func (e *JobnimbusExecutor) baseURL() string {
	if strings.TrimSpace(e.BaseURL) == "" {
		return jobnimbusDefaultBaseURL
	}
	return strings.TrimRight(e.BaseURL, "/")
}

func (e *JobnimbusExecutor) Execute(ctx context.Context, req contract.ExecuteRequest) (any, error) {
	auth, apiKey, err := providers.ResolveAPIKeySecret(req.Credentials, "JobNimbus", providers.APIKeyHeader("Authorization", "Bearer "))
	if err != nil {
		return nil, err
	}

	action := strings.TrimPrefix(req.ActionID, "jobnimbus.")
	resource, outputKey, method, err := jobnimbusAction(action)
	if err != nil {
		return nil, err
	}
	path := "/" + resource
	var id, bodyField string
	var query url.Values
	switch action {
	case "list_contacts", "list_jobs":
		query, err = jobnimbusListQuery(req.Input)
	case "get_contact", "update_contact", "get_job", "update_job":
		field := strings.TrimSuffix(resource, "s") + "Id"
		id, err = jobnimbusID(req.Input, field)
		if err == nil && action != "get_contact" && action != "get_job" {
			query, err = jobnimbusWriteQuery(req.Input)
		}
		if err == nil && (action == "update_contact" || action == "update_job") {
			bodyField = "data"
		}
	case "create_contact", "create_job":
		query, err = jobnimbusWriteQuery(req.Input)
		bodyField = "data"
	}
	if err != nil {
		return nil, err
	}
	if id != "" {
		path += "/" + id
	}

	headers := map[string]string{"Authorization": auth.HeaderValue}
	call := providers.ProviderCall{Method: method, URL: e.baseURL() + path, Headers: headers}
	if len(query) > 0 {
		call.URL += "?" + query.Encode()
	}
	if bodyField != "" {
		data, ok := req.Input[bodyField].(map[string]any)
		if !ok || len(data) == 0 {
			return nil, contract.Errorf(contract.ErrInvalidInput, "%s must be a non-empty object.", bodyField)
		}
		call.Body = data
		call.Headers["content-type"] = "application/json"
	}
	client := e.Client
	if client == nil {
		client = http.DefaultClient
	}
	raw, status, err := providers.DoProviderCall(ctx, client, call)
	if err != nil {
		return nil, providers.ProviderRedactError(err, apiKey)
	}
	payload, err := providers.ProviderJSONValue(raw)
	if err != nil {
		return nil, providers.ProviderRedactError(err, apiKey)
	}
	if status < 200 || status >= 300 {
		return nil, providers.ProviderRedactError(providers.ProviderStatusError(status, jobnimbusErrorMessage(payload)), apiKey)
	}
	if status == http.StatusNoContent || payload == nil {
		return map[string]any{outputKey: map[string]any{}}, nil
	}
	if items, ok := payload.([]any); ok {
		return map[string]any{"count": len(items), outputKey: items}, nil
	}
	record, ok := payload.(map[string]any)
	if !ok {
		return nil, contract.Errorf(contract.ErrProviderRequest, "JobNimbus response is not an object.")
	}
	if strings.HasPrefix(action, "list_") {
		results, _ := record["results"].([]any)
		if results == nil {
			results = []any{}
		}
		count := len(results)
		if n, ok := record["count"].(float64); ok {
			count = int(n)
		}
		return map[string]any{"count": count, outputKey: results}, nil
	}
	return map[string]any{outputKey: record}, nil
}

func jobnimbusAction(action string) (resource, outputKey, method string, err error) {
	switch action {
	case "list_contacts", "get_contact", "create_contact", "update_contact":
		resource, outputKey = "contacts", "contact"
	case "list_jobs", "get_job", "create_job", "update_job":
		resource, outputKey = "jobs", "job"
	default:
		return "", "", "", contract.Errorf(contract.ErrActionNotFound, "Action %s is not supported.", action)
	}
	switch action {
	case "get_contact", "get_job":
		method = http.MethodGet
	case "create_contact", "create_job":
		method = http.MethodPost
	case "update_contact", "update_job":
		method = http.MethodPut
	default:
		method = http.MethodGet
		outputKey += "s"
	}
	return resource, outputKey, method, nil
}

func jobnimbusID(input map[string]any, field string) (string, error) {
	id, err := providers.ProviderInputString(input, field)
	if err != nil {
		return "", err
	}
	if strings.ContainsAny(id, "/\\?#") || strings.Contains(id, "..") {
		return "", contract.Errorf(contract.ErrInvalidInput, "%s contains invalid path characters.", field)
	}
	return url.PathEscape(id), nil
}

func jobnimbusListQuery(input map[string]any) (url.Values, error) {
	query := url.Values{}
	if actor := providers.ProviderOptionalString(input, "actor"); actor != "" {
		query.Set("actor", actor)
	}
	if size, ok, err := providers.ProviderOptionalInt(input, "size"); err != nil {
		return nil, err
	} else if ok {
		if size < 1 || size > 1000 {
			return nil, contract.Errorf(contract.ErrInvalidInput, "size must be between 1 and 1000.")
		}
		query.Set("size", strconv.Itoa(size))
	}
	if from, ok, err := providers.ProviderOptionalInt(input, "from"); err != nil {
		return nil, err
	} else if ok {
		if from < 0 {
			return nil, contract.Errorf(contract.ErrInvalidInput, "from must be a non-negative integer.")
		}
		query.Set("from", strconv.Itoa(from))
	}
	if sortField := providers.ProviderOptionalString(input, "sortField"); sortField != "" {
		query.Set("sort_field", sortField)
	}
	if dir, ok := input["sortDirection"]; ok && dir != nil {
		text, ok := dir.(string)
		if !ok || (text != "asc" && text != "desc") {
			return nil, contract.Errorf(contract.ErrInvalidInput, "sortDirection must be asc or desc.")
		}
		query.Set("sort_direction", text)
	}
	if fields, err := jobnimbusStringList(input["fields"], "fields"); err != nil {
		return nil, err
	} else if fields != "" {
		query.Set("fields", fields)
	}
	if filter, ok := input["filter"]; ok && filter != nil {
		record, ok := filter.(map[string]any)
		if !ok {
			return nil, contract.Errorf(contract.ErrInvalidInput, "filter must be an object.")
		}
		encoded, err := json.Marshal(record)
		if err != nil {
			return nil, contract.Errorf(contract.ErrInvalidInput, "filter is not JSON serializable.")
		}
		query.Set("filter", string(encoded))
	}
	return query, nil
}

func jobnimbusWriteQuery(input map[string]any) (url.Values, error) {
	query := url.Values{}
	if actor := providers.ProviderOptionalString(input, "actor"); actor != "" {
		query.Set("actor", actor)
	}
	if bulk, ok := input["bulk"].(bool); ok {
		if bulk {
			query.Set("bulk", "true")
		} else {
			query.Set("bulk", "false")
		}
	}
	if skip, err := jobnimbusStringList(input["skip"], "skip"); err != nil {
		return nil, err
	} else if skip != "" {
		query.Set("skip", skip)
	}
	return query, nil
}

func jobnimbusStringList(value any, field string) (string, error) {
	if value == nil {
		return "", nil
	}
	items, ok := value.([]any)
	if !ok {
		return "", contract.Errorf(contract.ErrInvalidInput, "%s must be an array.", field)
	}
	parts := make([]string, 0, len(items))
	for _, item := range items {
		text, ok := item.(string)
		if !ok {
			return "", contract.Errorf(contract.ErrInvalidInput, "%s items must be strings.", field)
		}
		if trimmed := strings.TrimSpace(text); trimmed != "" {
			parts = append(parts, trimmed)
		}
	}
	return strings.Join(parts, ","), nil
}

func jobnimbusErrorMessage(payload any) string {
	record, ok := payload.(map[string]any)
	if !ok {
		if text, ok := payload.(string); ok && strings.TrimSpace(text) != "" {
			return text
		}
		return ""
	}
	for _, key := range []string{"message", "error", "errorMessage", "detail"} {
		if text, ok := record[key].(string); ok && strings.TrimSpace(text) != "" {
			return text
		}
	}
	return ""
}
