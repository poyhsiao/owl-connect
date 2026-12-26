package productivity

import (
	"context"
	"net/http"
	"net/url"
	"strings"

	"app/services/contract"
	"app/services/providers"
)

const (
	sensiboAPIBaseURL   = "https://home.sensibo.com/api/v2"
	sensiboDeviceFields = "id,name,room,measurements,acState,connectionStatus,productModel"
)

type sensiboExecutor struct {
	client  *http.Client
	baseURL string
}

func NewSensiboExecutor() *sensiboExecutor {
	return &sensiboExecutor{client: http.DefaultClient, baseURL: sensiboAPIBaseURL}
}

func (e *sensiboExecutor) Execute(ctx context.Context, req contract.ExecuteRequest) (any, error) {
	action := strings.TrimPrefix(req.ActionID, "sensibo.")
	secret, err := providers.ProviderAPIKey(req.Credentials, "Sensibo", true)
	if err != nil {
		return nil, err
	}
	input := req.Input
	if input == nil {
		input = map[string]any{}
	}
	method := http.MethodGet
	path := "/users/me/pods"
	query := url.Values{}
	var body any
	switch action {
	case "list_devices":
		fields := providers.ProviderOptionalString(input, "fields")
		if fields == "" {
			fields = sensiboDeviceFields
		}
		query.Set("fields", fields)
	case "get_device":
		deviceID, err := providers.ProviderInputString(input, "device_id")
		if err != nil {
			return nil, err
		}
		path = "/pods/" + providers.JSEncode(deviceID)
		fields := providers.ProviderOptionalString(input, "fields")
		if fields == "" {
			fields = sensiboDeviceFields
		}
		query.Set("fields", fields)
	case "get_ac_states":
		deviceID, err := providers.ProviderInputString(input, "device_id")
		if err != nil {
			return nil, err
		}
		path = "/pods/" + providers.JSEncode(deviceID) + "/acStates"
		if limit, ok := providers.ProviderInteger(input["limit"]); ok {
			query.Set("limit", providers.ProviderStringValue(limit))
		}
	case "set_ac_state":
		method = http.MethodPost
		deviceID, err := providers.ProviderInputString(input, "device_id")
		if err != nil {
			return nil, err
		}
		acState, ok := input["acState"].(map[string]any)
		if !ok {
			return nil, contract.Errorf(contract.ErrInvalidInput, "acState must be an object.")
		}
		path = "/pods/" + providers.JSEncode(deviceID) + "/acStates"
		body = map[string]any{"acState": acState}
	default:
		return nil, contract.Errorf(contract.ErrActionNotFound, "Action %s is not supported.", req.ActionID)
	}
	query.Set("apiKey", secret)
	headers := map[string]string{"accept": "application/json"}
	if body != nil {
		headers["content-type"] = "application/json"
	}
	target := strings.TrimRight(e.baseURL, "/") + path + "?" + query.Encode()
	raw, status, err := providers.DoProviderCall(ctx, e.client, providers.ProviderCall{
		Method: method, URL: target, Headers: headers, Body: body,
	})
	if err != nil {
		return nil, providers.ProviderRedactError(err, secret)
	}
	payload, parseErr := providers.ProviderJSONValue(raw)
	if status < 200 || status >= 300 {
		message := providers.ProviderJSONErrorMessage(raw, "message", "error", "detail")
		if message == "" {
			message = "Sensibo request failed."
		}
		return nil, providers.ProviderRedactError(sensiboStatusError(status, message), secret)
	}
	record, ok := payload.(map[string]any)
	if parseErr != nil || !ok {
		return nil, providers.ProviderRedactError(providers.ProviderStatusError(http.StatusBadGateway, "Sensibo returned an invalid JSON response."), secret)
	}
	if action == "set_ac_state" {
		return map[string]any{"success": true}, nil
	}
	result, ok := record["result"]
	if !ok {
		return nil, providers.ProviderRedactError(providers.ProviderStatusError(http.StatusBadGateway, "Sensibo response is missing result."), secret)
	}
	switch action {
	case "list_devices":
		items, ok := result.([]any)
		if !ok {
			return nil, providers.ProviderRedactError(providers.ProviderStatusError(http.StatusBadGateway, "Sensibo result must be an array."), secret)
		}
		return map[string]any{"devices": items}, nil
	case "get_device":
		device, ok := result.(map[string]any)
		if !ok {
			return nil, providers.ProviderRedactError(providers.ProviderStatusError(http.StatusBadGateway, "Sensibo device must be an object."), secret)
		}
		return map[string]any{"device": device}, nil
	default:
		items, ok := result.([]any)
		if !ok {
			return nil, providers.ProviderRedactError(providers.ProviderStatusError(http.StatusBadGateway, "Sensibo result must be an array."), secret)
		}
		return map[string]any{"states": items}, nil
	}
}

func sensiboStatusError(status int, message string) error {
	if status == http.StatusTooManyRequests {
		return &contract.RuntimeError{Code: "rate_limited", Status: status, Message: message}
	}
	return providers.ProviderStatusError(status, message)
}
