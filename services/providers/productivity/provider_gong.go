package productivity

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"net/http"
	"net/url"
	"strings"

	"app/services/contract"
	"app/services/providers"
)

const gongDefaultBaseURL = "https://api.gong.io"

type gongCredential struct {
	APIBaseURL      string `json:"apiBaseUrl"`
	AccessKey       string `json:"accessKey"`
	AccessKeySecret string `json:"accessKeySecret"`
}

type gongExecutor struct {
	client  *http.Client
	baseURL string
}

func NewGongExecutor() *gongExecutor {
	return &gongExecutor{client: http.DefaultClient, baseURL: gongDefaultBaseURL}
}

func (e *gongExecutor) Execute(ctx context.Context, req contract.ExecuteRequest) (any, error) {
	credential, err := readGongCredential(req.Credentials)
	if err != nil {
		return nil, err
	}
	baseURL := e.baseURL
	if credential.APIBaseURL != "" && e.baseURL == gongDefaultBaseURL {
		baseURL, err = normalizeGongBaseURL(credential.APIBaseURL)
		if err != nil {
			return nil, err
		}
	}

	var method, path string
	var query url.Values
	var body map[string]any
	input := req.Input
	switch req.ActionID {
	case "gong.list_users":
		method, path = http.MethodGet, "/v2/users"
		query = gongQuery(input, "cursor", "includeAvatars")
	case "gong.get_user":
		id, err := providers.ProviderInputString(input, "userId")
		if err != nil {
			return nil, err
		}
		method, path = http.MethodGet, "/v2/users/"+providers.JSEncode(id)
	case "gong.list_calls":
		method, path = http.MethodGet, "/v2/calls"
		query = gongQuery(input, "fromDateTime", "toDateTime", "cursor", "workspaceId")
	case "gong.get_call":
		id, err := providers.ProviderInputString(input, "callId")
		if err != nil {
			return nil, err
		}
		method, path = http.MethodGet, "/v2/calls/"+providers.JSEncode(id)
	case "gong.get_call_transcripts":
		method, path = http.MethodPost, "/v2/calls/transcript"
		filter := providers.ProviderCompactMap(providers.ProviderPickMap(input, "fromDateTime", "toDateTime", "callIds"))
		body = providers.ProviderCompactMap(map[string]any{
			"cursor": input["cursor"],
			"filter": filter,
		})
	case "gong.list_call_outcomes":
		method, path = http.MethodGet, "/v2/call-outcomes"
	default:
		return nil, contract.Errorf(contract.ErrActionNotFound, "Action %s is not supported.", req.ActionID)
	}

	target := strings.TrimRight(baseURL, "/") + path
	if len(query) > 0 {
		target += "?" + query.Encode()
	}
	call := providers.ProviderCall{Method: method, URL: target}
	call.Headers = map[string]string{
		"Authorization": "Basic " + base64.StdEncoding.EncodeToString([]byte(credential.AccessKey+":"+credential.AccessKeySecret)),
	}
	if body != nil {
		call.Body = body
	}
	raw, status, err := providers.DoProviderCall(ctx, e.client, call)
	if err != nil {
		return nil, providers.ProviderRedactError(err, credential.AccessKeySecret)
	}
	if status < 200 || status >= 300 {
		message := gongErrorMessage(raw, status)
		if status == http.StatusBadRequest || status == http.StatusNotFound {
			return nil, providers.ProviderRedactError(contract.Errorf(contract.ErrInvalidInput, "%s", message), credential.AccessKeySecret)
		}

		return nil, providers.ProviderRedactError(providers.ProviderStatusError(status, message), credential.AccessKeySecret)
	}
	if len(strings.TrimSpace(string(raw))) == 0 {
		return map[string]any{}, nil
	}
	value, err := providers.ProviderJSONValue(raw)

	return value, providers.ProviderRedactError(err, credential.AccessKeySecret)
}

func readGongCredential(raw string) (gongCredential, error) {
	var credential gongCredential
	if strings.TrimSpace(raw) == "" {
		return credential, contract.Errorf(contract.ErrCredentialInvalid, "The Gong Connection credential is required.")
	}
	if err := json.Unmarshal([]byte(raw), &credential); err != nil {
		return credential, contract.Errorf(contract.ErrCredentialInvalid, "The Gong Connection credential must be a JSON object.")
	}
	credential.APIBaseURL = strings.TrimSpace(credential.APIBaseURL)
	credential.AccessKey = strings.TrimSpace(credential.AccessKey)
	credential.AccessKeySecret = strings.TrimSpace(credential.AccessKeySecret)
	if credential.AccessKey == "" || credential.AccessKeySecret == "" {
		return credential, contract.Errorf(contract.ErrCredentialInvalid, "The Gong Connection credential needs accessKey and accessKeySecret.")
	}

	return credential, nil
}

func normalizeGongBaseURL(value string) (string, error) {
	parsed, err := url.Parse(strings.TrimSpace(value))
	if err != nil || parsed.Scheme != "https" || parsed.Host == "" {
		return "", contract.Errorf(contract.ErrCredentialInvalid, "The Gong apiBaseUrl must be a valid https URL.")
	}

	return strings.TrimRight(parsed.String(), "/"), nil
}

func gongQuery(input map[string]any, fields ...string) url.Values {
	query := url.Values{}
	for _, name := range fields {
		if value, ok := input[name]; ok && value != nil {
			query.Set(name, providers.ProviderStringValue(value))
		}
	}

	return query
}

func gongErrorMessage(raw []byte, status int) string {
	var payload map[string]any
	if err := json.Unmarshal(raw, &payload); err == nil {
		if errors, ok := payload["errors"].([]any); ok {
			for _, item := range errors {
				if text, ok := item.(string); ok && strings.TrimSpace(text) != "" {
					return strings.TrimSpace(text)
				}
			}
		}
		if text := providers.ProviderExtractErrorMessage(raw); text != "" {
			return text
		}
	}

	return fmt.Sprintf("Gong request failed with HTTP %d", status)
}
