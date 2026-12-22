package security

import (
	"context"
	"encoding/json"
	"net/http"
	"net/url"
	"strings"

	"app/services/contract"
	"app/services/providers"
)

const ip2proxyBaseURL = "https://api.ip2proxy.com"

type ip2proxyExecutor struct {
	client  *http.Client
	baseURL string
}

func NewIp2proxyExecutor() *ip2proxyExecutor {
	return &ip2proxyExecutor{client: http.DefaultClient, baseURL: ip2proxyBaseURL}
}

func (e *ip2proxyExecutor) Execute(ctx context.Context, req contract.ExecuteRequest) (any, error) {
	if req.ActionID != "ip2proxy.lookup_ip" {
		return nil, contract.Errorf(contract.ErrActionNotFound, "Action %s is not supported.", req.ActionID)
	}

	auth, err := providers.ResolveAPIKey(req.Credentials, "IP2Proxy", providers.APIKeyQuery("key"))
	if err != nil {
		return nil, err
	}
	ip, err := providers.ProviderInputString(req.Input, "ip")
	if err != nil {
		return nil, err
	}
	proxyPackage, err := providers.ProviderInputString(req.Input, "package")
	if err != nil {
		return nil, err
	}

	query := url.Values{}
	query.Set(auth.QueryName, auth.QueryValue)
	query.Set("format", "json")
	query.Set("ip", ip)
	query.Set("package", proxyPackage)

	raw, status, err := providers.DoProviderCall(ctx, e.client, providers.ProviderCall{
		Method: http.MethodGet,
		URL:    e.baseURL + "/?" + query.Encode(),
	})
	if err != nil {
		return nil, providers.ProviderRedactError(err, auth.QueryValue)
	}

	var payload any
	if len(strings.TrimSpace(string(raw))) > 0 {
		if err := json.Unmarshal(raw, &payload); err != nil {
			payload = string(raw)
		}
	}
	record, ok := payload.(map[string]any)
	if !ok {
		if status < 200 || status >= 300 {
			return nil, providers.ProviderStatusError(status, "IP2Proxy request failed.")
		}
		return nil, contract.Errorf(contract.ErrProviderRequest, "IP2Proxy returned an invalid JSON object.")
	}

	if message, _ := record["response"].(string); message != "" && message != "OK" {
		message = providers.ProviderRedactKey(message, auth.QueryValue)
		if strings.Contains(strings.ToLower(message), "api key") || strings.Contains(strings.ToLower(message), "credit") {
			return nil, providers.ProviderStatusError(http.StatusUnauthorized, message)
		}
		return nil, providers.ProviderStatusError(http.StatusBadGateway, message)
	}
	if status < 200 || status >= 300 {
		return nil, providers.ProviderStatusError(status, "IP2Proxy request failed.")
	}

	return record, nil
}
