package devtools

import (
	"context"
	"encoding/json"
	"net/http"
	"net/url"
	"strings"

	"app/services/contract"
	"app/services/providers"
)

const cloudflarednsAPIBaseURL = "https://api.cloudflare.com/client/v4"

type CloudflareDnsRoute struct {
	Method        string
	Path          string
	PathKeys      []string
	PathMap       map[string]string
	Query         []string
	QueryMap      map[string]string
	FixedQuery    map[string]string
	Body          []string
	BodyMap       map[string]string
	FixedBody     map[string]any
	BodyObject    string
	ExtraRequired []string
	OutputKey     string
	QueryJSON     []string
	QueryCSV      []string
	BodyCSV       []string
}

var cloudflarednsRequiredFields = map[string][]string{
	"cloudflare_dns.create_dns_record": []string{"zoneId", "type", "name"},
	"cloudflare_dns.delete_dns_record": []string{"zoneId", "dnsRecordId"},
	"cloudflare_dns.get_dns_record":    []string{"zoneId", "dnsRecordId"},
	"cloudflare_dns.get_zone":          []string{"zoneId"},
	"cloudflare_dns.list_accounts":     nil,
	"cloudflare_dns.list_dns_records":  []string{"zoneId"},
	"cloudflare_dns.list_zones":        nil,
	"cloudflare_dns.update_dns_record": []string{"zoneId", "dnsRecordId"},
}

var cloudflarednsRoutes = map[string]CloudflareDnsRoute{
	"cloudflare_dns.create_dns_record": {
		Method:   "POST",
		Path:     "/zones/{zoneId}/dns_records",
		PathKeys: []string{"zoneId"},
		Body:     []string{"type", "name", "content", "data", "ttl", "proxied", "priority", "comment", "tags", "settings"},
	},
	"cloudflare_dns.delete_dns_record": {
		Method:   "DELETE",
		Path:     "/zones/{zoneId}/dns_records/{dnsRecordId}",
		PathKeys: []string{"zoneId", "dnsRecordId"},
	},
	"cloudflare_dns.get_dns_record": {
		Method:   "GET",
		Path:     "/zones/{zoneId}/dns_records/{dnsRecordId}",
		PathKeys: []string{"zoneId", "dnsRecordId"},
	},
	"cloudflare_dns.get_zone": {
		Method:   "GET",
		Path:     "/zones/{zoneId}",
		PathKeys: []string{"zoneId"},
	},
	"cloudflare_dns.list_accounts": {
		Method: "GET",
		Path:   "/",
		Query:  []string{"page", "perPage"},
		QueryMap: map[string]string{
			"per_page": "perPage",
		},
	},
	"cloudflare_dns.list_dns_records": {
		Method:   "GET",
		Path:     "/zones/{zoneId}/dns_records",
		PathKeys: []string{"zoneId"},
		Query:    []string{"page", "perPage", "type", "name", "content", "proxied", "match", "order", "direction"},
		QueryMap: map[string]string{
			"per_page": "perPage",
		},
	},
	"cloudflare_dns.list_zones": {
		Method: "GET",
		Path:   "/zones",
		Query:  []string{"page", "perPage", "name", "status", "accountId", "match", "order", "direction"},
		QueryMap: map[string]string{
			"per_page": "perPage",
		},
	},
	"cloudflare_dns.update_dns_record": {
		Method:   "PATCH",
		Path:     "/zones/{zoneId}/dns_records/{dnsRecordId}",
		PathKeys: []string{"zoneId", "dnsRecordId"},
		Body:     []string{"type", "name", "content", "data", "ttl", "proxied", "priority", "comment", "tags", "settings"},
	},
}

type CloudflareDnsExecutor struct {
	client  *http.Client
	baseURL string
}

func NewCloudflareDnsExecutor() *CloudflareDnsExecutor {
	return &CloudflareDnsExecutor{client: http.DefaultClient, baseURL: cloudflarednsAPIBaseURL}
}

