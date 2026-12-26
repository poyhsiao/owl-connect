package devtools

import (
	"context"
	"net/http"

	"app/services/contract"
	"app/services/providers"
)

const parseraAPIBaseURL = "https://api.parsera.org"

type parseraExecutor struct {
	client  *http.Client
	baseURL string
}

func NewParseraExecutor() *parseraExecutor {
	return &parseraExecutor{client: http.DefaultClient, baseURL: parseraAPIBaseURL}
}

var parseraRoutes = map[string]struct {
	method string
	path   string
	body   bool
}{
	"parsera.extract":              {method: http.MethodPost, path: "/v1/extractor/extract", body: true},
	"parsera.parse":                {method: http.MethodPost, path: "/v1/extractor/parse", body: true},
	"parsera.extract_markdown":     {method: http.MethodPost, path: "/v1/extractor/extract_markdown", body: true},
	"parsera.list_llm_specs":       {path: "/llm-specs"},
	"parsera.list_proxy_countries": {path: "/proxy-countries"},
}

func (e *parseraExecutor) Execute(ctx context.Context, req contract.ExecuteRequest) (any, error) {
	route, ok := parseraRoutes[req.ActionID]
	if !ok {
		return nil, contract.Errorf(contract.ErrActionNotFound, "Action %s is not supported.", req.ActionID)
	}
	auth, secret, err := providers.ResolveAPIKeySecret(req.Credentials, "Parsera", providers.APIKeyHeader("X-API-KEY", ""))
	if err != nil {
		return nil, err
	}
	input := req.Input
	if input == nil {
		input = map[string]any{}
	}
	if route.body {
		if _, err := providers.ProviderInputString(input, "url"); err != nil && req.ActionID != "parsera.parse" {
			return nil, err
		}
		if req.ActionID == "parsera.parse" {
			if _, err := providers.ProviderInputString(input, "content"); err != nil {
				return nil, err
			}
		}
	}
	headers := map[string]string{auth.HeaderName: auth.HeaderValue, "accept": "application/json"}
	var body any
	if route.body {
		payload := providers.ProviderCompactMap(input)
		if country := providers.ProviderOptionalString(input, "proxyCountry"); country != "" {
			payload["proxy_country"] = country
			delete(payload, "proxyCountry")
		}
		body = payload
		headers["content-type"] = "application/json"
	}
	raw, status, err := providers.DoProviderCall(ctx, e.client, providers.ProviderCall{
		Method: route.method, URL: e.baseURL + route.path, Headers: headers, Body: body,
	})
	if err != nil {
		return nil, providers.ProviderRedactAll(err, secret)
	}
	payload, _ := providers.ProviderJSONValue(raw)
	if status < 200 || status >= 300 {
		return nil, providers.ProviderRedactError(providers.ProviderStatusError(status, providers.ProviderErrorMessage(payload)), secret)
	}
	if record, ok := payload.(map[string]any); ok {
		return record, nil
	}

	return map[string]any{"result": payload}, nil
}
