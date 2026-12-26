package security

import (
	"context"
	"net/http"
	"net/url"
	"strings"

	"app/services/contract"
	"app/services/providers"
)

const securitytrailsAPIBaseURL = "https://api.securitytrails.com"

type securitytrailsExecutor struct {
	client  *http.Client
	baseURL string
}

func NewSecuritytrailsExecutor() *securitytrailsExecutor {
	return &securitytrailsExecutor{client: http.DefaultClient, baseURL: securitytrailsAPIBaseURL}
}

func (e *securitytrailsExecutor) Execute(ctx context.Context, req contract.ExecuteRequest) (any, error) {
	action := strings.TrimPrefix(req.ActionID, "securitytrails.")
	routes := map[string]string{
		"get_domain":              "/v1/domain/{hostname}",
		"get_subdomains":          "/v1/domain/{hostname}/subdomains",
		"find_associated_domains": "/v1/domain/{hostname}/associated",
		"get_domain_ssl":          "/v1/domain/{hostname}/ssl",
	}
	pathTemplate, ok := routes[action]
	if !ok {
		return nil, contract.Errorf(contract.ErrActionNotFound, "Action %s is not supported.", req.ActionID)
	}
	auth, secret, err := providers.ResolveAPIKeySecret(req.Credentials, "SecurityTrails", providers.APIKeyHeader("APIKEY", ""))
	if err != nil {
		return nil, err
	}
	input := req.Input
	if input == nil {
		input = map[string]any{}
	}
	hostname, err := securitytrailsHostname(input)
	if err != nil {
		return nil, err
	}
	path := strings.ReplaceAll(pathTemplate, "{hostname}", providers.JSEncode(hostname))
	query := url.Values{}
	if action == "find_associated_domains" {
		if page, ok := input["page"]; ok && page != nil {
			value, valid := providers.ProviderInteger(page)
			if !valid || value < 1 {
				return nil, contract.Errorf(contract.ErrInvalidInput, "page must be a positive integer.")
			}
			query.Set("page", providers.ProviderStringValue(page))
		}
	}
	target := strings.TrimRight(e.baseURL, "/") + path
	if len(query) > 0 {
		target += "?" + query.Encode()
	}
	raw, status, err := providers.DoProviderCall(ctx, e.client, providers.ProviderCall{
		Method:  http.MethodGet,
		URL:     target,
		Headers: map[string]string{auth.HeaderName: auth.HeaderValue},
	})
	if err != nil {
		return nil, providers.ProviderRedactError(err, secret)
	}
	payload, parseErr := providers.ProviderJSONValue(raw)
	if status < 200 || status >= 300 {
		message := providers.ProviderJSONErrorMessage(raw, "message", "error", "detail")
		if message == "" {
			message = "SecurityTrails request failed."
		}
		return nil, providers.ProviderRedactError(securitytrailsStatusError(status, message), secret)
	}
	if parseErr != nil {
		return nil, providers.ProviderRedactError(contract.Errorf(contract.ErrProviderRequest, "SecurityTrails returned invalid JSON."), secret)
	}
	record, ok := payload.(map[string]any)
	if !ok {
		return nil, providers.ProviderStatusError(http.StatusBadGateway, "SecurityTrails returned an invalid JSON response.")
	}

	switch action {
	case "get_domain":
		return map[string]any{"domain": record}, nil
	case "get_domain_ssl":
		return map[string]any{"hostname": hostname, "ssl": record}, nil
	case "get_subdomains":
		subdomains, ok := record["subdomains"].([]any)
		if !ok {
			return nil, providers.ProviderStatusError(http.StatusBadGateway, "SecurityTrails subdomains response is invalid.")
		}
		counts, _ := record["record_type_count"].(map[string]any)
		if counts == nil {
			counts, _ = record["recordTypeCounts"].(map[string]any)
		}
		if counts == nil {
			return nil, providers.ProviderStatusError(http.StatusBadGateway, "SecurityTrails record_type_count response is invalid.")
		}
		return map[string]any{"hostname": hostname, "subdomains": subdomains, "recordTypeCounts": counts}, nil
	case "find_associated_domains":
		records, ok := record["records"].([]any)
		if !ok {
			return nil, providers.ProviderStatusError(http.StatusBadGateway, "SecurityTrails records response is invalid.")
		}
		return map[string]any{"hostname": hostname, "records": records}, nil
	}

	return nil, contract.Errorf(contract.ErrActionNotFound, "Action %s is not supported.", req.ActionID)
}

func securitytrailsHostname(input map[string]any) (string, error) {
	hostname := providers.ProviderOptionalString(input, "hostname")
	if strings.TrimSpace(hostname) == "" {
		return "", contract.Errorf(contract.ErrInvalidInput, "hostname is required.")
	}
	if strings.Contains(hostname, "://") || strings.Contains(hostname, "/") {
		return "", contract.Errorf(contract.ErrInvalidInput, "hostname must not include a URL scheme or path segments.")
	}
	return hostname, nil
}

func securitytrailsStatusError(status int, message string) error {
	if status == http.StatusTooManyRequests {
		return &contract.RuntimeError{Code: "rate_limited", Status: status, Message: message}
	}
	return providers.ProviderStatusError(status, message)
}
