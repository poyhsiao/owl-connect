package services

import (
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

func newIp2locationExecutor() *ip2locationExecutor {
	return &ip2locationExecutor{
		client:     http.DefaultClient,
		baseURL:    ip2locationBaseURL,
		whoisURL:   ip2locationWhoisBaseURL,
		domainsURL: ip2locationDomainsBaseURL,
	}
}

func (e *ip2locationExecutor) Execute(ctx context.Context, req ExecuteRequest) (any, error) {
	auth, err := resolveAPIKey(req.Credentials, "IP2Location.io", apiKeyQuery("key"))
	if err != nil {
		return nil, err
	}

	base, path := e.baseURL, "/"
	params := url.Values{}
	switch req.ActionID {
	case "ip2location.get_ip_geolocation":
		ip, err := providerInputString(req.Input, "ip")
		if err != nil {
			return nil, err
		}
		if net.ParseIP(ip) == nil {
			return nil, runtimeErr(ErrInvalidInput, "ip must be a valid IPv4 or IPv6 address.")
		}
		params.Set("ip", ip)
		if lang := providerOptionalString(req.Input, "lang"); lang != "" {
			params.Set("lang", lang)
		}
	case "ip2location.get_domain_whois":
		domain, err := providerInputString(req.Input, "domain")
		if err != nil {
			return nil, err
		}
		base, path = e.whoisURL, "/v2"
		params.Set("domain", domain)
	case "ip2location.list_hosted_domains":
		ip, err := providerInputString(req.Input, "ip")
		if err != nil {
			return nil, err
		}
		if net.ParseIP(ip) == nil {
			return nil, runtimeErr(ErrInvalidInput, "ip must be a valid IPv4 or IPv6 address.")
		}
		base, path = e.domainsURL, "/domains"
		params.Set("ip", ip)
		if page, ok, err := providerOptionalInt(req.Input, "page"); err != nil {
			return nil, err
		} else if ok {
			if page < 1 {
				return nil, runtimeErr(ErrInvalidInput, "page must be at least 1.")
			}
			params.Set("page", strconv.Itoa(page))
		}
	default:
		return nil, runtimeErr(ErrActionNotFound, "Action %s is not supported.", req.ActionID)
	}

	params.Set(auth.QueryName, auth.QueryValue)
	params.Set("format", "json")
	raw, status, err := doProviderCall(ctx, e.client, providerCall{Method: http.MethodGet, URL: base + path + "?" + params.Encode()})
	if err != nil {
		return nil, providerRedactError(err, auth.QueryValue)
	}
	payload, decodeErr := providerJSONValue(raw)
	if decodeErr != nil {
		return nil, decodeErr
	}
	object, ok := payload.(map[string]any)
	if !ok {
		return nil, runtimeErr(ErrProviderRequest, "IP2Location.io returned an invalid response.")
	}
	if errorObject, ok := object["error"].(map[string]any); ok {
		message := stringOrEmpty(errorObject["error_message"])
		return nil, providerStatusError(status, message)
	}
	if status < 200 || status >= 300 {
		return nil, providerStatusError(status, http.StatusText(status))
	}

	return object, nil
}
