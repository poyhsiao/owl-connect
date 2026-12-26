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

type coolifyExecutor struct {
	client       *http.Client
	baseURL      string
	allowPrivate bool
}

func NewCoolifyExecutor() *coolifyExecutor {
	return &coolifyExecutor{client: http.DefaultClient}
}

func (e *coolifyExecutor) Execute(ctx context.Context, req contract.ExecuteRequest) (any, error) {
	switch req.ActionID {
	case "coolify.list_applications", "coolify.get_application", "coolify.get_application_logs",
		"coolify.start_application", "coolify.stop_application", "coolify.restart_application",
		"coolify.list_deployments", "coolify.get_deployment", "coolify.deploy_resource":
	default:
		return nil, contract.Errorf(contract.ErrActionNotFound, "Action %s is not supported.", req.ActionID)
	}
	auth, secret, err := providers.ResolveAPIKeySecret(req.Credentials, "Coolify", providers.APIKeyHeader("Authorization", "Bearer "))
	if err != nil {
		return nil, err
	}
	base, err := coolifyResolveBaseURL(req.Credentials, e.allowPrivate || providers.AllowPrivateNetwork(), e.baseURL)
	if err != nil {
		return nil, err
	}

	method := http.MethodGet
	path := ""
	query := url.Values{}
	switch req.ActionID {
	case "coolify.list_applications":
		path = "/applications"
		if tag := providers.ProviderOptionalString(req.Input, "tag"); tag != "" {
			query.Set("tag", tag)
		}
	case "coolify.get_application", "coolify.get_application_logs", "coolify.start_application",
		"coolify.stop_application", "coolify.restart_application":
		uuid, err := providers.ProviderInputString(req.Input, "uuid")
		if err != nil {
			return nil, err
		}
		path = "/applications/" + providers.JSEncode(uuid)
		switch req.ActionID {
		case "coolify.get_application_logs":
			path += "/logs"
			if lines, ok, err := providers.ProviderOptionalInt(req.Input, "lines"); err != nil {
				return nil, err
			} else if ok {
				query.Set("lines", strconv.Itoa(lines))
			}
			if value, ok := req.Input["showTimestamps"].(bool); ok {
				query.Set("show_timestamps", strconv.FormatBool(value))
			}
		case "coolify.start_application":
			method, path = http.MethodPost, path+"/start"
			if value, ok := req.Input["force"].(bool); ok {
				query.Set("force", strconv.FormatBool(value))
			}
			if value, ok := req.Input["instantDeploy"].(bool); ok {
				query.Set("instant_deploy", strconv.FormatBool(value))
			}
		case "coolify.stop_application":
			method, path = http.MethodPost, path+"/stop"
			if value, ok := req.Input["dockerCleanup"].(bool); ok {
				query.Set("docker_cleanup", strconv.FormatBool(value))
			}
		case "coolify.restart_application":
			method, path = http.MethodPost, path+"/restart"
		}
	case "coolify.list_deployments":
		path = "/deployments"
	case "coolify.get_deployment":
		uuid, err := providers.ProviderInputString(req.Input, "uuid")
		if err != nil {
			return nil, err
		}
		path = "/deployments/" + providers.JSEncode(uuid)
	case "coolify.deploy_resource":
		method, path = http.MethodPost, "/deploy"
		uuid, err := providers.ProviderInputString(req.Input, "uuid")
		if err != nil {
			return nil, err
		}
		query.Set("uuid", uuid)
		if value, ok := req.Input["force"].(bool); ok {
			query.Set("force", strconv.FormatBool(value))
		}
	}

	target := strings.TrimRight(base, "/") + path
	if len(query) > 0 {
		target += "?" + query.Encode()
	}
	raw, status, err := providers.DoProviderCall(ctx, e.client, providers.ProviderCall{
		Method: method, URL: target, Headers: map[string]string{auth.HeaderName: auth.HeaderValue},
	})
	if err != nil {
		return nil, providers.ProviderRedactError(err, secret)
	}
	payload, message := coolifyDecode(raw, status)
	if status < 200 || status >= 300 {
		return nil, providers.ProviderStatusError(status, providers.ProviderRedactKey(message, secret))
	}
	switch req.ActionID {
	case "coolify.list_applications", "coolify.list_deployments":
		items, ok := payload.([]any)
		if !ok {
			return nil, contract.Errorf(contract.ErrProviderRequest, "Coolify response must be an array.")
		}
		key := map[string]string{
			"coolify.list_applications": "applications",
			"coolify.list_deployments":  "deployments",
		}[req.ActionID]
		return map[string]any{key: items}, nil
	case "coolify.get_application", "coolify.get_deployment", "coolify.get_application_logs":
		record, ok := payload.(map[string]any)
		if !ok {
			return nil, contract.Errorf(contract.ErrProviderRequest, "Coolify response must be an object.")
		}
		if req.ActionID == "coolify.get_application_logs" {
			return record, nil
		}
		key := map[string]string{
			"coolify.get_application": "application",
			"coolify.get_deployment":  "deployment",
		}[req.ActionID]
		return map[string]any{key: record}, nil
	default:
		record, _ := payload.(map[string]any)
		if record == nil {
			record = map[string]any{}
		}
		return record, nil
	}
}

func coolifyResolveBaseURL(credentials string, allowPrivate bool, override string) (string, error) {
	var credential struct {
		BaseURL string `json:"baseUrl"`
	}
	if err := json.Unmarshal([]byte(credentials), &credential); err != nil {
		return "", contract.Errorf(contract.ErrCredentialInvalid, "The Coolify Connection credential must be JSON with apiKey and baseUrl.")
	}
	raw := strings.TrimSpace(credential.BaseURL)
	if raw == "" {
		return "", contract.Errorf(contract.ErrCredentialInvalid, "The Coolify Connection credential needs a baseUrl.")
	}
	parsed, err := url.Parse(raw)
	if err != nil || (parsed.Scheme != "http" && parsed.Scheme != "https") || parsed.Host == "" || parsed.User != nil {
		return "", contract.Errorf(contract.ErrInvalidInput, "baseUrl must be a valid HTTP(S) URL without credentials.")
	}
	if !allowPrivate {
		if err := providers.CheckPublicProviderTarget(parsed.Hostname()); err != nil {
			return "", contract.Errorf(contract.ErrInvalidInput, "baseUrl must be a public HTTP(S) URL.")
		}
	}
	if override != "" {
		return override, nil
	}
	path := strings.TrimRight(parsed.Path, "/")
	if !strings.HasSuffix(path, "/api/v1") {
		path += "/api/v1"
	}
	return parsed.Scheme + "://" + parsed.Host + path, nil
}

func coolifyDecode(raw []byte, status int) (any, string) {
	value, err := providers.ProviderJSONValue(raw)
	if err != nil {
		if status < 200 || status >= 300 {
			return nil, strings.TrimSpace(string(raw))
		}
		return nil, "Coolify returned invalid JSON."
	}
	if record, ok := value.(map[string]any); ok {
		for _, key := range []string{"message", "error"} {
			if text, ok := record[key].(string); ok && strings.TrimSpace(text) != "" {
				return value, strings.TrimSpace(text)
			}
		}
		return value, ""
	}
	if text, ok := value.(string); ok {
		return value, strings.TrimSpace(text)
	}
	return value, ""
}
