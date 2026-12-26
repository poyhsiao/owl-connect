package devtools

import (
	"context"
	"net/http"
	"net/url"
	"strings"

	"app/services/contract"
	"app/services/providers"
)

const swaggerhubBaseURL = "https://api.swaggerhub.com"

type swaggerhubExecutor struct {
	client  *http.Client
	baseURL string
}

func NewSwaggerhubExecutor() *swaggerhubExecutor {
	return &swaggerhubExecutor{client: http.DefaultClient, baseURL: swaggerhubBaseURL}
}

type swaggerhubRoute struct {
	path       string
	params     map[string]string
	query      []string
	definition bool
	templates  bool
	project    bool
}

var swaggerhubRoutes = map[string]swaggerhubRoute{
	"swaggerhub.search_registry_specs": {path: "/specs", query: []string{"query", "state", "page", "limit", "sort", "order"}},
	"swaggerhub.search_apis":           {path: "/apis", query: []string{"query", "state", "page", "limit", "sort", "order"}},
	"swaggerhub.list_owner_apis": {
		path: "/apis/{owner}", params: map[string]string{"owner": "owner"},
		query: []string{"page", "limit", "sort", "order"},
	},
	"swaggerhub.list_api_versions": {
		path: "/apis/{owner}/{apiName}", params: map[string]string{"owner": "owner", "apiName": "apiName"},
	},
	"swaggerhub.get_api_definition": {
		path:   "/apis/{owner}/{apiName}/{version}/swagger.json",
		params: map[string]string{"owner": "owner", "apiName": "apiName", "version": "version"},
		query:  []string{"resolved", "flatten"}, definition: true,
	},
	"swaggerhub.search_domains": {path: "/domains", query: []string{"query", "state", "page", "limit", "sort", "order"}},
	"swaggerhub.list_owner_domains": {
		path: "/domains/{owner}", params: map[string]string{"owner": "owner"},
		query: []string{"page", "limit", "sort", "order"},
	},
	"swaggerhub.list_domain_versions": {
		path: "/domains/{owner}/{domainName}", params: map[string]string{"owner": "owner", "domainName": "domainName"},
	},
	"swaggerhub.get_domain_definition": {
		path:   "/domains/{owner}/{domainName}/{version}/domain.json",
		params: map[string]string{"owner": "owner", "domainName": "domainName", "version": "version"}, definition: true,
	},
	"swaggerhub.list_templates": {path: "/templates", query: []string{"owner"}, templates: true},
	"swaggerhub.list_template_versions": {
		path: "/templates/{owner}/{templateId}", params: map[string]string{"owner": "owner", "templateId": "templateId"},
	},
	"swaggerhub.get_template_definition": {
		path:   "/templates/{owner}/{templateId}/{version}",
		params: map[string]string{"owner": "owner", "templateId": "templateId", "version": "version"},
		query:  []string{"flatten"}, definition: true,
	},
	"swaggerhub.list_projects": {
		path: "/projects/{owner}", params: map[string]string{"owner": "owner"},
		query: []string{"nameOnly", "page", "limit", "order"}, project: true,
	},
	"swaggerhub.get_project": {
		path: "/projects/{owner}/{projectId}", params: map[string]string{"owner": "owner", "projectId": "projectId"}, project: true,
	},
}

