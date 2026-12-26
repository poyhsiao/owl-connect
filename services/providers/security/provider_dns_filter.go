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

const dnsFilterBaseURL = "https://api.dnsfilter.com"

type dnsFilterExecutor struct {
	client  *http.Client
	baseURL string
}

func NewDnsFilterExecutor() *dnsFilterExecutor {
	return &dnsFilterExecutor{}
}

func (e *dnsFilterExecutor) Execute(ctx context.Context, req contract.ExecuteRequest) (any, error) {
	auth, secret, err := providers.ResolveAPIKeySecret(req.Credentials, "DNSFilter", providers.APIKeyHeader("Authorization", ""))
	if err != nil {
		return nil, err
	}
	headers := providers.ProviderRequestHeaders(auth, nil)
	input := req.Input
	query := url.Values{}
	path := ""
	var extra map[string]any

	switch req.ActionID {
	case "dns_filter.get_current_user":
		path = "/v1/current_user"
	case "dns_filter.list_categories":
		path = "/v1/categories"
	case "dns_filter.get_category":
		id, err := providers.ProviderInputString(input, "id")
		if err != nil {
			return nil, err
		}
		path = "/v1/categories/" + providers.JSEncode(id)
	case "dns_filter.list_application_categories":
		path = "/v1/application_categories"
	case "dns_filter.list_applications":
		path = "/v1/applications"
		extra = map[string]any{"category_ids": input["category_ids"]}
	case "dns_filter.list_policies":
		path = "/v1/policies"
		extra = map[string]any{"include_global_policies": input["include_global_policies"], "organization_id": input["organization_id"]}
	case "dns_filter.list_networks":
		path = "/v1/networks"
		extra = map[string]any{
			"basic_info": input["basic_info"], "count_network_ips": input["count_network_ips"],
			"force_truncate_ips": input["force_truncate_ips"], "protected": input["protected"],
			"search": input["search"], "unprotected": input["unprotected"],
		}
	case "dns_filter.list_ip_addresses":
		path = "/v1/ip_addresses"
		extra = map[string]any{"search": input["search"]}
	case "dns_filter.get_my_ip":
		path = "/v1/ip_addresses/myip"
	default:
		return nil, contract.Errorf(contract.ErrActionNotFound, "Action %s is not supported.", req.ActionID)
	}

	dnsFilterQuery(query, input)
	for key, value := range extra {
		dnsFilterAppend(query, key, value)
	}

	client := e.client
	if client == nil {
		client = http.DefaultClient
	}
	base := e.baseURL
	if base == "" {
		base = dnsFilterBaseURL
	}
	payload, err := providers.ProviderCallJSON(ctx, client, providers.ProviderCall{
		Method:  http.MethodGet,
		URL:     providers.ProviderURL(base, path, query),
		Headers: headers,
	}, "DNSFilter", secret)
	if err != nil {
		return nil, err
	}
	record, ok := payload.(map[string]any)
	if !ok {
		return nil, contract.Errorf(contract.ErrProviderRequest, "DNSFilter returned a non-object JSON response.")
	}
	switch req.ActionID {
	case "dns_filter.get_current_user":
		data, ok := record["data"].(map[string]any)
		if !ok {
			return nil, contract.Errorf(contract.ErrProviderRequest, "DNSFilter current user response is invalid.")
		}
		return map[string]any{"user": data}, nil
	case "dns_filter.get_category":
		data, ok := record["data"].(map[string]any)
		if !ok {
			return nil, contract.Errorf(contract.ErrProviderRequest, "DNSFilter item response is invalid.")
		}
		return map[string]any{"item": data}, nil
	case "dns_filter.get_my_ip":
		ip, _ := record["myip"].(string)
		if ip == "" {
			return nil, contract.Errorf(contract.ErrProviderRequest, "DNSFilter myip response is missing myip.")
		}
		return map[string]any{"ip": ip}, nil
	default:
		items, ok := record["data"].([]any)
		if !ok {
			return nil, contract.Errorf(contract.ErrProviderRequest, "DNSFilter response data is not an array.")
		}
		out := map[string]any{"items": items}
		if links, ok := record["links"].(map[string]any); ok {
			out["links"] = links
		}
		if included, ok := record["included"].([]any); ok && len(included) > 0 && req.ActionID == "dns_filter.list_networks" {
			out["included"] = included
		}
		return out, nil
	}
}

func dnsFilterQuery(query url.Values, input map[string]any) {
	for from, to := range map[string]string{"page_number": "page[number]", "page_size": "page[size]"} {
		switch value := input[from].(type) {
		case float64:
			query.Set(to, providers.ProviderStringValue(value))
		case int:
			query.Set(to, strconv.Itoa(value))
		}
	}
}

func dnsFilterAppend(query url.Values, key string, value any) {
	switch typed := value.(type) {
	case nil:
		return
	case string:
		if typed != "" {
			query.Set(key, typed)
		}
	case []any:
		for _, item := range typed {
			query.Add(key, providers.ProviderStringValue(item))
		}
	default:
		if text := providers.ProviderStringValue(value); strings.TrimSpace(text) != "" {
			query.Set(key, text)
		}
	}
}

func NewDnsFilterProxy() *providers.PinnedProxy {
	return providers.NewPinnedProxy("DNSFilter", dnsFilterBaseURL, func(apiKey string) (string, string) {
		return "Authorization", apiKey
	})
}
