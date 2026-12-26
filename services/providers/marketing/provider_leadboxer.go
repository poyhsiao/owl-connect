package marketing

import (
	"context"
	"net"
	"net/http"
	"net/url"
	"strings"

	"app/services/contract"
	"app/services/providers"
)

const leadboxerAPIBaseURL = "https://api.leadboxer.com"

// leadboxerExecutor implements the LeadBoxer IP and domain lookup actions.
type leadboxerExecutor struct {
	client  *http.Client
	baseURL string
}

func NewLeadboxerExecutor() *leadboxerExecutor {
	return &leadboxerExecutor{client: http.DefaultClient, baseURL: leadboxerAPIBaseURL}
}

func (e *leadboxerExecutor) Execute(ctx context.Context, req contract.ExecuteRequest) (any, error) {
	auth, secret, err := providers.ResolveAPIKeySecret(req.Credentials, "LeadBoxer", providers.APIKeyHeader("x-api-key", ""))
	if err != nil {
		return nil, err
	}

	var path, field, value string
	switch req.ActionID {
	case "leadboxer.lookup_ip":
		path, field = "/v1/ip-lookup", "ip"
		value, err = providers.ProviderInputString(req.Input, "ip")
		if err == nil && !isLeadboxerIP(strings.TrimSpace(value)) {
			err = contract.Errorf(contract.ErrInvalidInput, "ip must be a valid IPv4 or IPv6 address.")
		}
	case "leadboxer.lookup_domain":
		path, field = "/v1/domain-lookup", "domain"
		value, err = leadboxerDomain(req.Input)
	default:
		return nil, contract.Errorf(contract.ErrActionNotFound, "Action %s is not supported.", req.ActionID)
	}
	if err != nil {
		return nil, err
	}

	query := url.Values{field: {value}}
	if datasetID := strings.TrimSpace(providers.ProviderOptionalString(req.Input, "datasetId")); datasetID != "" {
		query.Set("datasetId", datasetID)
	}
	target := strings.TrimRight(e.baseURL, "/") + path + "?" + query.Encode()
	raw, status, err := providers.DoProviderCall(ctx, e.client, providers.ProviderCall{
		Method:  http.MethodGet,
		URL:     target,
		Headers: map[string]string{auth.HeaderName: auth.HeaderValue},
	})
	if err != nil {
		return nil, providers.ProviderRedactError(err, secret)
	}
	if status == http.StatusPaymentRequired || status == http.StatusTooManyRequests {
		return nil, providers.ProviderUpstreamError(raw, http.StatusTooManyRequests, secret, "LeadBoxer")
	}
	if status < 200 || status >= 300 {
		return nil, providers.ProviderUpstreamError(raw, status, secret, "LeadBoxer")
	}

	return providers.ProviderJSONObject(raw, "LeadBoxer")
}

func leadboxerDomain(input map[string]any) (string, error) {
	raw, err := providers.ProviderInputString(input, "domain")
	if err != nil {
		return "", err
	}
	text := strings.ToLower(strings.TrimSpace(raw))
	if strings.ContainsAny(text, ":/?# \t\r\n") {
		return "", contract.Errorf(contract.ErrInvalidInput, "domain must be a clean domain name without protocol, path, or www prefix.")
	}
	if len(text) > 253 || strings.HasPrefix(text, "www.") || strings.HasPrefix(text, ".") || strings.HasSuffix(text, ".") {
		return "", contract.Errorf(contract.ErrInvalidInput, "domain must be a clean domain name without protocol, path, or www prefix.")
	}
	labels := strings.Split(text, ".")
	if len(labels) < 2 {
		return "", contract.Errorf(contract.ErrInvalidInput, "domain must be a clean domain name without protocol, path, or www prefix.")
	}
	for _, label := range labels {
		if label == "" || len(label) > 63 || label[0] == '-' || label[len(label)-1] == '-' {
			return "", contract.Errorf(contract.ErrInvalidInput, "domain must be a clean domain name without protocol, path, or www prefix.")
		}
		for i := range len(label) {
			c := label[i]
			if !(c >= '0' && c <= '9' || c >= 'a' && c <= 'z' || c == '-') {
				return "", contract.Errorf(contract.ErrInvalidInput, "domain must be a clean domain name without protocol, path, or www prefix.")
			}
		}
	}

	return text, nil
}

func isLeadboxerIP(value string) bool {
	return net.ParseIP(value) != nil
}
