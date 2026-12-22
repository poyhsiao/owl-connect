package security

import (
	"context"
	"fmt"
	"net"
	"net/http"
	"net/url"
	"strings"

	"app/services/contract"
	"app/services/providers"
)

// greyNoiseExecutor implements the GreyNoise Community API actions.
type greyNoiseExecutor struct {
	client  *http.Client
	baseURL string
}

func NewGreyNoiseExecutor() *greyNoiseExecutor {
	return &greyNoiseExecutor{client: http.DefaultClient, baseURL: "https://api.greynoise.io"}
}

func (e *greyNoiseExecutor) Execute(ctx context.Context, req contract.ExecuteRequest) (any, error) {
	if req.ActionID != "greynoise.lookup_ip" {
		return nil, contract.Errorf(contract.ErrActionNotFound, "Action %s is not supported.", req.ActionID)
	}

	value, err := providers.ProviderInputString(req.Input, "ip")
	if err != nil {
		return nil, err
	}
	ip := net.ParseIP(value)
	if ip == nil || ip.To4() == nil {
		return nil, contract.Errorf(contract.ErrInvalidInput, "ip must be an IPv4 address such as 8.8.8.8.")
	}
	address := ip.To4().String()

	raw, status, err := providers.DoProviderCall(ctx, e.client, providers.ProviderCall{
		Method: http.MethodGet,
		URL:    e.baseURL + "/v3/community/" + url.PathEscape(address),
	})
	if err != nil {
		return nil, err
	}

	if status == http.StatusNotFound {
		record, _ := providers.ProviderJSONObject(raw, "GreyNoise")
		if record["ip"] == address && record["noise"] == false && record["riot"] == false {
			if message, _ := record["message"].(string); strings.TrimSpace(message) == "" {
				record["message"] = "IP not observed scanning the internet or contained in RIOT data set."
			}

			return record, nil
		}
		message, _ := record["message"].(string)

		return nil, providers.ProviderStatusError(status, message)
	}
	if status < 200 || status >= 300 {
		record, _ := providers.ProviderJSONObject(raw, "GreyNoise")
		message, _ := record["message"].(string)
		if strings.TrimSpace(message) == "" {
			message = fmt.Sprintf("GreyNoise request failed with HTTP %d", status)
		}

		return nil, providers.ProviderStatusError(status, message)
	}

	return providers.ProviderJSONObject(raw, "GreyNoise")
}
