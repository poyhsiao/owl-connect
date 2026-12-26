package devtools

import (
	"context"
	"net/http"
	"net/url"
	"strconv"
	"strings"

	"app/services/contract"
	"app/services/providers"
)

const flyBaseURL = "https://api.machines.dev/v1"

var flySignals = map[string]bool{
	"SIGHUP": true, "SIGINT": true, "SIGQUIT": true, "SIGKILL": true,
	"SIGUSR1": true, "SIGUSR2": true, "SIGTERM": true,
}

var flyMachineStates = map[string]bool{
	"started": true, "stopped": true, "suspended": true, "destroyed": true, "failed": true, "settled": true,
}

type flyExecutor struct {
	client  *http.Client
	baseURL string
}

func NewFlyExecutor() *flyExecutor {
	return &flyExecutor{client: http.DefaultClient, baseURL: flyBaseURL}
}

func (e *flyExecutor) Execute(ctx context.Context, req contract.ExecuteRequest) (any, error) {
	auth, secret, err := providers.ResolveAPIKeySecret(req.Credentials, "Fly.io", providers.APIKeyHeader("Authorization", "Bearer "))
	if err != nil {
		return nil, err
	}

	var method, path string
	var body any
	query := url.Values{}
	switch req.ActionID {
	case "fly.list_apps":
		org, err := providers.ProviderInputString(req.Input, "org_slug")
		if err != nil {
			return nil, err
		}
		method, path = http.MethodGet, "/apps"
		query.Set("org_slug", org)
		if role := providers.ProviderOptionalString(req.Input, "app_role"); role != "" {
			query.Set("app_role", role)
		}
	case "fly.get_app":
		app, err := providers.ProviderInputString(req.Input, "app_name")
		if err != nil {
			return nil, err
		}
		method, path = http.MethodGet, "/apps/"+providers.JSEncode(app)
	case "fly.list_machines":
		app, err := providers.ProviderInputString(req.Input, "app_name")
		if err != nil {
			return nil, err
		}
		method, path = http.MethodGet, "/apps/"+providers.JSEncode(app)+"/machines"
		if req.Input["include_deleted"] == true {
			query.Set("include_deleted", "true")
		}
		if req.Input["summary"] == true {
			query.Set("summary", "true")
		}
		for _, key := range []string{"region", "state"} {
			if value := providers.ProviderOptionalString(req.Input, key); value != "" {
				query.Set(key, value)
			}
		}
	case "fly.create_machine":
		app, err := providers.ProviderInputString(req.Input, "app_name")
		if err != nil {
			return nil, err
		}
		config, ok := req.Input["config"].(map[string]any)
		if !ok {
			return nil, contract.Errorf(contract.ErrInvalidInput, "config must be an object.")
		}
		method, path = http.MethodPost, "/apps/"+providers.JSEncode(app)+"/machines"
		body = map[string]any{"config": config}
		for _, key := range []string{"lease_ttl", "lsvd", "min_secrets_version", "skip_launch", "skip_secrets", "skip_service_registration"} {
			if value := req.Input[key]; value != nil {
				body.(map[string]any)[key] = value
			}
		}
		for _, key := range []string{"name", "region"} {
			if value := providers.ProviderOptionalString(req.Input, key); value != "" {
				body.(map[string]any)[key] = value
			}
		}
	case "fly.get_machine", "fly.wait_for_machine", "fly.start_machine", "fly.stop_machine", "fly.restart_machine":
		_, machinePath, err := flyMachineBase(req.Input)
		if err != nil {
			return nil, err
		}
		path = machinePath
		switch req.ActionID {
		case "fly.get_machine":
			method = http.MethodGet
		case "fly.wait_for_machine":
			method = http.MethodGet
			path += "/wait"
			for _, key := range []string{"from_event_id", "state", "version"} {
				if value := providers.ProviderOptionalString(req.Input, key); value != "" {
					if key == "state" && !flyMachineStates[value] {
						return nil, contract.Errorf(contract.ErrInvalidInput, "state is not a supported machine state.")
					}
					query.Set(key, value)
				}
			}
			if value, ok, err := providers.ProviderOptionalInt(req.Input, "timeout"); err != nil || (ok && value < 0) {
				return nil, contract.Errorf(contract.ErrInvalidInput, "timeout must be a non-negative integer.")
			} else if ok {
				query.Set("timeout", strconv.Itoa(value))
			}
		case "fly.start_machine":
			method, path = http.MethodPost, path+"/start"
		case "fly.stop_machine":
			method, path = http.MethodPost, path+"/stop"
			if signal := providers.ProviderOptionalString(req.Input, "signal"); signal != "" {
				if !flySignals[signal] {
					return nil, contract.Errorf(contract.ErrInvalidInput, "signal is not a supported signal.")
				}
				body = map[string]any{"signal": signal}
			}
			if timeout := providers.ProviderOptionalString(req.Input, "timeout"); timeout != "" {
				if body == nil {
					body = map[string]any{}
				}
				body.(map[string]any)["timeout"] = timeout
			}
		case "fly.restart_machine":
			method, path = http.MethodPost, path+"/restart"
			for _, key := range []string{"signal", "timeout"} {
				if value := providers.ProviderOptionalString(req.Input, key); value != "" {
					if key == "signal" && !flySignals[value] {
						return nil, contract.Errorf(contract.ErrInvalidInput, "signal is not a supported signal.")
					}
					query.Set(key, value)
				}
			}
		}
	default:
		return nil, contract.Errorf(contract.ErrActionNotFound, "Action %s is not supported.", req.ActionID)
	}

	target := strings.TrimRight(e.baseURL, "/") + path
	if encoded := query.Encode(); encoded != "" {
		target += "?" + encoded
	}
	raw, status, err := providers.DoProviderCall(ctx, e.client, providers.ProviderCall{
		Method:  method,
		URL:     target,
		Headers: map[string]string{"Authorization": auth.HeaderValue},
		Body:    body,
	})
	if err != nil {
		return nil, providers.ProviderRedactError(err, secret)
	}
	payload, decodeErr := providers.ProviderJSONValue(raw)
	if status < 200 || status >= 300 {
		message := flyErrorMessage(payload)
		if message == "" {
			message = "Fly.io request failed with status " + strconv.Itoa(status)
		}
		return nil, providers.ProviderStatusError(status, providers.ProviderRedactKey(message, secret))
	}
	if decodeErr != nil {
		return nil, providers.ProviderRedactError(decodeErr, secret)
	}
	switch req.ActionID {
	case "fly.start_machine", "fly.stop_machine", "fly.restart_machine":
		return map[string]any{"ok": true}, nil
	default:
		if payload == nil {
			return nil, contract.Errorf(contract.ErrProviderRequest, "Fly.io returned an empty response.")
		}
		return payload, nil
	}
}

func flyMachineBase(input map[string]any) (string, string, error) {
	app, err := providers.ProviderInputString(input, "app_name")
	if err != nil {
		return "", "", err
	}
	machine, err := providers.ProviderInputString(input, "machine_id")
	if err != nil {
		return "", "", err
	}

	return app, "/apps/" + providers.JSEncode(app) + "/machines/" + providers.JSEncode(machine), nil
}

func flyErrorMessage(payload any) string {
	if text, ok := payload.(string); ok && strings.TrimSpace(text) != "" {
		return text
	}
	object, ok := payload.(map[string]any)
	if !ok {
		return ""
	}
	for _, key := range []string{"error", "message", "details"} {
		if text, ok := object[key].(string); ok && strings.TrimSpace(text) != "" {
			return text
		}
	}

	return ""
}
