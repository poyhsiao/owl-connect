package productivity

import (
	"context"
	"fmt"
	"net/http"
	"net/url"
	"strings"

	"app/services/contract"
	"app/services/providers"
)

const jazzhrDefaultBaseURL = "https://api.resumatorapi.com/v1"

type jazzhrListConfig struct {
	path      string
	outputKey string
	filters   []string
}

type jazzhrGetConfig struct {
	pathPrefix string
	idField    string
	outputKey  string
}

var jazzhrListConfigs = map[string]jazzhrListConfig{
	"list_jobs": {
		path: "/jobs", outputKey: "jobs",
		filters: []string{"title", "recruiter", "board_code", "department", "hiring_lead", "state", "city",
			"from_open_date", "to_open_date", "status", "confidential", "private"},
	},
	"list_applicants": {
		path: "/applicants", outputKey: "applicants",
		filters: []string{"name", "city", "job_id", "job_title", "recruiter_id", "apply_date",
			"from_apply_date", "to_apply_date", "status", "rating"},
	},
	"list_users": {
		path: "/users", outputKey: "users", filters: []string{"name", "email", "type"},
	},
}

var jazzhrGetConfigs = map[string]jazzhrGetConfig{
	"get_job":       {pathPrefix: "/jobs", idField: "job_id", outputKey: "job"},
	"get_applicant": {pathPrefix: "/applicants", idField: "applicant_id", outputKey: "applicant"},
	"get_user":      {pathPrefix: "/users", idField: "user_id", outputKey: "user"},
}

// JazzhrExecutor implements the JazzHR API actions.
type JazzhrExecutor struct {
	Client  *http.Client
	BaseURL string
}

func NewJazzhrExecutor() *JazzhrExecutor {
	return &JazzhrExecutor{Client: http.DefaultClient, BaseURL: jazzhrDefaultBaseURL}
}

func (e *JazzhrExecutor) baseURL() string {
	if strings.TrimSpace(e.BaseURL) == "" {
		return jazzhrDefaultBaseURL
	}
	return strings.TrimRight(e.BaseURL, "/")
}

func (e *JazzhrExecutor) Execute(ctx context.Context, req contract.ExecuteRequest) (any, error) {
	auth, apiKey, err := providers.ResolveAPIKeySecret(req.Credentials, "JazzHR", providers.APIKeyQuery("apikey"))
	if err != nil {
		return nil, err
	}

	action := strings.TrimPrefix(req.ActionID, "jazzhr.")
	if config, ok := jazzhrListConfigs[action]; ok {
		path, err := jazzhrListPath(config, req.Input)
		if err != nil {
			return nil, err
		}
		payload, err := e.request(ctx, auth.QueryValue, path)
		if err != nil {
			return nil, jazzhrRedact(err, apiKey)
		}
		items, err := jazzhrListPayload(payload, config.outputKey)
		if err != nil {
			return nil, jazzhrRedact(err, apiKey)
		}
		return map[string]any{config.outputKey: items, "raw": payload}, nil
	}
	if config, ok := jazzhrGetConfigs[action]; ok {
		id, err := jazzhrID(req.Input, config.idField)
		if err != nil {
			return nil, err
		}
		payload, err := e.request(ctx, auth.QueryValue, config.pathPrefix+"/"+id)
		if err != nil {
			return nil, jazzhrRedact(err, apiKey)
		}
		record, ok := payload.(map[string]any)
		if !ok {
			return nil, jazzhrRedact(contract.Errorf(contract.ErrProviderRequest, "JazzHR %s response was not an object.", config.outputKey), apiKey)
		}
		return map[string]any{config.outputKey: record, "raw": payload}, nil
	}

	return nil, contract.Errorf(contract.ErrActionNotFound, "Action %s is not supported.", req.ActionID)
}

func (e *JazzhrExecutor) request(ctx context.Context, apiKey, path string) (any, error) {
	client := e.Client
	if client == nil {
		client = http.DefaultClient
	}
	raw, status, err := providers.DoProviderCall(ctx, client, providers.ProviderCall{
		Method: http.MethodGet,
		URL:    e.baseURL() + path + "?apikey=" + providers.JSEncode(apiKey),
	})
	if err != nil {
		return nil, err
	}
	payload, err := providers.ProviderJSONValue(raw)
	if err != nil {
		return nil, err
	}
	if status < 200 || status >= 300 {
		return nil, providers.ProviderStatusError(status, jazzhrErrorMessage(payload))
	}
	return payload, nil
}

func jazzhrListPath(config jazzhrListConfig, input map[string]any) (string, error) {
	segments := []string{config.path}
	for _, field := range config.filters {
		value, ok := input[field]
		if !ok || value == nil {
			continue
		}
		text, err := jazzhrValueString(value)
		if err != nil {
			return "", contract.Errorf(contract.ErrInvalidInput, "%s must be a string, number or boolean.", field)
		}
		segments = append(segments, url.PathEscape(field), url.PathEscape(text))
	}
	if page, ok, err := providers.ProviderOptionalInt(input, "page"); err != nil {
		return "", err
	} else if ok {
		if page < 1 {
			return "", contract.Errorf(contract.ErrInvalidInput, "page must be a positive integer.")
		}
		segments = append(segments, "page", fmt.Sprintf("%d", page))
	}
	return strings.Join(segments, "/"), nil
}

func jazzhrID(input map[string]any, field string) (string, error) {
	id, err := providers.ProviderInputString(input, field)
	if err != nil {
		return "", err
	}
	if strings.ContainsAny(id, "/\\?#") || strings.Contains(id, "..") {
		return "", contract.Errorf(contract.ErrInvalidInput, "%s contains invalid path characters.", field)
	}
	return url.PathEscape(id), nil
}

func jazzhrValueString(value any) (string, error) {
	switch typed := value.(type) {
	case string:
		return typed, nil
	case bool:
		if typed {
			return "true", nil
		}
		return "false", nil
	case float64:
		return fmt.Sprintf("%.0f", typed), nil
	case int:
		return fmt.Sprintf("%d", typed), nil
	default:
		return "", contract.Errorf(contract.ErrInvalidInput, "invalid path filter value")
	}
}

func jazzhrListPayload(payload any, outputKey string) ([]any, error) {
	switch typed := payload.(type) {
	case []any:
		return typed, nil
	case map[string]any:
		if items, ok := typed[outputKey].([]any); ok {
			return items, nil
		}
	}
	return nil, contract.Errorf(contract.ErrProviderRequest, "JazzHR %s response was not a list.", outputKey)
}

func jazzhrRedact(err error, apiKey string) error {
	return providers.ProviderRedactError(providers.ProviderRedactError(err, apiKey), providers.JSEncode(apiKey))
}

func jazzhrErrorMessage(payload any) string {
	record, ok := payload.(map[string]any)
	if !ok {
		return ""
	}
	for _, key := range []string{"error", "message", "reason"} {
		if text, ok := record[key].(string); ok && strings.TrimSpace(text) != "" {
			return text
		}
	}
	return ""
}
