package services

import (
	"context"
	"fmt"
	"net"
	"net/http"
	"net/url"
	"strings"

	"app/services/contract"
)

// greyNoiseExecutor implements the GreyNoise Community API actions.
type greyNoiseExecutor struct {
	client  *http.Client
	baseURL string
}

func newGreyNoiseExecutor() *greyNoiseExecutor {
	return &greyNoiseExecutor{client: http.DefaultClient, baseURL: "https://api.greynoise.io"}
}

func (e *greyNoiseExecutor) Execute(ctx context.Context, req contract.ExecuteRequest) (any, error) {
	if req.ActionID != "greynoise.lookup_ip" {
		return nil, contract.Errorf(contract.ErrActionNotFound, "Action %s is not supported.", req.ActionID)
	}

	value, err := providerInputString(req.Input, "ip")
	if err != nil {
		return nil, err
	}
	ip := net.ParseIP(value)
	if ip == nil || ip.To4() == nil {
		return nil, contract.Errorf(contract.ErrInvalidInput, "ip must be an IPv4 address such as 8.8.8.8.")
	}
	address := ip.To4().String()

	raw, status, err := doProviderCall(ctx, e.client, providerCall{
		Method: http.MethodGet,
		URL:    e.baseURL + "/v3/community/" + url.PathEscape(address),
	})
	if err != nil {
		return nil, err
	}

	if status == http.StatusNotFound {
		record, _ := providerJSONObject(raw, "GreyNoise")
		if record["ip"] == address && record["noise"] == false && record["riot"] == false {
			if message, _ := record["message"].(string); strings.TrimSpace(message) == "" {
				record["message"] = "IP not observed scanning the internet or contained in RIOT data set."
			}

			return record, nil
		}
		message, _ := record["message"].(string)

		return nil, providerStatusError(status, message)
	}
	if status < 200 || status >= 300 {
		record, _ := providerJSONObject(raw, "GreyNoise")
		message, _ := record["message"].(string)
		if strings.TrimSpace(message) == "" {
			message = fmt.Sprintf("GreyNoise request failed with HTTP %d", status)
		}

		return nil, providerStatusError(status, message)
	}

	return providerJSONObject(raw, "GreyNoise")
}
