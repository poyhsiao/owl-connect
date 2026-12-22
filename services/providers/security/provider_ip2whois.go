package security

import (
	"context"
	"encoding/json"
	"net/http"
	"net/url"
	"strconv"
	"strings"

	"app/services/contract"
	"app/services/providers"
)

const (
	ip2whoisBaseURL          = "https://api.ip2whois.com"
	ip2whoisHostedDomainsURL = "https://domains.ip2whois.com"
)

type ip2whoisExecutor struct {
	client            *http.Client
	baseURL           string
	hostedDomainsBase string
}

func NewIp2whoisExecutor() *ip2whoisExecutor {
	return &ip2whoisExecutor{client: http.DefaultClient, baseURL: ip2whoisBaseURL, hostedDomainsBase: ip2whoisHostedDomainsURL}
}

func (e *ip2whoisExecutor) Execute(ctx context.Context, req contract.ExecuteRequest) (any, error) {
	switch req.ActionID {
	case "ip2whois.lookup_domain", "ip2whois.lookup_hosted_domains":
	default:
		return nil, contract.Errorf(contract.ErrActionNotFound, "Action %s is not supported.", req.ActionID)
	}

	auth, err := providers.ResolveAPIKey(req.Credentials, "IP2WHOIS", providers.APIKeyQuery("key"))
	if err != nil {
		return nil, err
	}

	endpoint, query := "", url.Values{}
	query.Set(auth.QueryName, auth.QueryValue)
	switch req.ActionID {
	case "ip2whois.lookup_domain":
		domain, err := providers.ProviderInputString(req.Input, "domain")
		if err != nil {
			return nil, err
		}
		endpoint = e.baseURL + "/v2"
		query.Set("domain", domain)
	case "ip2whois.lookup_hosted_domains":
		ip, err := providers.ProviderInputString(req.Input, "ip")
		if err != nil {
			return nil, err
		}
		endpoint = e.hostedDomainsBase + "/domains"
		query.Set("ip", ip)
		if page, ok, err := providers.ProviderOptionalInt(req.Input, "page"); err != nil {
			return nil, err
		} else if ok {
			if page < 1 {
				return nil, contract.Errorf(contract.ErrInvalidInput, "page must be at least 1.")
			}
			query.Set("page", strconv.Itoa(page))
		}
	}
	query.Set("format", "json")

	raw, status, err := providers.DoProviderCall(ctx, e.client, providers.ProviderCall{
		Method: http.MethodGet,
		URL:    endpoint + "?" + query.Encode(),
	})
	if err != nil {
		return nil, providers.ProviderRedactError(err, auth.QueryValue)
	}

	payload, err := ip2whoisPayload(raw)
	if err != nil {
		return nil, err
	}
	if code, message, ok := ip2whoisError(payload); ok {
		message = providers.ProviderRedactKey(message, auth.QueryValue)
		switch code {
		case 10001, 10002, 10003:
			return nil, providers.ProviderStatusError(http.StatusUnauthorized, message)
		case 10006, 10007, 10008:
			return nil, contract.Errorf(contract.ErrInvalidInput, "%s", message)
		default:
			return nil, providers.ProviderStatusError(http.StatusBadGateway, message)
		}
	}
	if status < 200 || status >= 300 {
		message := http.StatusText(status)
		if message == "" {
			message = "IP2WHOIS request failed"
		}
		return nil, providers.ProviderStatusError(status, message)
	}

	return payload, nil
}

func ip2whoisPayload(raw []byte) (any, error) {
	if len(strings.TrimSpace(string(raw))) == 0 {
		return nil, nil
	}
	var payload any
	if err := json.Unmarshal(raw, &payload); err != nil {
		return string(raw), nil
	}

	return payload, nil
}

func ip2whoisError(payload any) (int, string, bool) {
	object, ok := payload.(map[string]any)
	if !ok {
		return 0, "", false
	}
	errorObject, ok := object["error"].(map[string]any)
	if !ok {
		return 0, "", false
	}
	code, ok := errorObject["error_code"].(float64)
	if !ok {
		return 0, "", false
	}
	message, _ := errorObject["error_message"].(string)
	if strings.TrimSpace(message) == "" {
		return 0, "", false
	}

	return int(code), message, true
}