func (e *CloudflareDnsExecutor) Execute(ctx context.Context, req contract.ExecuteRequest) (any, error) {
	route, ok := cloudflarednsRoutes[req.ActionID]
	if !ok {
		return nil, contract.Errorf(contract.ErrActionNotFound, "Action %s is not supported.", req.ActionID)
	}
	secret, tokenType, oauthValues, err := providers.ProviderOAuthCredential(req.Credentials, "Cloudflare DNS")
	if err != nil {
		return nil, err
	}
	_, _ = tokenType, oauthValues

	input := req.Input
	if input == nil {
		input = map[string]any{}
	}
	for _, field := range cloudflarednsRequiredFields[req.ActionID] {
		if err := cloudflarednsRequireField(input, field); err != nil {
			return nil, err
		}
	}
	for _, field := range route.ExtraRequired {
		if err := cloudflarednsRequireField(input, field); err != nil {
			return nil, err
		}
	}

	path := route.Path

	for _, key := range route.PathKeys {
		value, err := cloudflarednsPathValue(input, key)
		if err != nil {
			return nil, err
		}
		path = strings.ReplaceAll(path, "{"+key+"}", value)
	}
	for segment, key := range route.PathMap {
		value, err := cloudflarednsPathValue(input, key)
		if err != nil {
			return nil, err
		}
		path = strings.ReplaceAll(path, "{"+segment+"}", value)
	}
	query := url.Values{}
	for key, value := range route.FixedQuery {
		query.Set(key, value)
	}
	for _, key := range route.Query {
		if value, ok := input[key]; ok && value != nil {
			query.Set(key, providers.ProviderStringValue(value))
		}
	}
	for key, field := range route.QueryMap {
		if value, ok := input[field]; ok && value != nil {
			query.Set(key, providers.ProviderStringValue(value))
		}
	}
	for _, key := range route.QueryJSON {
		if value, ok := input[key]; ok && value != nil {
			encoded, err := json.Marshal(value)
			if err != nil {
				return nil, contract.Errorf(contract.ErrInvalidInput, "%s must be JSON-serializable.", key)
			}
			query.Set(key, string(encoded))
		}
	}

	for _, key := range route.QueryCSV {
		if value, ok := input[key]; ok && value != nil {
			if items, ok := value.([]any); ok {
				parts := make([]string, 0, len(items))
				for _, item := range items {
					parts = append(parts, providers.ProviderStringValue(item))
				}
				query.Set(key, strings.Join(parts, ","))
			} else {
				query.Set(key, providers.ProviderStringValue(value))
			}
		}
	}

	target := strings.TrimRight(e.baseURL, "/") + path
	if len(query) > 0 {
		target += "?" + query.Encode()
	}
	method := route.Method
	if method == "" {
		method = http.MethodGet
	}
	headers := map[string]string{"accept": "application/json", "authorization": tokenType + " " + secret}

	body, err := cloudflarednsBuildBody(input, route, secret)
	if err != nil {
		return nil, providers.ProviderRedactError(err, secret)
	}

	if body != nil {
		headers["content-type"] = "application/json"
	}
	raw, status, err := providers.DoProviderCall(ctx, e.client, providers.ProviderCall{
		Method: method, URL: target, Headers: headers, Body: body,
	})
	if err != nil {
		return nil, providers.ProviderRedactError(err, secret)
	}
	payload, parseErr := providers.ProviderJSONValue(raw)
	if status < 200 || status >= 300 {
		return nil, providers.ProviderRedactError(cloudflarednsStatusError(status, providers.ProviderJSONErrorMessage(raw, "message", "error", "detail", "error_description", "title")), secret)
	}
	if parseErr != nil {
		if len(strings.TrimSpace(string(raw))) == 0 {
			return map[string]any{}, nil
		}
		return nil, providers.ProviderRedactError(contract.Errorf(contract.ErrProviderRequest, "Cloudflare DNS"+" returned invalid JSON."), secret)
	}
	if route.OutputKey != "" {
		record, ok := payload.(map[string]any)
		if !ok {
			return nil, providers.ProviderRedactError(providers.ProviderStatusError(http.StatusBadGateway, "Cloudflare DNS"+" returned invalid JSON."), secret)
		}
		payload = record[route.OutputKey]
	}

	if payload == nil {
		return map[string]any{}, nil
	}
	return payload, nil
}

func cloudflarednsBuildBody(input map[string]any, route CloudflareDnsRoute, secret string) (any, error) {
	var payload map[string]any
	if route.BodyObject != "" {
		value, ok := input[route.BodyObject].(map[string]any)
		if !ok {
			return nil, contract.Errorf(contract.ErrInvalidInput, "%s must be an object.", route.BodyObject)
		}
		payload = map[string]any{}
		for k, v := range value {
			payload[k] = v
		}
	} else {
		payload = map[string]any{}
	}
	for key, value := range route.FixedBody {
		payload[key] = value
	}
	for _, key := range route.Body {
		if value, ok := input[key]; ok && value != nil {
			payload[key] = value
		}
	}
	for key, field := range route.BodyMap {
		if value, ok := input[field]; ok && value != nil {
			payload[key] = value
		}
	}
	for _, key := range route.BodyCSV {
		if value, ok := payload[key].([]any); ok {
			parts := make([]string, 0, len(value))
			for _, item := range value {
				parts = append(parts, providers.ProviderStringValue(item))
			}
			payload[key] = strings.Join(parts, ",")
		}
	}

	if len(payload) == 0 {
		return nil, nil
	}
	return payload, nil
}

func cloudflarednsRequireField(input map[string]any, name string) error {
	value, ok := input[name]
	if !ok || value == nil {
		return contract.Errorf(contract.ErrInvalidInput, "%s is required.", name)
	}
	switch typed := value.(type) {
	case string:
		if strings.TrimSpace(typed) == "" {
			return contract.Errorf(contract.ErrInvalidInput, "%s is required.", name)
		}
	case []any:
		if len(typed) == 0 {
			return contract.Errorf(contract.ErrInvalidInput, "%s must not be empty.", name)
		}
	case map[string]any:
		if len(typed) == 0 {
			return contract.Errorf(contract.ErrInvalidInput, "%s must not be empty.", name)
		}
	}
	return nil
}

func cloudflarednsPathValue(input map[string]any, name string) (string, error) {
	if err := cloudflarednsRequireField(input, name); err != nil {
		return "", err
	}
	return strings.ReplaceAll(url.QueryEscape(providers.ProviderStringValue(input[name])), "+", "%20"), nil
}

func cloudflarednsStatusError(status int, message string) error {
	if status == http.StatusTooManyRequests {
		return &contract.RuntimeError{Code: "rate_limited", Status: status, Message: message}
	}
	if status == http.StatusBadRequest || status == http.StatusNotFound || status == http.StatusConflict || status == http.StatusUnprocessableEntity {
		return contract.Errorf(contract.ErrInvalidInput, "%s", message)
	}
	return providers.ProviderStatusError(status, message)
}
