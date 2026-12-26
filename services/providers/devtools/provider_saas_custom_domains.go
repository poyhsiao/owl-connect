package devtools

import (
	"context"
	"net/http"
	"net/url"
	"strconv"
	"strings"

	"app/services/contract"
	"app/services/providers"
)

const saasCustomDomainsAPIBaseURL = "https://app.saascustomdomains.com/api/v1"

type saasCustomDomainsExecutor struct {
	client  *http.Client
	baseURL string
}

func NewSaasCustomDomainsExecutor() *saasCustomDomainsExecutor {
	return &saasCustomDomainsExecutor{client: http.DefaultClient, baseURL: saasCustomDomainsAPIBaseURL}
}

func (e *saasCustomDomainsExecutor) Execute(ctx context.Context, req contract.ExecuteRequest) (any, error) {
	auth, secret, err := providers.ResolveAPIKeySecret(req.Credentials, "SaaS Custom Domains", providers.APIKeyHeader("Authorization", "Bearer "))
	if err != nil {
		return nil, err
	}
	input := req.Input
	if input == nil {
		input = map[string]any{}
	}
	method, path := http.MethodGet, ""
	query := url.Values{}
	form := url.Values{}
	switch req.ActionID {
	case "saas_custom_domains.list_accounts":
		path = "/accounts"
	case "saas_custom_domains.list_upstreams":
		account, err := providers.ProviderInputString(input, "account_uuid")
		if err != nil {
			return nil, err
		}
		path = "/accounts/" + url.PathEscape(account) + "/upstreams"
		saasCustomDomainsPagination(query, input)
		if value := providers.ProviderOptionalString(input, "host"); value != "" {
			query.Set("host", value)
		}
	case "saas_custom_domains.create_upstream":
		account, err := providers.ProviderInputString(input, "account_uuid")
		if err != nil {
			return nil, err
		}
		host, err := providers.ProviderInputString(input, "host")
		if err != nil {
			return nil, err
		}
		method, path = http.MethodPost, "/accounts/"+url.PathEscape(account)+"/upstreams"
		form.Set("host", host)
		saasCustomDomainsForm(form, input, map[string]bool{
			"tls": true, "port": true, "bubble_io": true,
			"compression_enabled": true, "geocoding_enabled": true, "auth_token": true,
		})
	case "saas_custom_domains.get_upstream", "saas_custom_domains.delete_upstream":
		path, err = saasCustomDomainsUpstreamPath(input)
		if err != nil {
			return nil, err
		}
		if req.ActionID == "saas_custom_domains.delete_upstream" {
			method = http.MethodDelete
		}
	case "saas_custom_domains.list_custom_domains":
		upstream, err := saasCustomDomainsUpstreamPath(input)
		if err != nil {
			return nil, err
		}
		path = upstream + "/custom_domains"
		saasCustomDomainsPagination(query, input)
		if value := providers.ProviderOptionalString(input, "host"); value != "" {
			query.Set("host", value)
		}
	case "saas_custom_domains.create_custom_domain":
		upstream, err := saasCustomDomainsUpstreamPath(input)
		if err != nil {
			return nil, err
		}
		host, err := providers.ProviderInputString(input, "host")
		if err != nil {
			return nil, err
		}
		method, path = http.MethodPost, upstream+"/custom_domains"
		form.Set("host", host)
		saasCustomDomainsForm(form, input, map[string]bool{
			"instructions_recipient": true, "prepend_path": true,
			"challenge_type": true, "redirect_to_www": true,
		})
	case "saas_custom_domains.get_custom_domain", "saas_custom_domains.delete_custom_domain",
		"saas_custom_domains.verify_custom_domain_dns_records", "saas_custom_domains.purge_custom_domain_http_cache":
		path, err = saasCustomDomainsCustomDomainPath(input)
		if err != nil {
			return nil, err
		}
		switch req.ActionID {
		case "saas_custom_domains.delete_custom_domain":
			method = http.MethodDelete
		case "saas_custom_domains.verify_custom_domain_dns_records":
			method, path = http.MethodPost, path+"/verify_dns_records"
		case "saas_custom_domains.purge_custom_domain_http_cache":
			method, path = http.MethodPost, path+"/purge_http_cache"
		}
	default:
		return nil, contract.Errorf(contract.ErrActionNotFound, "Action %s is not supported.", req.ActionID)
	}

	call := providers.ProviderCall{
		Method:  method,
		URL:     providers.ProviderURL(e.baseURL, path, query),
		Headers: map[string]string{auth.HeaderName: auth.HeaderValue},
	}
	if len(form) > 0 {
		call.Form = form
	}
	raw, status, err := providers.DoProviderCall(ctx, e.client, call)
	if err != nil {
		return nil, providers.ProviderRedactError(err, secret)
	}
	if status < 200 || status >= 300 {
		return nil, providers.ProviderRedactError(providers.ProviderUpstreamError(raw, status, secret, "SaaS Custom Domains"), secret)
	}
	payload, err := providers.ProviderJSONValue(raw)
	if err != nil {
		return nil, err
	}
	switch req.ActionID {
	case "saas_custom_domains.list_accounts":
		items, ok := payload.([]any)
		if !ok {
			return nil, contract.Errorf(contract.ErrProviderRequest, "SaaS Custom Domains returned an invalid accounts payload.")
		}
		return map[string]any{"accounts": items}, nil
	case "saas_custom_domains.list_upstreams", "saas_custom_domains.list_custom_domains":
		record, ok := payload.(map[string]any)
		if !ok {
			return nil, contract.Errorf(contract.ErrProviderRequest, "SaaS Custom Domains returned an invalid list payload.")
		}
		key := "upstreams"
		if req.ActionID == "saas_custom_domains.list_custom_domains" {
			key = "custom_domains"
		}
		data, ok := record["data"].([]any)
		if !ok {
			return nil, contract.Errorf(contract.ErrProviderRequest, "SaaS Custom Domains list response omitted data.")
		}
		pagination, _ := record["pagination"].(map[string]any)
		return map[string]any{key: data, "pagination": pagination}, nil
	case "saas_custom_domains.create_upstream":
		return map[string]any{"upstream": payload}, nil
	case "saas_custom_domains.get_upstream":
		return map[string]any{"upstream": payload}, nil
	case "saas_custom_domains.create_custom_domain":
		return map[string]any{"custom_domain": payload}, nil
	case "saas_custom_domains.get_custom_domain":
		return map[string]any{"custom_domain": payload}, nil
	case "saas_custom_domains.verify_custom_domain_dns_records":
		record, ok := payload.(map[string]any)
		if !ok {
			return nil, contract.Errorf(contract.ErrProviderRequest, "SaaS Custom Domains returned an invalid DNS response.")
		}
		return map[string]any{"message": record["message"], "dns_status": record["dns_status"], "host": record["host"]}, nil
	default:
		record, ok := payload.(map[string]any)
		if !ok {
			return nil, contract.Errorf(contract.ErrProviderRequest, "SaaS Custom Domains returned an invalid response.")
		}
		return map[string]any{"message": record["message"]}, nil
	}
}

