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

var sonarcloudAllowedBaseURLs = map[string]bool{
	"https://sonarcloud.io/api": true,
	"https://sonarqube.us/api":  true,
}

type sonarcloudCredential struct {
	APIKey     string `json:"apiKey"`
	APIBaseURL string `json:"apiBaseUrl"`
}

type sonarcloudExecutor struct {
	client  *http.Client
	baseURL string
}

func NewSonarcloudExecutor() *sonarcloudExecutor {
	return &sonarcloudExecutor{client: http.DefaultClient, baseURL: "https://sonarcloud.io/api"}
}

func (e *sonarcloudExecutor) Execute(ctx context.Context, req contract.ExecuteRequest) (any, error) {
	var credential sonarcloudCredential
	if err := json.Unmarshal([]byte(req.Credentials), &credential); err != nil {
		return nil, contract.Errorf(contract.ErrCredentialInvalid, "The SonarQube Cloud Connection credential must be JSON with an apiKey.")
	}
	apiKey := strings.TrimSpace(credential.APIKey)
	if apiKey == "" {
		return nil, contract.Errorf(contract.ErrCredentialInvalid, "The SonarQube Cloud Connection credential needs an apiKey.")
	}
	baseURL := "https://sonarcloud.io/api"
	if raw := strings.TrimSpace(credential.APIBaseURL); raw != "" {
		parsed, err := url.Parse(raw)
		if err != nil || parsed.Scheme != "https" || parsed.RawQuery != "" || parsed.Fragment != "" || parsed.User != nil {
			return nil, contract.Errorf(contract.ErrInvalidInput, "Unsupported SonarQube Cloud API Base URL: %s", raw)
		}
		normalized := parsed.Scheme + "://" + parsed.Host + strings.TrimRight(parsed.Path, "/")
		if !sonarcloudAllowedBaseURLs[normalized] {
			return nil, contract.Errorf(contract.ErrInvalidInput, "Unsupported SonarQube Cloud API Base URL: %s", raw)
		}
		baseURL = normalized
	}
	if e.baseURL != "" {
		baseURL = e.baseURL
	}

	input := req.Input
	if input == nil {
		input = map[string]any{}
	}
	action := strings.TrimPrefix(req.ActionID, "sonarcloud.")
	query := url.Values{}
	var path, key string
	switch action {
	case "list_projects":
		path, key = "/projects/search", "projects"
		org, err := providers.ProviderInputString(input, "organization")
		if err != nil {
			return nil, err
		}
		query.Set("organization", org)
		sonarcloudOptionalQuery(query, input, map[string]string{"query": "q", "analyzedBefore": "analyzedBefore"})
		if err := sonarcloudArrayQuery(query, input, map[string]string{"projectKeys": "projects"}); err != nil {
			return nil, err
		}
		if value, exists := input["provisionedOnly"].(bool); exists {
			query.Set("onProvisionedOnly", strconv.FormatBool(value))
		}
		sonarcloudPaging(query, input)
	case "search_issues":
		path, key = "/issues/search", "issues"
		if input["branch"] != nil && input["pullRequest"] != nil {
			return nil, contract.Errorf(contract.ErrInvalidInput, "branch and pullRequest cannot be used together")
		}
		keys, err := sonarcloudRequiredList(input, "projectKeys")
		if err != nil {
			return nil, err
		}
		query.Set("componentKeys", keys)
		sonarcloudOptionalQuery(query, input, map[string]string{
			"branch": "branch", "pullRequest": "pullRequest", "createdAfter": "createdAfter", "createdBefore": "createdBefore",
		})
		if err := sonarcloudArrayQuery(query, input, map[string]string{
			"issueStatuses": "issueStatuses", "impactSeverities": "impactSeverities",
			"softwareQualities": "impactSoftwareQualities", "assignees": "assignees",
			"languages": "languages", "tags": "tags",
		}); err != nil {
			return nil, err
		}
		for inputKey, upstream := range map[string]string{"assigned": "assigned", "resolved": "resolved"} {
			if value, exists := input[inputKey].(bool); exists {
				query.Set(upstream, strconv.FormatBool(value))
			}
		}
		sonarcloudPaging(query, input)
	case "get_component_measures":
		path = "/measures/component"
		if input["branch"] != nil && input["pullRequest"] != nil {
			return nil, contract.Errorf(contract.ErrInvalidInput, "branch and pullRequest cannot be used together")
		}
		component, err := providers.ProviderInputString(input, "componentKey")
		if err != nil {
			return nil, err
		}
		metrics, err := sonarcloudRequiredList(input, "metricKeys")
		if err != nil {
			return nil, err
		}
		query.Set("component", component)
		query.Set("metricKeys", metrics)
		sonarcloudOptionalQuery(query, input, map[string]string{"branch": "branch", "pullRequest": "pullRequest"})
		if value, exists := input["includeMetricDetails"].(bool); exists && value {
			query.Set("additionalFields", "metrics,periods")
		}
	default:
		return nil, contract.Errorf(contract.ErrActionNotFound, "Action %s is not supported.", req.ActionID)
	}

	target := strings.TrimRight(baseURL, "/") + path + "?" + query.Encode()
	raw, status, err := providers.DoProviderCall(ctx, e.client, providers.ProviderCall{
		Method:  http.MethodGet,
		URL:     target,
		Headers: map[string]string{"Authorization": "Bearer " + apiKey},
	})
	if err != nil {
		return nil, providers.ProviderRedactError(err, apiKey)
	}
	payload, parseErr := providers.ProviderJSONValue(raw)
	if status < 200 || status >= 300 {
		message := sonarcloudErrorMessage(payload)
		if message == "" {
			message = "SonarQube Cloud request failed with HTTP " + strconv.Itoa(status)
		}
		return nil, providers.ProviderRedactError(providers.ProviderStatusError(status, message), apiKey)
	}
	if parseErr != nil {
		return nil, providers.ProviderRedactError(parseErr, apiKey)
	}
	record, ok := payload.(map[string]any)
	if !ok {
		return nil, contract.Errorf(contract.ErrProviderRequest, "SonarQube Cloud returned an invalid response")
	}
	if action == "get_component_measures" {
		return record, nil
	}
	paging, _ := record["paging"].(map[string]any)
	if paging == nil {
		paging = map[string]any{}
	}
	items, _ := record[key].([]any)
	if action == "list_projects" {
		items, _ = record["components"].([]any)
	}
	return map[string]any{"paging": paging, key: items}, nil
}

