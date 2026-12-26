package security

import (
	"context"
	"net/http"
	"net/url"
	"strings"

	"app/services/contract"
	"app/services/providers"
)

const shodanBaseURL = "https://api.shodan.io"

type shodanExecutor struct {
	client  *http.Client
	baseURL string
}

func NewShodanExecutor() *shodanExecutor {
	return &shodanExecutor{client: http.DefaultClient, baseURL: shodanBaseURL}
}

func (e *shodanExecutor) Execute(ctx context.Context, req contract.ExecuteRequest) (any, error) {
	auth, secret, err := providers.ResolveAPIKeySecret(req.Credentials, "Shodan", providers.APIKeyQuery("key"))
	if err != nil {
		return nil, err
	}
	input := req.Input
	if input == nil {
		input = map[string]any{}
	}
	query := url.Values{}
	path := ""
	normalizer := func(map[string]any) (any, error) { return nil, nil }

	switch req.ActionID {
	case "shodan.get_api_info":
		path = "/api-info"
		normalizer = shodanAPIInfo
	case "shodan.search_hosts":
		q, err := providers.ProviderInputString(input, "query")
		if err != nil {
			return nil, err
		}
		path = "/shodan/host/search"
		query.Set("query", q)
		shodanQuery(query, input, "facets", "page", "minify")
		normalizer = shodanSearch
	case "shodan.count_search_results":
		q, err := providers.ProviderInputString(input, "query")
		if err != nil {
			return nil, err
		}
		path = "/shodan/host/count"
		query.Set("query", q)
		shodanQuery(query, input, "facets")
		normalizer = shodanCount
	case "shodan.get_host":
		ip, err := providers.ProviderInputString(input, "ip")
		if err != nil {
			return nil, err
		}
		path = "/shodan/host/" + providers.JSEncode(ip)
		shodanQuery(query, input, "history", "minify")
		normalizer = func(record map[string]any) (any, error) { return map[string]any{"host": record}, nil }
	case "shodan.get_domain_info":
		domain, err := providers.ProviderInputString(input, "domain")
		if err != nil {
			return nil, err
		}
		path = "/dns/domain/" + providers.JSEncode(domain)
		normalizer = shodanDomain
	case "shodan.resolve_hostnames":
		hostnames, err := shodanJoinedStrings(input, "hostnames")
		if err != nil {
			return nil, err
		}
		path = "/dns/resolve"
		query.Set("hostnames", hostnames)
		normalizer = func(record map[string]any) (any, error) { return shodanStringMap(record) }
	case "shodan.reverse_dns_lookup":
		ips, err := shodanJoinedStrings(input, "ips")
		if err != nil {
			return nil, err
		}
		path = "/dns/reverse"
		query.Set("ips", ips)
		normalizer = func(record map[string]any) (any, error) { return shodanStringArrayMap(record) }
	default:
		return nil, contract.Errorf(contract.ErrActionNotFound, "Action %s is not supported.", req.ActionID)
	}
	query.Set(auth.QueryName, auth.QueryValue)
	target := strings.TrimRight(e.baseURL, "/") + path + "?" + query.Encode()
	raw, status, err := providers.DoProviderCall(ctx, e.client, providers.ProviderCall{
		Method:  http.MethodGet,
		URL:     target,
		Headers: map[string]string{"accept": "application/json"},
	})
	if err != nil {
		return nil, providers.ProviderRedactError(err, secret)
	}
	payload, _ := providers.ProviderJSONValue(raw)
	if status < 200 || status >= 300 {
		return nil, providers.ProviderRedactError(shodanStatusError(status, payload), secret)
	}
	record, ok := payload.(map[string]any)
	if !ok {
		return nil, providers.ProviderRedactError(contract.Errorf(contract.ErrProviderRequest, "Shodan returned an invalid JSON payload."), secret)
	}
	out, err := normalizer(record)
	if err != nil {
		return nil, providers.ProviderRedactError(err, secret)
	}
	return out, nil
}

func shodanQuery(query url.Values, input map[string]any, keys ...string) {
	for _, key := range keys {
		if value, present := input[key]; present && value != nil {
			if text := providers.ProviderStringValue(value); text != "" {
				query.Set(key, text)
			}
		}
	}
}

