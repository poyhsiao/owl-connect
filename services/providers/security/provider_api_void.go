package security

import (
	"context"
	"encoding/json"
	"net"
	"net/http"
	"net/url"
	"strconv"
	"strings"

	"app/services/contract"
	"app/services/providers"
)

const apiVoidBaseURL = "https://api.apivoid.com"

// apiVoidExecutor implements the APIVoid reputation and verification actions.
type apiVoidExecutor struct {
	client  *http.Client
	baseURL string
}

func NewApiVoidExecutor() *apiVoidExecutor {
	return &apiVoidExecutor{client: http.DefaultClient, baseURL: apiVoidBaseURL}
}

func (e *apiVoidExecutor) Execute(ctx context.Context, req contract.ExecuteRequest) (any, error) {
	switch req.ActionID {
	case "api_void.get_account_info":
		return e.request(ctx, req, "/v2/account-info", nil)
	case "api_void.check_ip_reputation":
		ip, err := providers.ProviderInputString(req.Input, "ip")
		if err != nil {
			return nil, err
		}
		if net.ParseIP(ip) == nil {
			return nil, contract.Errorf(contract.ErrInvalidInput, "ip must be a valid IPv4 or IPv6 address.")
		}
		return e.request(ctx, req, "/v2/ip-reputation", map[string]any{
			"ip":                  ip,
			"exclude_engines":     providers.ProviderOptionalString(req.Input, "excludeEngines"),
			"spamhaus_key":        providers.ProviderOptionalString(req.Input, "spamhausKey"),
			"disable_reverse_dns": req.Input["disableReverseDns"],
		})
	case "api_void.check_domain_reputation":
		host, err := providers.ProviderInputString(req.Input, "host")
		if err != nil {
			return nil, err
		}
		return e.request(ctx, req, "/v2/domain-reputation", map[string]any{
			"host":                  host,
			"exclude_engines":       providers.ProviderOptionalString(req.Input, "excludeEngines"),
			"spamhaus_key":          providers.ProviderOptionalString(req.Input, "spamhausKey"),
			"include_domain_age":    req.Input["includeDomainAge"],
			"domain_age_cache_only": req.Input["domainAgeCacheOnly"],
		})
	case "api_void.check_url_reputation":
		target, err := apiVoidPublicURL(req.Input["url"])
		if err != nil {
			return nil, err
		}
		return e.request(ctx, req, "/v2/url-reputation", map[string]any{"url": target})
	case "api_void.verify_email":
		email := providers.ProviderOptionalString(req.Input, "email")
		domain := providers.ProviderOptionalString(req.Input, "domain")
		if (email != "") == (domain != "") {
			return nil, contract.Errorf(contract.ErrInvalidInput, "Provide exactly one of email or domain.")
		}
		return e.request(ctx, req, "/v2/email-verify", map[string]any{
			"email":  email,
			"domain": domain,
		})
	default:
		return nil, contract.Errorf(contract.ErrActionNotFound, "Action %s is not supported.", req.ActionID)
	}
}

func (e *apiVoidExecutor) request(
	ctx context.Context,
	req contract.ExecuteRequest,
	path string,
	body map[string]any,
) (any, error) {
	auth, apiKey, err := providers.ResolveAPIKeySecret(req.Credentials, "APIVoid", providers.APIKeyHeader("X-API-Key", ""))
	if err != nil {
		return nil, err
	}
	if body == nil {
		body = map[string]any{}
	}
	// Drop absent optional fields so the upstream sees only supplied parameters.
	for name, value := range body {
		if value == nil {
			delete(body, name)
		}
	}

	var responseHeader http.Header
	raw, status, err := providers.DoProviderCall(ctx, e.client, providers.ProviderCall{
		Method: http.MethodPost,
		URL:    e.baseURL + path,
		Body:   body,
		Headers: map[string]string{
			auth.HeaderName: auth.HeaderValue,
			"accept":        "application/json",
			"content-type":  "application/json",
		},
		ResponseHeader: &responseHeader,
	})
	if err != nil {
		return nil, providers.ProviderRedactError(err, apiKey)
	}

	var payload any
	if trimmed := strings.TrimSpace(string(raw)); trimmed != "" {
		if err := json.Unmarshal(raw, &payload); err != nil {
			return nil, contract.Errorf(contract.ErrProviderRequest, "APIVoid returned invalid JSON.")
		}
	}
	if status < 200 || status >= 300 {
		return nil, apiVoidStatusError(status, payload)
	}
	data, ok := payload.(map[string]any)
	if !ok {
		return nil, contract.Errorf(contract.ErrProviderRequest, "APIVoid returned an invalid JSON object.")
	}

	return map[string]any{
		"data":  data,
		"quota": apiVoidQuota(responseHeader.Get("X-Service-Quota")),
	}, nil
}

