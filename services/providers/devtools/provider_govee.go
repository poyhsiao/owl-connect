package devtools

import (
	"app/services/contract"
	"app/services/providers"
	"context"
	"net/http"
)

const goveeAPIBaseURL = "https://openapi.api.govee.com"

type goveeExecutor struct {
	client  *http.Client
	baseURL string
}

func NewGoveeExecutor() *goveeExecutor {
	return &goveeExecutor{client: http.DefaultClient, baseURL: goveeAPIBaseURL}
}

var goveeActionSpecs = map[string]providers.ActionSpec{
	"govee.control_capability": {Method: http.MethodPost, Path: "/router/api/v1/device/control"},
	"govee.get_device_state":   {Method: http.MethodPost, Path: "/router/api/v1/device/state"},
	"govee.list_devices":       {Method: http.MethodGet, Path: "/router/api/v1/user/devices"},
	"govee.list_diy_scenes":    {Method: http.MethodPost, Path: "/router/api/v1/device/diy-scenes"},
	"govee.list_light_scenes":  {Method: http.MethodPost, Path: "/router/api/v1/device/scenes"},
}

func (e *goveeExecutor) Execute(ctx context.Context, req contract.ExecuteRequest) (any, error) {
	spec, ok := goveeActionSpecs[req.ActionID]
	if !ok {
		return nil, contract.Errorf(contract.ErrActionNotFound, "Action %s is not supported.", req.ActionID)
	}
	auth, secret, err := providers.ResolveAPIKeySecret(req.Credentials, "Govee", providers.APIKeyHeader("Govee-API-Key", ""))
	if err != nil {
		return nil, err
	}
	headers := map[string]string{auth.HeaderName: auth.HeaderValue}
	if req.ActionID == "govee.list_devices" {
		return providers.ExecuteActionSpec(ctx, e.client, e.baseURL, spec, req.Input, headers, secret)
	}
	sku, err := providers.ProviderInputString(req.Input, "sku")
	if err != nil {
		return nil, err
	}
	device, err := providers.ProviderInputString(req.Input, "device")
	if err != nil {
		return nil, err
	}
	payload := map[string]any{"sku": sku, "device": device}
	requestID := providers.ProviderOptionalString(req.Input, "requestId")
	if requestID == "" {
		requestID = providers.RandomUUID()
	}
	if req.ActionID == "govee.control_capability" {
		capType, err := providers.ProviderInputString(req.Input, "type")
		if err != nil {
			return nil, err
		}
		instance, err := providers.ProviderInputString(req.Input, "instance")
		if err != nil {
			return nil, err
		}
		value, ok := req.Input["value"]
		if !ok || value == nil {
			return nil, contract.Errorf(contract.ErrInvalidInput, "value is required.")
		}
		payload["capability"] = map[string]any{"type": capType, "instance": instance, "value": value}
	}
	return providers.ExecuteActionSpec(ctx, e.client, e.baseURL,
		providers.ActionSpec{Method: http.MethodPost, Path: spec.Path, Body: []providers.ActionField{
			{Name: "requestId", Kind: providers.ActionConst, Const: requestID},
			{Name: "payload", Kind: providers.ActionConst, Const: payload},
		}}, req.Input, headers, secret)
}
