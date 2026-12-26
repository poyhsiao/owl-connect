package devtools

import (
	"context"
	"net/http"
	"net/url"
	"strconv"

	"app/services/contract"
	"app/services/providers"
)

const phantombusterBaseURL = "https://api.phantombuster.com/api/v2"

type phantombusterExecutor struct {
	client  *http.Client
	baseURL string
}

func NewPhantombusterExecutor() *phantombusterExecutor {
	return &phantombusterExecutor{client: http.DefaultClient, baseURL: phantombusterBaseURL}
}

func (e *phantombusterExecutor) Execute(ctx context.Context, req contract.ExecuteRequest) (any, error) {
	auth, secret, err := providers.ResolveAPIKeySecret(req.Credentials, "PhantomBuster", providers.APIKeyHeader("X-Phantombuster-Key", ""))
	if err != nil {
		return nil, err
	}
	input := req.Input
	if input == nil {
		input = map[string]any{}
	}
	var method, path string
	var query url.Values
	var body map[string]any
	var wrapKey string
	switch req.ActionID {
	case "phantombuster.get_current_organization":
		method, path, wrapKey = http.MethodGet, "/orgs/fetch", "organization"
	case "phantombuster.list_agents":
		method, path, wrapKey = http.MethodGet, "/agents/fetch-all", "agents"
	case "phantombuster.get_agent":
		id, err := providers.ProviderInputString(input, "id")
		if err != nil {
			return nil, err
		}
		method, path, wrapKey = http.MethodGet, "/agents/fetch", "agent"
		query = url.Values{"id": {id}}
	case "phantombuster.launch_agent":
		id, err := providers.ProviderInputString(input, "id")
		if err != nil {
			return nil, err
		}
		method, path, wrapKey = http.MethodPost, "/agents/launch", "launch"
		body = map[string]any{"id": id}
		for _, key := range []string{"argument", "arguments", "bonusArgument", "maxInstanceCount", "internalMetadata", "userCustomMetadata", "persistedVolumeKey"} {
			if value := input[key]; value != nil {
				if key == "arguments" {
					body["argument"] = value
				} else {
					body[key] = value
				}
			}
		}
		for source, target := range map[string]string{"saveArgument": "saveArgument", "saveArguments": "saveArgument"} {
			if flag, ok, err := providers.ProviderOptionalBool(input, source); err != nil {
				return nil, err
			} else if ok {
				body[target] = flag
			}
		}
		if flag, ok, err := providers.ProviderOptionalBool(input, "manualLaunch"); err != nil {
			return nil, err
		} else if ok {
			body["manualLaunch"] = flag
		}
	case "phantombuster.stop_agent":
		id, err := providers.ProviderInputString(input, "id")
		if err != nil {
			return nil, err
		}
		method, path, wrapKey = http.MethodPost, "/agents/stop", "stop"
		body = map[string]any{"id": id}
		for _, key := range []string{"softAbort", "cascadeToAllSlaves", "dontLaunchSoon", "switchToManualLaunch"} {
			if flag, ok, err := providers.ProviderOptionalBool(input, key); err != nil {
				return nil, err
			} else if ok {
				body[key] = flag
			}
		}
	case "phantombuster.list_containers":
		agentID, err := providers.ProviderInputString(input, "agentId")
		if err != nil {
			return nil, err
		}
		method, path, query = http.MethodGet, "/containers/fetch-all", url.Values{"agentId": {agentID}}
	case "phantombuster.get_container":
		id, err := providers.ProviderInputString(input, "id")
		if err != nil {
			return nil, err
		}
		method, path, wrapKey = http.MethodGet, "/containers/fetch", "container"
		query = url.Values{"id": {id}}
	default:
		return nil, contract.Errorf(contract.ErrActionNotFound, "Action %s is not supported.", req.ActionID)
	}
	target := e.baseURL + path
	if len(query) > 0 {
		target += "?" + query.Encode()
	}
	raw, status, err := providers.DoProviderCall(ctx, e.client, providers.ProviderCall{
		Method:  method,
		URL:     target,
		Body:    body,
		Headers: map[string]string{"X-Phantombuster-Key": auth.HeaderValue},
	})
	if err != nil {
		return nil, providers.ProviderRedactAll(err, secret)
	}
	payload, _ := providers.ProviderJSONValue(raw)
	if status < 200 || status >= 300 {
		message := providers.ProviderRedactKey(phantombusterErrorMessage(payload, status), secret)
		if status == http.StatusBadRequest || status == http.StatusNotFound || status == http.StatusUnauthorized || status == http.StatusForbidden {
			return nil, contract.Errorf(contract.ErrInvalidInput, "%s", message)
		}
		return nil, providers.ProviderStatusError(status, message)
	}
	if req.ActionID == "phantombuster.list_containers" {
		if list, ok := payload.([]any); ok {
			return map[string]any{"containers": list}, nil
		}
		if record, ok := payload.(map[string]any); ok {
			result := map[string]any{"containers": providers.ProviderNullableArray(record["containers"])}
			if flag, ok := record["maxLimitReached"].(bool); ok {
				result["maxLimitReached"] = flag
			}
			return result, nil
		}
		return nil, contract.Errorf(contract.ErrProviderRequest, "invalid phantombuster list_containers response")
	}
	if wrapKey != "" {
		return map[string]any{wrapKey: payload}, nil
	}
	return payload, nil
}

func phantombusterErrorMessage(payload any, status int) string {
	if message := providers.ProviderErrorMessage(payload); message != "" {
		return message
	}
	return "phantombuster request failed with HTTP " + strconv.Itoa(status) + "."
}