func shodanJoinedStrings(input map[string]any, name string) (string, error) {
	list, ok := input[name].([]any)
	if !ok || len(list) == 0 {
		return "", contract.Errorf(contract.ErrInvalidInput, "%s must be a non-empty array.", name)
	}
	parts := []string{}
	for _, item := range list {
		text, ok := item.(string)
		if !ok || strings.TrimSpace(text) == "" {
			return "", contract.Errorf(contract.ErrInvalidInput, "%s must contain non-empty strings.", name)
		}
		if strings.Contains(text, ",") {
			return "", contract.Errorf(contract.ErrInvalidInput, "%s must not contain commas.", name)
		}
		parts = append(parts, text)
	}
	return strings.Join(parts, ","), nil
}

func shodanStatusError(status int, payload any) error {
	message := providers.ProviderErrorMessage(payload)
	if status == http.StatusBadRequest {
		return contract.Errorf(contract.ErrInvalidInput, "%s", message)
	}
	if status == http.StatusTooManyRequests {
		return &contract.RuntimeError{Code: "rate_limited", Status: http.StatusTooManyRequests, Message: message}
	}
	return providers.ProviderStatusError(status, message)
}

func shodanNonNegativeInt(value any) (int, bool) {
	n, ok := providers.ProviderInteger(value)
	return n, ok && n >= 0
}

func shodanAPIInfo(record map[string]any) (any, error) {
	invalid := contract.Errorf(contract.ErrProviderRequest, "Shodan returned an invalid api-info payload.")
	if _, ok := record["plan"].(string); !ok {
		return nil, invalid
	}
	for _, key := range []string{"monitored_ips", "query_credits", "scan_credits"} {
		if _, ok := shodanNonNegativeInt(record[key]); !ok {
			return nil, invalid
		}
	}
	out := map[string]any{
		"plan": record["plan"], "monitored_ips": record["monitored_ips"],
		"query_credits": record["query_credits"], "scan_credits": record["scan_credits"],
	}
	for _, key := range []string{"https", "telnet", "unlocked", "unlocked_left", "usage_limits"} {
		if value, present := record[key]; present && value != nil {
			out[key] = value
		}
	}
	return out, nil
}

func shodanSearch(record map[string]any) (any, error) {
	matches, ok := record["matches"].([]any)
	if !ok {
		return nil, contract.Errorf(contract.ErrProviderRequest, "Shodan returned an invalid matches payload.")
	}
	total, ok := shodanNonNegativeInt(record["total"])
	if !ok {
		return nil, contract.Errorf(contract.ErrProviderRequest, "Shodan returned an invalid total payload.")
	}
	out := map[string]any{"matches": matches, "total": total}
	if facets, ok := record["facets"].(map[string]any); ok {
		out["facets"] = facets
	}
	return out, nil
}

func shodanCount(record map[string]any) (any, error) {
	total, ok := shodanNonNegativeInt(record["total"])
	if !ok {
		return nil, contract.Errorf(contract.ErrProviderRequest, "Shodan returned an invalid total payload.")
	}
	out := map[string]any{"total": total}
	if facets, ok := record["facets"].(map[string]any); ok {
		out["facets"] = facets
	}
	return out, nil
}

func shodanDomain(record map[string]any) (any, error) {
	domain, ok := record["domain"].(string)
	if !ok || domain == "" {
		return nil, contract.Errorf(contract.ErrProviderRequest, "Shodan returned an invalid domain payload.")
	}
	out := map[string]any{"domain": domain, "more": false}
	for _, key := range []string{"tags", "data", "subdomains"} {
		if value, present := record[key]; present && value != nil {
			out[key] = value
		}
	}
	if more, ok := record["more"].(bool); ok {
		out["more"] = more
	}
	return out, nil
}

func shodanStringMap(record map[string]any) (any, error) {
	out := map[string]any{}
	for key, value := range record {
		if value == nil {
			continue
		}
		text, ok := value.(string)
		if !ok || strings.TrimSpace(text) == "" {
			return nil, contract.Errorf(contract.ErrProviderRequest, "Shodan returned an invalid results payload.")
		}
		out[key] = strings.TrimSpace(text)
	}
	return map[string]any{"results": out}, nil
}

func shodanStringArrayMap(record map[string]any) (any, error) {
	out := map[string]any{}
	for key, value := range record {
		list, ok := value.([]any)
		if !ok {
			return nil, contract.Errorf(contract.ErrProviderRequest, "Shodan returned an invalid results payload.")
		}
		cleaned := []string{}
		for _, item := range list {
			text, ok := item.(string)
			if !ok || strings.TrimSpace(text) == "" {
				return nil, contract.Errorf(contract.ErrProviderRequest, "Shodan returned an invalid results payload.")
			}
			cleaned = append(cleaned, strings.TrimSpace(text))
		}
		out[key] = cleaned
	}
	return map[string]any{"results": out}, nil
}
