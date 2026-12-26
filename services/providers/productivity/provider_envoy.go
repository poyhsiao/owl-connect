package productivity

import (
	"context"
	"encoding/json"
	"net/http"
	"net/url"
	"strings"

	"app/services/contract"
	"app/services/providers"
)

const envoyAPIBaseURL = "https://api.envoy.com"

var envoyQueryFields = map[string][]string{
	"locations": {"ids", "createdAtAfter", "createdAtBefore", "sort", "order", "enabled", "page", "perPage"},
	"employees": {"ids", "name", "email", "page", "perPage", "sort", "order"},
	"flows":     {"ids", "enabled", "name", "locationIds", "type", "page", "perPage", "sort", "order"},
	"invites": {
		"ids", "locationIds", "expectedArrivalAtBefore", "expectedArrivalAtAfter",
		"hostEmail", "inviteeEmail", "type", "approvalStatus", "page", "perPage", "sort", "order",
	},
}

type envoyExecutor struct {
	client  *http.Client
	baseURL string
}

func NewEnvoyExecutor() *envoyExecutor {
	return &envoyExecutor{client: http.DefaultClient, baseURL: envoyAPIBaseURL}
}

func (e *envoyExecutor) request(ctx context.Context, apiKey, path string, query url.Values) (map[string]any, error) {
	endpoint := e.baseURL + path
	if len(query) > 0 {
		endpoint += "?" + query.Encode()
	}
	raw, status, err := providers.DoProviderCall(ctx, e.client, providers.ProviderCall{
		Method: http.MethodGet, URL: endpoint,
		Headers: map[string]string{"x-api-key": apiKey, "accept": "application/json"},
	})
	if err != nil {
		return nil, providers.ProviderRedactError(err, apiKey)
	}
	payload, jsonErr := providers.ProviderJSONObject(raw, "Envoy")
	if status < 200 || status >= 300 || jsonErr != nil {
		message := providers.ProviderJSONErrorMessage(raw, "message", "error", "detail", "title")
		if message == "" {
			message = strings.TrimSpace(string(raw))
		}
		return nil, providers.ProviderRedactError(providers.ProviderStatusError(status, message), apiKey)
	}

	return payload, nil
}

func envoyQuery(input map[string]any, fields []string) url.Values {
	query := url.Values{}
	for _, field := range fields {
		value := input[field]
		if value == nil || value == "" {
			continue
		}
		switch typed := value.(type) {
		case []any:
			items := make([]string, 0, len(typed))
			for _, item := range typed {
				items = append(items, providers.ProviderStringValue(item))
			}
			if len(items) > 0 {
				query.Set(field, strings.Join(items, ","))
			}
		case string, float64, int, bool:
			query.Set(field, providers.ProviderStringValue(value))
		}
	}

	return query
}

func (e *envoyExecutor) Execute(ctx context.Context, req contract.ExecuteRequest) (any, error) {
	auth, err := providers.ResolveAPIKey(req.Credentials, "Envoy", providers.APIKeyHeader("x-api-key", ""))
	if err != nil {
		return nil, err
	}
	apiKey := auth.HeaderValue
	parts := strings.SplitN(strings.TrimPrefix(req.ActionID, "envoy."), "_", 2)
	if len(parts) != 2 {
		return nil, contract.Errorf(contract.ErrActionNotFound, "Unknown Envoy action %q.", req.ActionID)
	}
	verb, target := parts[0], parts[1]
	singular, resource := target, target+"s"
	if strings.HasSuffix(target, "s") {
		singular, resource = strings.TrimSuffix(target, "s"), target
	}
	fields, ok := envoyQueryFields[resource]
	if (verb != "list" && verb != "get") || !ok {
		return nil, contract.Errorf(contract.ErrActionNotFound, "Unknown Envoy action %q.", req.ActionID)
	}
	path := "/v1/" + resource
	if resource == "locations" {
		path = "/rest/v1/locations"
	}
	var query url.Values
	if verb == "list" {
		query = envoyQuery(req.Input, fields)
	} else {
		id, err := providers.ProviderInputString(req.Input, "id")
		if err != nil {
			return nil, err
		}
		path += "/" + providers.JSEncode(id)
	}
	payload, err := e.request(ctx, apiKey, path, query)
	if err != nil {
		return nil, err
	}
	meta := payload["meta"]
	if meta == nil {
		meta = map[string]any{}
	}
	if verb == "list" {
		data, ok := payload["data"].([]any)
		if !ok {
			return nil, contract.Errorf(contract.ErrProviderRequest, "Envoy response data was not an array.")
		}
		for _, item := range data {
			if _, ok := item.(map[string]any); !ok {
				return nil, contract.Errorf(contract.ErrProviderRequest, "Envoy response data item was not an object.")
			}
		}

		return map[string]any{resource: data, "meta": meta}, nil
	}
	item, ok := payload["data"].(map[string]any)
	if !ok {
		return nil, contract.Errorf(contract.ErrProviderRequest, "Envoy response data was not an object.")
	}
	return map[string]any{singular: item, "meta": meta}, nil
}

type envoyProxy struct {
	forward *providers.HTTPProxyExecutor
	baseURL string
}

func NewEnvoyProxy() *envoyProxy {
	return &envoyProxy{
		forward: &providers.HTTPProxyExecutor{MaxResponseBytes: contract.DefaultProxyMaxResponseBytes},
		baseURL: envoyAPIBaseURL,
	}
}

func (p *envoyProxy) Proxy(ctx context.Context, req contract.ProxyRequest) (*contract.ProxyResponse, error) {
	auth, err := providers.ResolveAPIKey(req.Credentials, "Envoy", providers.APIKeyHeader("x-api-key", ""))
	if err != nil {
		return nil, err
	}
	apiKey := auth.HeaderValue
	forward := *p.forward
	forward.Authorize = nil
	forward.Headers = func(string) map[string]string {
		return map[string]string{"x-api-key": apiKey, "accept": "application/json"}
	}
	raw, _ := json.Marshal(map[string]string{"baseUrl": p.baseURL, "apiKey": apiKey})
	req.Credentials = string(raw)
	response, err := forward.Proxy(ctx, req)
	if err != nil {
		return nil, providers.ProviderRedactError(err, apiKey)
	}
	response.Body = []byte(providers.ProviderRedactKey(string(response.Body), apiKey))

	return response, nil
}
