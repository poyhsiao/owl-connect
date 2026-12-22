package security

import (
	"app/services/contract"
	"app/services/providers"
	"context"
	"net"
	"net/http"
	"net/url"
	"strconv"
)

const (
	ip2locationBaseURL        = "https://api.ip2location.io"
	ip2locationWhoisBaseURL   = "https://api.ip2whois.com"
	ip2locationDomainsBaseURL = "https://domains.ip2whois.com"
)

// ip2locationExecutor implements the IP2Location.io and IP2WHOIS actions.
type ip2locationExecutor struct {
	client     *http.Client
	baseURL    string
	whoisURL   string
	domainsURL string
}

func NewIp2locationExecutor() *ip2locationExecutor {
	return &ip2locationExecutor{
		client:     http.DefaultClient,
		baseURL:    ip2locationBaseURL,
		whoisURL:   ip2locationWhoisBaseURL,
		domainsURL: ip2locationDomainsBaseURL,
	}
}

func (e *ip2locationExecutor) Execute(ctx context.Context, req contract.ExecuteRequest) (any, error) {
	auth, err := providers.ResolveAPIKey(req.Credentials, "IP2Location.io", providers.APIKeyQuery("key"))
	if err != nil {
		return nil, err
	}

	base, path := e.baseURL, "/"
	params := url.Values{}
	switch req.ActionID {
	case "ip2location.get_ip_geolocation":
		ip, err := providers.ProviderInputString(req.Input, "ip")
		if err != nil {
			return nil, err
		}
		if net.ParseIP(ip) == nil {
			return nil, contract.Errorf(contract.ErrInvalidInput, "ip must be a valid IPv4 or IPv6 address.")
		}
		params.Set("ip", ip)
		if lang := providers.ProviderOptionalString(req.Input, "lang"); lang != "" {
			params.Set("lang", lang)
		}
	case "ip2location.get_domain_whois":
		domain, err := providers.ProviderInputString(req.Input, "domain")
		if err != nil {
			return nil, err
		}
		base, path = e.whoisURL, "/v2"
		params.Set("domain", domain)
	case "ip2location.list_hosted_domains":
		ip, err := providers.ProviderInputString(req.Input, "ip")
		if err != nil {
			return nil, err
		}
		if net.ParseIP(ip) == nil {
			return nil, contract.Errorf(contract.ErrInvalidInput, "ip must be a valid IPv4 or IPv6 address.")
		}
		base, path = e.domainsURL, "/domains"
		params.Set("ip", ip)
		if page, ok, err := providers.ProviderOptionalInt(req.Input, "page"); err != nil {
			return nil, err
		} else if ok {
			if page < 1 {
				return nil, contract.Errorf(contract.ErrInvalidInput, "page must be at least 1.")
			}
			params.Set("page", strconv.Itoa(page))
		}
	default:
		return nil, contract.Errorf(contract.ErrActionNotFound, "Action %s is not supported.", req.ActionID)
	}

	params.Set(auth.QueryName, auth.QueryValue)
	params.Set("format", "json")
	raw, status, err := providers.DoProviderCall(ctx, e.client, providers.ProviderCall{Method: http.MethodGet, URL: base + path + "?" + params.Encode()})
	if err != nil {
		return nil, providers.ProviderRedactError(err, auth.QueryValue)
	}
	payload, decodeErr := providers.ProviderJSONValue(raw)
	if decodeErr != nil {
		return nil, decodeErr
	}
	object, ok := payload.(map[string]any)
	if !ok {
		return nil, contract.Errorf(contract.ErrProviderRequest, "IP2Location.io returned an invalid response.")
	}
	if errorObject, ok := object["error"].(map[string]any); ok {
		message := providers.ProviderStringOrEmpty(errorObject["error_message"])
		return nil, providers.ProviderStatusError(status, message)
	}
	if status < 200 || status >= 300 {
		return nil, providers.ProviderStatusError(status, http.StatusText(status))
	}

	return object, nil
}
