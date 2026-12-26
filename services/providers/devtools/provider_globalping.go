package devtools

import (
	"app/services/contract"
	"app/services/providers"
	"context"
	"net/http"
)

const globalpingAPIBaseURL = "https://api.globalping.io"

type globalpingExecutor struct {
	client  *http.Client
	baseURL string
}

func NewGlobalpingExecutor() *globalpingExecutor {
	return &globalpingExecutor{client: http.DefaultClient, baseURL: globalpingAPIBaseURL}
}

var globalpingActionSpecs = map[string]providers.ActionSpec{
	"globalping.create_measurement": {Method: http.MethodPost, Path: "/v1/measurements", Body: []providers.ActionField{{Name: "type", Input: "type", Required: true, Enum: []string{"ping", "traceroute", "dns", "mtr", "http"}}, {Name: "target", Input: "target", Required: true}, {Name: "in_progress_updates", Input: "in_progress_updates", Kind: providers.ActionBool}, {Name: "locations", Input: "locations", Kind: providers.ActionRaw}, {Name: "limit", Input: "limit", Kind: providers.ActionInt}, {Name: "measurement_options", Input: "measurement_options", Kind: providers.ActionObject}}},
	"globalping.get_limits":         {Method: http.MethodGet, Path: "/v1/limits"},
	"globalping.get_measurement":    {Method: http.MethodGet, Path: "/v1/measurements/{measurement_id}"},
	"globalping.list_probes":        {Method: http.MethodGet, Path: "/v1/probes"},
}

func (e *globalpingExecutor) Execute(ctx context.Context, req contract.ExecuteRequest) (any, error) {
	spec, ok := globalpingActionSpecs[req.ActionID]
	if !ok {
		return nil, contract.Errorf(contract.ErrActionNotFound, "Action %s is not supported.", req.ActionID)
	}
	auth, secret, err := providers.ResolveAPIKeySecret(req.Credentials, "Globalping", providers.APIKeyHeader("Authorization", "Bearer "))
	if err != nil {
		return nil, err
	}
	headers := map[string]string{auth.HeaderName: auth.HeaderValue}
	if req.ActionID == "globalping.create_measurement" {
		if input, ok := req.Input["measurement_options"].(map[string]any); ok {
			allowed := globalpingMeasurementOptionKeys(req.Input["type"])
			if len(allowed) > 0 {
				for key := range input {
					if !allowed[key] {
						return nil, contract.Errorf(contract.ErrInvalidInput, "measurement_options.%s is not allowed for this measurement type.", key)
					}
				}
			}
		}
	}
	return providers.ExecuteActionSpec(ctx, e.client, e.baseURL, spec, req.Input, headers, secret)

}

func globalpingMeasurementOptionKeys(measurementType any) map[string]bool {
	switch measurementType {
	case "ping", "mtr":
		return map[string]bool{"packets": true, "protocol": true, "port": true, "ip_version": true}
	case "traceroute":
		return map[string]bool{"protocol": true, "port": true, "ip_version": true}
	case "dns":
		return map[string]bool{"query": true, "resolver": true, "protocol": true, "port": true, "ip_version": true, "trace": true}
	case "http":
		return map[string]bool{"request": true, "resolver": true, "protocol": true, "port": true, "ip_version": true}
	default:
		return nil
	}
}
