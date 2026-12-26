package security

import (
	"context"
	"net"
	"net/http"
	"strings"

	"app/services/contract"
	"app/services/providers"
)

const iplocateDefaultBaseURL = "https://iplocate.io/api"

type iplocateExecutor struct {
	client  *http.Client
	baseURL string
}

func NewIPLocateExecutor() *iplocateExecutor {
	return &iplocateExecutor{client: http.DefaultClient, baseURL: iplocateDefaultBaseURL}
}

func (e *iplocateExecutor) Execute(ctx context.Context, req contract.ExecuteRequest) (any, error) {
	auth, apiKey, err := providers.ResolveAPIKeySecret(req.Credentials, "IPLocate", providers.APIKeyHeader("X-API-Key", ""))
	if err != nil {
		return nil, err
	}

	method, path := http.MethodGet, ""
	query := ""
	var body any
	switch action := strings.TrimPrefix(req.ActionID, "iplocate."); action {
	case "lookup_ip":
		ip, err := providers.ProviderInputString(req.Input, "ip")
		if err != nil {
			return nil, err
		}
		if net.ParseIP(strings.TrimSpace(ip)) == nil {
			return nil, contract.Errorf(contract.ErrInvalidInput, "ip must be an IPv4 or IPv6 address.")
		}
		include, err := iplocateInclude(req.Input["include"])
		if err != nil {
			return nil, err
		}
		path = "/lookup/" + providers.JSEncode(strings.TrimSpace(ip))
		if include != "" {
			query = "?include=" + providers.JSEncode(include)
		}
	case "lookup_self":
		path = "/lookup"
		include, err := iplocateInclude(req.Input["include"])
		if err != nil {
			return nil, err
		}
		if include != "" {
			query = "?include=" + providers.JSEncode(include)
		}
	case "batch_lookup":
		items, ok := req.Input["ipAddresses"].([]any)
		if !ok {
			return nil, contract.Errorf(contract.ErrInvalidInput, "ipAddresses must be an array.")
		}
		ips := make([]string, 0, len(items))
		for _, item := range items {
			ip, ok := item.(string)
			if !ok || net.ParseIP(strings.TrimSpace(ip)) == nil {
				return nil, contract.Errorf(contract.ErrInvalidInput, "ipAddresses must contain IPv4 or IPv6 addresses.")
			}
			ips = append(ips, strings.TrimSpace(ip))
		}
		method, path, body = http.MethodPost, "/batch", ips
	default:
		return nil, contract.Errorf(contract.ErrActionNotFound, "Action %s is not supported.", req.ActionID)
	}

	raw, status, err := providers.DoProviderCall(ctx, e.client, providers.ProviderCall{
		Method: method, URL: strings.TrimRight(e.baseURL, "/") + path + query,
		Headers: map[string]string{"X-API-Key": auth.HeaderValue}, Body: body,
	})
	if err != nil {
		return nil, providers.ProviderRedactError(err, apiKey)
	}
	result, err := providers.ProviderJSONObject(raw, "IPLocate")
	if err != nil {
		return nil, providers.ProviderRedactError(err, apiKey)
	}
	if status < 200 || status >= 300 {
		message := providers.ProviderStringOrEmpty(result["error"])
		if message == "" {
			message = providers.ProviderStringOrEmpty(result["message"])
		}
		if message == "" {
			message = http.StatusText(status)
		}
		return nil, providers.ProviderRedactError(providers.ProviderStatusError(status, message), apiKey)
	}
	if action := strings.TrimPrefix(req.ActionID, "iplocate."); action == "batch_lookup" {
		return map[string]any{"requestedCount": len(body.([]string)), "resultsByIp": result}, nil
	}

	return map[string]any{"result": result}, nil
}

func iplocateInclude(value any) (string, error) {
	if value == nil {
		return "", nil
	}
	items, ok := value.([]any)
	if !ok {
		return "", contract.Errorf(contract.ErrInvalidInput, "include must be an array.")
	}
	values := make([]string, 0, len(items))
	for _, item := range items {
		text, ok := item.(string)
		if !ok || strings.TrimSpace(text) == "" {
			return "", contract.Errorf(contract.ErrInvalidInput, "include must contain non-empty strings.")
		}
		values = append(values, strings.TrimSpace(text))
	}
	return strings.Join(values, ","), nil
}