func sonarcloudRequiredList(input map[string]any, name string) (string, error) {
	items, ok, err := providers.ProviderStringList(input, name)
	if err != nil || !ok || len(items) == 0 {
		return "", contract.Errorf(contract.ErrInvalidInput, "%s must be a non-empty string array", name)
	}
	return strings.Join(items, ","), nil
}

func sonarcloudArrayQuery(query url.Values, input map[string]any, names map[string]string) error {
	for inputKey, upstream := range names {
		if input[inputKey] == nil {
			continue
		}
		value, err := sonarcloudRequiredList(input, inputKey)
		if err != nil {
			return err
		}
		query.Set(upstream, value)
	}
	return nil
}

func sonarcloudOptionalQuery(query url.Values, input map[string]any, names map[string]string) {
	for inputKey, upstream := range names {
		if value := providers.ProviderOptionalString(input, inputKey); strings.TrimSpace(value) != "" {
			query.Set(upstream, value)
		}
	}
}

func sonarcloudPaging(query url.Values, input map[string]any) {
	for inputKey, upstream := range map[string]string{"page": "p", "pageSize": "ps"} {
		if value, ok, err := providers.ProviderOptionalInt(input, inputKey); err == nil && ok {
			query.Set(upstream, strconv.Itoa(value))
		}
	}
}

func sonarcloudErrorMessage(payload any) string {
	record, ok := payload.(map[string]any)
	if !ok {
		if text, ok := payload.(string); ok && strings.TrimSpace(text) != "" {
			return strings.TrimSpace(text)
		}
		return ""
	}
	for _, key := range []string{"message", "msg", "error"} {
		if text, ok := record[key].(string); ok && strings.TrimSpace(text) != "" {
			return strings.TrimSpace(text)
		}
	}
	if errors, ok := record["errors"].([]any); ok && len(errors) > 0 {
		if entry, ok := errors[0].(map[string]any); ok {
			for _, key := range []string{"msg", "message"} {
				if text, ok := entry[key].(string); ok && strings.TrimSpace(text) != "" {
					return strings.TrimSpace(text)
				}
			}
		}
		if text, ok := errors[0].(string); ok && strings.TrimSpace(text) != "" {
			return strings.TrimSpace(text)
		}
	}
	return ""
}
