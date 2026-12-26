package security

import (
	"context"
	"net/http"
	"net/url"
	"strconv"
	"strings"

	"app/services/contract"
	"app/services/providers"
)

const (
	certSpotterMonitoringBaseURL = "https://sslmate.com/api/v3/monitoring"
	certSpotterCTSearchBaseURL   = "https://api.certspotter.com/v1"
)

type sslmateCertSpotterExecutor struct {
	client        *http.Client
	monitoringURL string
	ctSearchURL   string
}

func NewSslmateCertSpotterAPIExecutor() *sslmateCertSpotterExecutor {
	return &sslmateCertSpotterExecutor{
		client:        http.DefaultClient,
		monitoringURL: certSpotterMonitoringBaseURL,
		ctSearchURL:   certSpotterCTSearchBaseURL,
	}
}

func (e *sslmateCertSpotterExecutor) Execute(ctx context.Context, req contract.ExecuteRequest) (any, error) {
	apiKey, err := providers.ProviderAPIKey(req.Credentials, "Cert Spotter", true)
	if err != nil {
		return nil, err
	}
	input := req.Input
	if input == nil {
		input = map[string]any{}
	}
	var method, endpoint string
	var body any
	switch req.ActionID {
	case "sslmate_cert_spotter_api.list_certificate_issuances":
		domain, err := providers.ProviderInputString(input, "domain")
		if err != nil {
			return nil, err
		}
		if err := certSpotterValidateDomain(domain, false); err != nil {
			return nil, err
		}
		query := url.Values{}
		query.Set("domain", domain)
		if after := providers.ProviderOptionalString(input, "after"); after != "" {
			query.Set("after", after)
		}
		if value, ok, err := providers.ProviderOptionalBool(input, "include_subdomains"); err != nil {
			return nil, err
		} else if ok {
			query.Set("include_subdomains", strconv.FormatBool(value))
		}
		if value, ok, err := providers.ProviderOptionalBool(input, "match_wildcards"); err != nil {
			return nil, err
		} else if ok {
			query.Set("match_wildcards", strconv.FormatBool(value))
		}
		if _, present := input["expand"]; present {
			expand, err := providers.ProviderInputStrings(input, "expand")
			if err != nil {
				return nil, err
			}
			for _, item := range expand {
				query.Add("expand", item)
			}
		}
		method, endpoint = http.MethodGet, e.ctSearchURL+"/issuances?"+query.Encode()
	case "sslmate_cert_spotter_api.list_monitored_domains":
		method, endpoint = http.MethodGet, e.monitoringURL+"/monitored_domains"
	case "sslmate_cert_spotter_api.get_monitored_domain":
		name, err := certSpotterMonitoredName(input)
		if err != nil {
			return nil, err
		}
		method, endpoint = http.MethodGet, e.monitoringURL+"/monitored_domains/"+url.PathEscape(name)
	case "sslmate_cert_spotter_api.upsert_monitored_domain":
		name, err := certSpotterMonitoredName(input)
		if err != nil {
			return nil, err
		}
		method, endpoint = http.MethodPost, e.monitoringURL+"/monitored_domains/"+url.PathEscape(name)
		if enabled, ok, err := providers.ProviderOptionalBool(input, "enabled"); err != nil {
			return nil, err
		} else if ok {
			body = map[string]any{"enabled": enabled}
		}
	case "sslmate_cert_spotter_api.delete_monitored_domain":
		name, err := certSpotterMonitoredName(input)
		if err != nil {
			return nil, err
		}
		method, endpoint = http.MethodDelete, e.monitoringURL+"/monitored_domains/"+url.PathEscape(name)
	default:
		return nil, contract.Errorf(contract.ErrActionNotFound, "Action %s is not supported.", req.ActionID)
	}

	headers := map[string]string{"authorization": "Bearer " + apiKey, "accept": "application/json"}
	if body != nil {
		headers["content-type"] = "application/json"
	}
	var responseHeader http.Header
	raw, status, err := providers.DoProviderCall(ctx, e.client, providers.ProviderCall{
		Method: method, URL: endpoint, Body: body, Headers: headers, ResponseHeader: &responseHeader,
	})
	if err != nil {
		return nil, providers.ProviderRedactError(err, apiKey)
	}
	if status < 200 || status >= 300 {
		message := certSpotterErrorMessage(raw)
		if message == "" {
			message = "Cert Spotter request failed with " + strconv.Itoa(status) + "."
		}
		return nil, providers.ProviderRedactError(providers.ProviderStatusError(status, message), apiKey)
	}
	switch req.ActionID {
	case "sslmate_cert_spotter_api.list_certificate_issuances":
		items, err := providers.ProviderJSONArray(raw, "Cert Spotter issuances")
		if err != nil {
			return nil, err
		}
		out := map[string]any{"issuances": items}
		if retryAfter, err := strconv.Atoi(strings.TrimSpace(responseHeader.Get("Retry-After"))); err == nil && retryAfter >= 0 {
			out["retryAfterSeconds"] = retryAfter
		}
		return out, nil
	case "sslmate_cert_spotter_api.list_monitored_domains":
		items, err := providers.ProviderJSONArray(raw, "Cert Spotter monitored domains")
		if err != nil {
			return nil, err
		}
		return map[string]any{"domains": items}, nil
	case "sslmate_cert_spotter_api.delete_monitored_domain":
		return map[string]any{"deleted": true}, nil
	default:
		record, err := providers.ProviderJSONObject(raw, "Cert Spotter monitored domain response")
		if err != nil {
			return nil, err
		}
		return map[string]any{"domain": record}, nil
	}
}

func certSpotterMonitoredName(input map[string]any) (string, error) {
	name, err := providers.ProviderInputString(input, "name")
	if err != nil {
		return "", err
	}
	if err := certSpotterValidateDomain(name, true); err != nil {
		return "", err
	}
	return name, nil
}

func certSpotterValidateDomain(value string, allowLeadingDot bool) error {
	invalid := func(message string) error {
		return contract.Errorf(contract.ErrInvalidInput, "%s", message)
	}
	if strings.Contains(value, "://") {
		return invalid("Domain must not include a URL scheme.")
	}
	if strings.Contains(value, "/") {
		return invalid("Domain must not include path segments.")
	}
	candidate := value
	if allowLeadingDot && strings.HasPrefix(candidate, ".") {
		candidate = candidate[1:]
	}
	labels := strings.Split(candidate, ".")
	if candidate == "" || len(labels) < 2 {
		return invalid("Domain must include at least one dot-separated suffix.")
	}
	if len(candidate) > 253 {
		return invalid("Domain must not exceed 253 characters.")
	}
	for _, label := range labels {
		if label == "" || len(label) > 63 {
			return invalid("Domain labels must be 1 to 63 characters.")
		}
		if label[0] == '-' || label[len(label)-1] == '-' {
			return invalid("Domain labels must not start or end with a hyphen.")
		}
		for _, r := range label {
			if !(r >= 'a' && r <= 'z' || r >= 'A' && r <= 'Z' || r >= '0' && r <= '9' || r == '-') {
				return invalid("Domain labels may only contain letters, digits, and hyphens.")
			}
		}
	}
	return nil
}

func certSpotterErrorMessage(raw []byte) string {
	return providers.ProviderJSONErrorMessage(raw, "message", "code")
}