func saasCustomDomainsUpstreamPath(input map[string]any) (string, error) {
	account, err := providers.ProviderInputString(input, "account_uuid")
	if err != nil {
		return "", err
	}
	upstream, err := providers.ProviderInputString(input, "upstream_uuid")
	if err != nil {
		return "", err
	}
	return "/accounts/" + url.PathEscape(account) + "/upstreams/" + url.PathEscape(upstream), nil
}

func saasCustomDomainsCustomDomainPath(input map[string]any) (string, error) {
	upstream, err := saasCustomDomainsUpstreamPath(input)
	if err != nil {
		return "", err
	}
	domain, err := providers.ProviderInputString(input, "domain_uuid")
	if err != nil {
		return "", err
	}
	return upstream + "/custom_domains/" + url.PathEscape(domain), nil
}

func saasCustomDomainsPagination(query url.Values, input map[string]any) {
	for _, key := range []string{"page", "per_page"} {
		if value, ok, err := providers.ProviderOptionalInt(input, key); err == nil && ok {
			query.Set(key, strconv.Itoa(value))
		}
	}
}

func saasCustomDomainsForm(form url.Values, input map[string]any, keys map[string]bool) {
	for key := range keys {
		value, exists := input[key]
		if !exists || value == nil {
			continue
		}
		switch typed := value.(type) {
		case bool:
			form.Set(key, strconv.FormatBool(typed))
		case string:
			if strings.TrimSpace(typed) != "" {
				form.Set(key, typed)
			}
		case int:
			form.Set(key, strconv.Itoa(typed))
		case float64:
			form.Set(key, strconv.FormatFloat(typed, 'f', -1, 64))
		}
	}
}
