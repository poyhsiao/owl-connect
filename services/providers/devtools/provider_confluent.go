package devtools

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"net/http"
	"net/url"
	"strings"

	"app/services/contract"
	"app/services/providers"
)

const confluentAPIBaseURL = "https://api.confluent.cloud"

type confluentExecutor struct {
	client  *http.Client
	baseURL string
}

func NewConfluentExecutor() *confluentExecutor {
	return &confluentExecutor{client: http.DefaultClient, baseURL: confluentAPIBaseURL}
}

func (e *confluentExecutor) Execute(ctx context.Context, req contract.ExecuteRequest) (any, error) {
	switch req.ActionID {
	case "confluent.list_organizations", "confluent.get_organization", "confluent.list_environments",
		"confluent.get_environment", "confluent.create_environment", "confluent.update_environment",
		"confluent.delete_environment", "confluent.list_kafka_clusters", "confluent.get_kafka_cluster":
	default:
		return nil, contract.Errorf(contract.ErrActionNotFound, "Action %s is not supported.", req.ActionID)
	}

	secret, apiKeyID, err := confluentCredentials(req.Credentials)
	if err != nil {
		return nil, err
	}
	encoded := base64.StdEncoding.EncodeToString([]byte(apiKeyID + ":" + secret))
	redact := func(err error) error {
		err = providers.ProviderRedactError(err, secret)
		err = providers.ProviderRedactError(err, apiKeyID)
		return providers.ProviderRedactError(err, encoded)
	}
	redactMsg := func(message string) string {
		return providers.ProviderRedactKey(providers.ProviderRedactKey(providers.ProviderRedactKey(message, secret), apiKeyID), encoded)
	}

	method := http.MethodGet
	var path string
	query := url.Values{}
	var body map[string]any
	resource := ""
	switch req.ActionID {
	case "confluent.list_organizations":
		path, resource = "/org/v2/organizations", "organizations"
	case "confluent.get_organization":
		id, err := providers.ProviderInputString(req.Input, "organizationId")
		if err != nil {
			return nil, err
		}
		path, resource = "/org/v2/organizations/"+providers.JSEncode(id), "organization"
	case "confluent.list_environments":
		path, resource = "/org/v2/environments", "environments"
	case "confluent.get_environment":
		id, err := providers.ProviderInputString(req.Input, "environmentId")
		if err != nil {
			return nil, err
		}
		path, resource = "/org/v2/environments/"+providers.JSEncode(id), "environment"
	case "confluent.create_environment":
		method, path, resource = http.MethodPost, "/org/v2/environments", "environment"
		body, err = confluentEnvironmentBody(req.Input, true)
		if err != nil {
			return nil, err
		}
	case "confluent.update_environment":
		id, err := providers.ProviderInputString(req.Input, "environmentId")
		if err != nil {
			return nil, err
		}
		method, path, resource = http.MethodPatch, "/org/v2/environments/"+providers.JSEncode(id), "environment"
		body, err = confluentEnvironmentBody(req.Input, false)
		if err != nil {
			return nil, err
		}
		if len(body) == 0 {
			return nil, contract.Errorf(contract.ErrInvalidInput, "update_environment requires displayName or governancePackage.")
		}
	case "confluent.delete_environment":
		id, err := providers.ProviderInputString(req.Input, "environmentId")
		if err != nil {
			return nil, err
		}
		method, path = http.MethodDelete, "/org/v2/environments/"+providers.JSEncode(id)
	case "confluent.list_kafka_clusters":
		env, err := providers.ProviderInputString(req.Input, "environmentId")
		if err != nil {
			return nil, err
		}
		path, resource = "/cmk/v2/clusters", "clusters"
		query.Set("environment", env)
	case "confluent.get_kafka_cluster":
		env, err := providers.ProviderInputString(req.Input, "environmentId")
		if err != nil {
			return nil, err
		}
		id, err := providers.ProviderInputString(req.Input, "clusterId")
		if err != nil {
			return nil, err
		}
		path, resource = "/cmk/v2/clusters/"+providers.JSEncode(id), "cluster"
		query.Set("environment", env)
	}
	if resource != "" || path == "/org/v2/environments" || strings.HasPrefix(path, "/cmk/v2/clusters") {
		if size, ok, err := providers.ProviderOptionalInt(req.Input, "pageSize"); err != nil {
			return nil, err
		} else if ok {
			query.Set("page_size", providers.ProviderStringValue(size))
		}
		if token := providers.ProviderOptionalString(req.Input, "pageToken"); token != "" {
			query.Set("page_token", token)
		}
	}

	target := strings.TrimRight(e.baseURL, "/") + path
	if len(query) > 0 {
		target += "?" + query.Encode()
	}
	headers := map[string]string{"Authorization": "Basic " + encoded}
	if body != nil {
		headers["content-type"] = "application/json"
	}
	raw, status, err := providers.DoProviderCall(ctx, e.client, providers.ProviderCall{
		Method: method, URL: target, Body: body, Headers: headers,
	})
	if err != nil {
		return nil, redact(err)
	}
	payload, message := confluentDecode(raw, status)
	if status < 200 || status >= 300 {
		return nil, providers.ProviderStatusError(status, redactMsg(message))
	}
	if req.ActionID == "confluent.delete_environment" {
		return map[string]any{"deleted": true}, nil
	}
	if resource == "" {
		return nil, contract.Errorf(contract.ErrProviderRequest, "Confluent response must be a JSON object.")
	}
	switch resource {
	case "organizations", "environments", "clusters":
		record, ok := payload.(map[string]any)
		if !ok {
			return nil, contract.Errorf(contract.ErrProviderRequest, "Confluent %s response must be a JSON object.", resource)
		}
		items, ok := record["data"].([]any)
		if !ok {
			return nil, contract.Errorf(contract.ErrProviderRequest, "Confluent %s response has no data array.", resource)
		}
		result := make([]any, 0, len(items))
		for _, item := range items {
			if _, ok := item.(map[string]any); !ok {
				return nil, contract.Errorf(contract.ErrProviderRequest, "Confluent %s item must be an object.", resource)
			}
			result = append(result, item)
		}
		return map[string]any{resource: result, "pagination": confluentPagination(record["metadata"])}, nil
	default:
		if _, ok := payload.(map[string]any); !ok {
			return nil, contract.Errorf(contract.ErrProviderRequest, "Confluent %s response must be a JSON object.", resource)
		}
		return map[string]any{resource: payload}, nil
	}
}

