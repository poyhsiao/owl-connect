package finance

import (
	"context"
	"encoding/json"
	"net/http"
	"net/url"
	"strings"

	"app/services/contract"
	"app/services/providers"
)

const kaleidoDefaultBaseURL = "https://console.kaleido.io/api/v1"

var kaleidoValidAction = map[string]bool{
	"list_memberships": true, "list_consortia": true, "get_consortium": true,
	"list_environments": true, "get_environment": true, "get_environment_status": true,
	"list_nodes": true, "get_node": true, "get_node_status": true,
	"list_services": true, "get_service": true, "get_service_status": true,
}

var kaleidoAllowedHosts = map[string]bool{
	"console.kaleido.io": true, "console-eu.kaleido.io": true,
	"console-ap.kaleido.io": true, "console-ko.kaleido.io": true, "console-us1.kaleido.io": true,
}

// KaleidoExecutor implements the Kaleido consortium and environment API actions.
type KaleidoExecutor struct {
	Client  *http.Client
	BaseURL string
}

func NewKaleidoExecutor() *KaleidoExecutor {
	return &KaleidoExecutor{Client: http.DefaultClient, BaseURL: kaleidoDefaultBaseURL}
}

func (e *KaleidoExecutor) Execute(ctx context.Context, req contract.ExecuteRequest) (any, error) {
	auth, apiKey, err := providers.ResolveAPIKeySecret(req.Credentials, "Kaleido", providers.APIKeyHeader("Authorization", "Bearer "))
	if err != nil {
		return nil, err
	}
	var credential struct {
		BaseURL string `json:"baseUrl"`
	}
	_ = json.Unmarshal([]byte(req.Credentials), &credential)
	if strings.TrimSpace(credential.BaseURL) != "" {
		if _, err := kaleidoNormalizeBaseURL(credential.BaseURL); err != nil {
			return nil, err
		}
	}
	action := strings.TrimPrefix(req.ActionID, "kaleido.")
	if !kaleidoValidAction[action] {
		return nil, contract.Errorf(contract.ErrActionNotFound, "Action %s is not supported.", req.ActionID)
	}
	path, err := kaleidoPath(action, req.Input)
	if err != nil {
		return nil, err
	}
	baseURL := e.baseURL()
	if strings.TrimSpace(e.BaseURL) == "" && strings.TrimSpace(credential.BaseURL) != "" {
		baseURL = kaleidoDefaultBaseURL
		if normalized, normErr := kaleidoNormalizeBaseURL(credential.BaseURL); normErr == nil {
			baseURL = normalized
		}
	}
	client := e.Client
	if client == nil {
		client = http.DefaultClient
	}
	raw, status, err := providers.DoProviderCall(ctx, client, providers.ProviderCall{
		Method:  http.MethodGet,
		URL:     baseURL + path,
		Headers: map[string]string{"Authorization": auth.HeaderValue},
	})
	if err != nil {
		return nil, providers.ProviderRedactError(err, apiKey)
	}
	payload, err := providers.ProviderJSONValue(raw)
	if err != nil {
		return nil, providers.ProviderRedactError(err, apiKey)
	}
	if status < 200 || status >= 300 {
		return nil, providers.ProviderRedactError(providers.ProviderStatusError(status, kaleidoErrorMessage(payload)), apiKey)
	}
	return payload, nil
}

func (e *KaleidoExecutor) baseURL() string {
	if strings.TrimSpace(e.BaseURL) == "" {
		return kaleidoDefaultBaseURL
	}
	return strings.TrimRight(e.BaseURL, "/")
}

func kaleidoNormalizeBaseURL(value string) (string, error) {
	if strings.TrimSpace(value) == "" {
		return kaleidoDefaultBaseURL, nil
	}
	parsed, err := url.Parse(strings.TrimSpace(value))
	if err != nil || parsed.Scheme != "https" || parsed.User != nil || parsed.Port() != "" ||
		!kaleidoAllowedHosts[strings.ToLower(parsed.Hostname())] ||
		strings.TrimRight(parsed.Path, "/") != "/api/v1" {
		return "", contract.Errorf(contract.ErrInvalidInput, "baseUrl must be an official Kaleido API endpoint with path /api/v1.")
	}
	return "https://" + parsed.Host + "/api/v1", nil
}

func kaleidoPath(action string, input map[string]any) (string, error) {
	consortia, err := kaleidoField(input, "consortia_id")
	if action == "list_memberships" {
		return "/memberships", nil
	}
	if action == "list_consortia" {
		return "/consortia", nil
	}
	if err != nil {
		return "", err
	}
	base := "/consortia/" + consortia
	switch action {
	case "get_consortium":
		return base, nil
	case "list_environments":
		return base + "/environments", nil
	}
	environment, err := kaleidoField(input, "environment_id")
	if err != nil {
		return "", err
	}
	base += "/environments/" + environment
	switch action {
	case "get_environment":
		return base, nil
	case "get_environment_status":
		return base + "/status", nil
	case "list_nodes":
		return base + "/nodes", nil
	case "list_services":
		return base + "/services", nil
	}
	field := "node_id"
	suffix := "/nodes/"
	switch action {
	case "get_node", "get_node_status":
	case "get_service", "get_service_status":
		field, suffix = "service_id", "/services/"
	default:
		return "", contract.Errorf(contract.ErrActionNotFound, "Action %s is not supported.", action)
	}
	id, err := kaleidoField(input, field)
	if err != nil {
		return "", err
	}
	path := base + suffix + id
	if action == "get_node_status" || action == "get_service_status" {
		path += "/status"
	}
	return path, nil
}

func kaleidoField(input map[string]any, key string) (string, error) {
	value, err := providers.ProviderInputString(input, key)
	if err != nil {
		return "", err
	}
	if strings.ContainsAny(value, "/\\?#") || strings.Contains(value, "..") {
		return "", contract.Errorf(contract.ErrInvalidInput, "%s contains invalid path characters.", key)
	}
	return url.PathEscape(value), nil
}

func kaleidoErrorMessage(payload any) string {
	record, ok := payload.(map[string]any)
	if !ok {
		if text, ok := payload.(string); ok && strings.TrimSpace(text) != "" {
			return text
		}
		return ""
	}
	for _, key := range []string{"errorMessage", "message", "error"} {
		if text, ok := record[key].(string); ok && strings.TrimSpace(text) != "" {
			return text
		}
	}
	return ""
}