func apiVoidStatusError(status int, payload any) error {
	message := "APIVoid request failed"
	if text, ok := payload.(string); ok && strings.TrimSpace(text) != "" {
		message = strings.TrimSpace(text)
	} else if record, ok := payload.(map[string]any); ok {
		if text, ok := record["error"].(string); ok && text != "" {
			message = text
		}
	}

	switch {
	case status == http.StatusTooManyRequests:
		return providers.ProviderStatusError(http.StatusTooManyRequests, message)
	case status == http.StatusUnauthorized || status == http.StatusForbidden:
		return providers.ProviderStatusError(status, message)
	case status >= 400 && status < 500:
		return providers.ProviderStatusError(http.StatusBadRequest, message)
	case status >= 500:
		return providers.ProviderStatusError(http.StatusBadGateway, message)
	default:
		return providers.ProviderStatusError(status, message)
	}
}

// apiVoidQuota parses the X-Service-Quota header, e.g.
// "call-usage=1;available=99;reset=1700000000;overage-allowed=true".
func apiVoidQuota(raw string) any {
	if strings.TrimSpace(raw) == "" {
		return nil
	}
	quota := map[string]any{"raw": raw}
	for _, part := range strings.Split(raw, ";") {
		separator := strings.Index(part, "=")
		if separator < 0 {
			continue
		}
		key := strings.TrimSpace(part[:separator])
		value := strings.TrimSpace(part[separator+1:])
		switch key {
		case "call-usage":
			quota["callUsage"] = apiVoidInteger(value)
		case "available":
			quota["available"] = apiVoidInteger(value)
		case "reset":
			quota["reset"] = apiVoidInteger(value)
		case "overage-allowed":
			quota["overageAllowed"] = apiVoidBoolean(value)
		case "overage-enabled":
			quota["overageEnabled"] = apiVoidBoolean(value)
		case "overage-value":
			quota["overageValue"] = apiVoidInteger(value)
		case "overage-limit":
			quota["overageLimit"] = apiVoidInteger(value)
		}
	}
	// Optional entries that the header did not carry are omitted, like the reference.
	for name, value := range quota {
		if value == nil {
			delete(quota, name)
		}
	}

	return quota
}

func apiVoidInteger(value string) any {
	parsed, err := strconv.Atoi(value)
	if err != nil {
		return nil
	}

	return parsed
}

func apiVoidBoolean(value string) any {
	switch value {
	case "true":
		return true
	case "false":
		return false
	default:
		return nil
	}
}

func apiVoidPublicURL(value any) (string, error) {
	text, ok := value.(string)
	text = strings.TrimSpace(text)
	if !ok || text == "" {
		return "", contract.Errorf(contract.ErrInvalidInput, "url must be a non-empty string.")
	}
	parsed, err := url.Parse(text)
	if err != nil || parsed.Host == "" || (parsed.Scheme != "http" && parsed.Scheme != "https") {
		return "", contract.Errorf(contract.ErrInvalidInput, "url must be an absolute http(s) URL.")
	}
	if err := providers.CheckPublicProviderTarget(parsed.Hostname()); err != nil {
		return "", contract.Errorf(contract.ErrInvalidInput, "url must not target a private address.")
	}

	return parsed.String(), nil
}

// apiVoidProxy forwards caller requests to APIVoid with the connection's key.
type apiVoidProxy struct {
	forward *providers.HTTPProxyExecutor
}

func NewApiVoidProxy() *apiVoidProxy {
	return &apiVoidProxy{
		forward: &providers.HTTPProxyExecutor{
			MaxResponseBytes: contract.DefaultProxyMaxResponseBytes,
			Authorize: func(apiKey string) (string, string) {
				return "X-API-Key", apiKey
			},
			Headers: func(string) map[string]string {
				return map[string]string{"accept": "application/json", "content-type": "application/json"}
			},
		},
	}
}

func (p *apiVoidProxy) Proxy(ctx context.Context, req contract.ProxyRequest) (*contract.ProxyResponse, error) {
	apiKey, err := providers.ParseAPIKeyCredential(req.Credentials, "APIVoid")
	if err != nil {
		return nil, err
	}
	forwarded, err := json.Marshal(map[string]string{"baseUrl": apiVoidBaseURL, "apiKey": apiKey})
	if err != nil {
		return nil, contract.Errorf(contract.ErrCredentialInvalid, "The APIVoid Connection credential is invalid.")
	}
	req.Credentials = string(forwarded)

	return p.forward.Proxy(ctx, req)
}