func confluentCredentials(credentials string) (string, string, error) {
	secret, err := providers.ParseAPIKeyCredential(credentials, "Confluent")
	if err != nil {
		return "", "", err
	}
	var extra struct {
		APIKeyID string `json:"apiKeyId"`
	}
	if err := json.Unmarshal([]byte(credentials), &extra); err != nil {
		return "", "", contract.Errorf(contract.ErrCredentialInvalid, "The Confluent Connection credential must be JSON with apiKey and apiKeyId.")
	}
	apiKeyID := strings.TrimSpace(extra.APIKeyID)
	if apiKeyID == "" {
		return "", "", contract.Errorf(contract.ErrCredentialInvalid, "The Confluent Connection credential needs an apiKeyId.")
	}
	return secret, apiKeyID, nil
}

func confluentEnvironmentBody(input map[string]any, required bool) (map[string]any, error) {
	body := map[string]any{}
	if value := providers.ProviderOptionalString(input, "displayName"); value != "" {
		body["display_name"] = value
	} else if required {
		return nil, contract.Errorf(contract.ErrInvalidInput, "displayName must be a non-empty string.")
	}
	if value := providers.ProviderOptionalString(input, "governancePackage"); value != "" {
		body["stream_governance_config"] = map[string]any{"package": value}
	}
	return body, nil
}

func confluentPagination(value any) map[string]any {
	record, _ := value.(map[string]any)
	if record == nil {
		record = map[string]any{}
	}
	first := confluentNullableString(record["first"])
	last := confluentNullableString(record["last"])
	previous := confluentNullableString(record["prev"])
	next, _ := confluentTrimmedString(record["next"])
	out := map[string]any{
		"first":         first,
		"last":          last,
		"previous":      previous,
		"next":          next,
		"nextPageToken": nil,
		"totalSize":     record["total_size"],
	}
	if next != "" {
		if parsed, err := url.Parse(next); err == nil {
			out["nextPageToken"] = parsed.Query().Get("page_token")
		}
	}
	return out
}

func confluentNullableString(value any) any {
	text, ok := confluentTrimmedString(value)
	if !ok {
		return nil
	}
	return text
}

func confluentTrimmedString(value any) (string, bool) {
	text, ok := value.(string)
	if !ok {
		return "", false
	}
	text = strings.TrimSpace(text)
	if text == "" {
		return "", false
	}
	return text, true
}

func confluentDecode(raw []byte, status int) (any, string) {
	value, err := providers.ProviderJSONValue(raw)
	if err != nil {
		if status < 200 || status >= 300 {
			return nil, strings.TrimSpace(string(raw))
		}
		return nil, "Confluent returned invalid JSON."
	}
	if record, ok := value.(map[string]any); ok {
		if errorObj, ok := record["error"].(map[string]any); ok {
			if text, ok := errorObj["message"].(string); ok && strings.TrimSpace(text) != "" {
				return value, strings.TrimSpace(text)
			}
		}
		if text, ok := record["message"].(string); ok && strings.TrimSpace(text) != "" {
			return value, strings.TrimSpace(text)
		}
		return value, ""
	}
	if text, ok := value.(string); ok {
		return value, strings.TrimSpace(text)
	}
	return value, ""
}