func (e *swaggerhubExecutor) Execute(ctx context.Context, req contract.ExecuteRequest) (any, error) {
	route, ok := swaggerhubRoutes[req.ActionID]
	if !ok {
		return nil, contract.Errorf(contract.ErrActionNotFound, "Action %s is not supported.", req.ActionID)
	}
	secret, err := providers.ProviderAPIKey(req.Credentials, "SwaggerHub", true)
	if err != nil {
		return nil, err
	}
	if secret == "" {
		return nil, contract.Errorf(contract.ErrCredentialInvalid, "The SwaggerHub Connection needs an apiKey.")
	}
	input := req.Input
	if input == nil {
		input = map[string]any{}
	}
	for name := range route.params {
		if _, err := providers.ProviderInputString(input, name); err != nil {
			return nil, err
		}
	}
	path := route.path
	for placeholder, key := range route.params {
		value, _ := providers.ProviderInputString(input, key)
		path = strings.ReplaceAll(path, "{"+placeholder+"}", providers.JSEncode(value))
	}
	format := providers.ProviderOptionalString(input, "format")
	if format == "" {
		format = "json"
	}
	if format != "json" && format != "yaml" {
		return nil, contract.Errorf(contract.ErrInvalidInput, "format must be json or yaml.")
	}
	if route.definition && format == "yaml" {
		path = strings.Replace(path, "/swagger.json", "/swagger.yaml", 1)
		path = strings.Replace(path, "/domain.json", "/domain.yaml", 1)
	}
	query := url.Values{}
	for _, key := range route.query {
		if value, ok := input[key]; ok && value != nil {
			query.Set(key, providers.ProviderQueryString(value))
		}
	}
	target := strings.TrimRight(e.baseURL, "/") + "/" + strings.TrimLeft(path, "/")
	if len(query) > 0 {
		target += "?" + query.Encode()
	}
	accept := "application/json"
	if route.definition && format == "yaml" {
		accept = "application/yaml"
	}
	var responseHeader http.Header
	raw, status, err := providers.DoProviderCall(ctx, e.client, providers.ProviderCall{
		Method: http.MethodGet, URL: target,
		Headers:        map[string]string{"accept": accept, "authorization": secret},
		ResponseHeader: &responseHeader,
	})
	if err != nil {
		return nil, providers.ProviderRedactError(err, secret)
	}
	if status < 200 || status >= 300 {
		message := providers.ProviderRESTMessage(raw)
		if message == "" {
			message = "SwaggerHub request failed with HTTP " + http.StatusText(status)
		}
		message = providers.ProviderRedactKey(message, secret)
		if status == http.StatusTooManyRequests {
			return nil, &contract.RuntimeError{Code: "rate_limited", Status: status, Message: message}
		}
		if status >= 400 && status < 500 {
			return nil, contract.Errorf(contract.ErrInvalidInput, "%s", message)
		}
		return nil, providers.ProviderRedactError(providers.ProviderStatusError(status, message), secret)
	}

	contentType := ""
	if responseHeader != nil {
		contentType = responseHeader.Get("Content-Type")
	}
	if route.definition {
		definition := any(string(raw))
		if format == "json" {
			payload, err := providers.ProviderJSONObject(raw, "SwaggerHub")
			if err != nil {
				return nil, providers.ProviderRedactError(err, secret)
			}
			definition = payload
		}
		return map[string]any{"format": format, "contentType": contentType, "definition": definition}, nil
	}
	record, err := providers.ProviderJSONObject(raw, "SwaggerHub")
	if err != nil {
		return nil, providers.ProviderRedactError(err, secret)
	}
	if route.project {
		out := map[string]any{"project": record}
		if req.ActionID == "swaggerhub.list_projects" {
			out = map[string]any{"listing": record, "projects": swaggerhubArrayField(record, "projects")}
		}
		return out, nil
	}
	if route.templates {
		items := swaggerhubArrayField(record, "templates")
		if len(items) == 0 {
			items = swaggerhubArrayField(record, "items")
		}
		if len(items) == 0 {
			items = swaggerhubArrayField(record, "data")
		}
		if len(items) == 0 {
			items = swaggerhubArrayField(record, "results")
		}
		if len(items) == 0 && (record["id"] != nil || record["title"] != nil) {
			items = []any{record}
		}
		return map[string]any{"templates": items, "raw": record}, nil
	}
	items := swaggerhubArrayField(record, "apis")
	if len(items) == 0 {
		items = swaggerhubArrayField(record, "domains")
	}
	if len(items) == 0 {
		items = swaggerhubArrayField(record, "versions")
	}
	if len(items) == 0 {
		items = swaggerhubArrayField(record, "templates")
	}
	return map[string]any{"listing": record, "items": items}, nil
}

func swaggerhubArrayField(record map[string]any, key string) []any {
	items, ok := record[key].([]any)
	if !ok {
		return []any{}
	}
	out := make([]any, 0, len(items))
	for _, item := range items {
		if _, ok := item.(map[string]any); ok {
			out = append(out, item)
		}
	}
	return out
}
