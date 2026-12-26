package comms

import (
	"context"
	"encoding/json"
	"net/http"
	"net/url"
	"sort"
	"strconv"
	"strings"

	"app/services/contract"
	"app/services/providers"
)

const pushsaferAPIBaseURL = "https://www.pushsafer.com"

type pushsaferExecutor struct {
	client  *http.Client
	baseURL string
}

func NewPushsaferExecutor() *pushsaferExecutor {
	return &pushsaferExecutor{client: http.DefaultClient, baseURL: pushsaferAPIBaseURL}
}

type pushsaferCredential struct {
	APIKey   string `json:"apiKey"`
	Username string `json:"username"`
}

var pushsaferActions = map[string]bool{
	"pushsafer.send_message": true,
	"pushsafer.list_devices": true,
	"pushsafer.list_groups":  true,
}

func (e *pushsaferExecutor) Execute(ctx context.Context, req contract.ExecuteRequest) (any, error) {
	if !pushsaferActions[req.ActionID] {
		return nil, contract.Errorf(contract.ErrActionNotFound, "Action %s is not supported.", req.ActionID)
	}
	var credential pushsaferCredential
	if err := json.Unmarshal([]byte(req.Credentials), &credential); err != nil ||
		strings.TrimSpace(credential.APIKey) == "" || strings.TrimSpace(credential.Username) == "" {
		return nil, contract.Errorf(contract.ErrCredentialInvalid, "The Pushsafer Connection credential needs an apiKey and username.")
	}
	apiKey, username := strings.TrimSpace(credential.APIKey), strings.TrimSpace(credential.Username)

	params := url.Values{}
	params.Set("k", apiKey)
	path := "/api"
	switch req.ActionID {
	case "pushsafer.send_message":
		if _, err := providers.ProviderInputString(req.Input, "message"); err != nil {
			return nil, err
		}
		pushsaferStringParam(params, "m", req.Input, "message")
		pushsaferStringParam(params, "t", req.Input, "title")
		pushsaferStringParam(params, "d", req.Input, "target")
		pushsaferStringParam(params, "c", req.Input, "iconColor")
		pushsaferStringParam(params, "u", req.Input, "url")
		pushsaferStringParam(params, "ut", req.Input, "urlTitle")
		for inputKey, param := range map[string]string{
			"sound": "s", "vibration": "v", "icon": "i", "timeToLive": "l", "priority": "pr",
		} {
			if value, ok, err := providers.ProviderOptionalInt(req.Input, inputKey); err != nil {
				return nil, err
			} else if ok {
				params.Set(param, strconv.Itoa(value))
			}
		}
	case "pushsafer.list_devices":
		path = "/api-d"
		params.Set("u", username)
	case "pushsafer.list_groups":
		path = "/api-g"
		params.Set("u", username)
	}

	raw, status, err := providers.DoProviderCall(ctx, e.client, providers.ProviderCall{
		Method: http.MethodPost,
		URL:    e.baseURL + path,
		Form:   params,
	})
	if err != nil {
		return nil, providers.ProviderRedactAll(err, apiKey, username)
	}
	payload, parseErr := providers.ProviderJSONValue(raw)
	if status == http.StatusTooManyRequests || status == 280 {
		return nil, providers.ProviderRedactError(providers.ProviderStatusError(http.StatusTooManyRequests, providers.ProviderErrorMessage(payload)), apiKey)
	}
	if status != http.StatusOK {
		message := providers.ProviderErrorMessage(payload)
		return nil, providers.ProviderRedactError(providers.ProviderStatusError(status, message), apiKey)
	}
	if parseErr != nil {
		return nil, contract.Errorf(contract.ErrProviderRequest, "Pushsafer returned invalid JSON.")
	}
	record, ok := payload.(map[string]any)
	if !ok {
		return nil, contract.Errorf(contract.ErrProviderRequest, "Pushsafer returned an invalid response object.")
	}
	if statusValue, _ := record["status"].(float64); statusValue != 1 {
		message := providers.ProviderErrorMessage(record)
		if message == "" {
			message = "Pushsafer rejected the request."
		}
		return nil, providers.ProviderRedactError(providers.ProviderStatusError(http.StatusBadGateway, message), apiKey)
	}

	switch req.ActionID {
	case "pushsafer.send_message":
		success, ok := record["success"].(string)
		if !ok {
			return nil, contract.Errorf(contract.ErrProviderRequest, "Pushsafer returned an invalid success field.")
		}
		available, ok := providers.ProviderInteger(record["available"])
		if !ok {
			return nil, contract.Errorf(contract.ErrProviderRequest, "Pushsafer returned an invalid available field.")
		}
		deliveries, err := pushsaferDeliveries(record["message_ids"])
		if err != nil {
			return nil, err
		}
		return map[string]any{"success": success, "availableCalls": available, "deliveries": deliveries}, nil
	case "pushsafer.list_devices":
		devices, ok := record["devices"].(map[string]any)
		if !ok {
			return nil, contract.Errorf(contract.ErrProviderRequest, "Pushsafer returned an invalid devices field.")
		}
		ids := make([]string, 0, len(devices))
		for id := range devices {
			ids = append(ids, id)
		}
		sort.Strings(ids)
		out := make([]map[string]string, 0, len(devices))
		for _, id := range ids {
			text, ok := devices[id].(string)
			if !ok {
				return nil, contract.Errorf(contract.ErrProviderRequest, "Pushsafer returned an invalid device name.")
			}
			out = append(out, map[string]string{"id": id, "name": text})
		}
		return map[string]any{"devices": out}, nil
	default:
		groups, ok := record["groups"].(map[string]any)
		if !ok {
			return nil, contract.Errorf(contract.ErrProviderRequest, "Pushsafer returned an invalid groups field.")
		}
		out := make([]map[string]any, 0, len(groups))
		for id, value := range groups {
			group, ok := value.(map[string]any)
			if !ok {
				return nil, contract.Errorf(contract.ErrProviderRequest, "Pushsafer returned an invalid group.")
			}
			name, ok := group["name"].(string)
			if !ok {
				return nil, contract.Errorf(contract.ErrProviderRequest, "Pushsafer returned an invalid group name.")
			}
			var deviceIDs []string
			if rawIDs, ok := group["devices"].(string); ok {
				for _, item := range strings.Split(rawIDs, "|") {
					if trimmed := strings.TrimSpace(item); trimmed != "" {
						deviceIDs = append(deviceIDs, trimmed)
					}
				}
			}
			if deviceIDs == nil {
				deviceIDs = []string{}
			}
			out = append(out, map[string]any{"id": id, "name": name, "deviceIds": deviceIDs})
		}
		return map[string]any{"groups": out}, nil
	}
}

func pushsaferStringParam(params url.Values, param string, input map[string]any, key string) {
	if value := providers.ProviderOptionalString(input, key); value != "" {
		params.Set(param, value)
	}
}

func pushsaferDeliveries(value any) ([]map[string]string, error) {
	raw, ok := value.(string)
	if !ok || raw == "" {
		return []map[string]string{}, nil
	}
	out := make([]map[string]string, 0)
	for _, entry := range strings.Split(raw, ",") {
		parts := strings.Split(entry, ":")
		if len(parts) != 2 || parts[0] == "" || parts[1] == "" {
			return nil, contract.Errorf(contract.ErrProviderRequest, "Pushsafer returned an invalid message_ids field.")
		}
		out = append(out, map[string]string{"messageId": parts[0], "deviceId": parts[1]})
	}
	return out, nil
}
