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

const netlifyAPIBaseURL = "https://api.netlify.com/api/v1"

type NetlifyRoute struct {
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

var netlifyRequiredFields = map[string][]string{
	"netlify.cancel_deploy":                       []string{"deployId"},
	"netlify.create_site":                         nil,
	"netlify.create_site_build":                   []string{"siteId"},
	"netlify.create_site_deploy_from_zip_url":     []string{"siteId", "zipUrl"},
	"netlify.delete_submission":                   []string{"submissionId"},
	"netlify.get_account":                         []string{"accountId"},
	"netlify.get_build":                           []string{"buildId"},
	"netlify.get_current_user":                    nil,
	"netlify.get_deploy":                          []string{"deployId"},
	"netlify.get_site":                            []string{"siteId"},
	"netlify.list_accounts":                       nil,
	"netlify.list_site_deploys":                   []string{"siteId"},
	"netlify.list_site_forms":                     []string{"siteId"},
	"netlify.list_sites":                          nil,
	"netlify.list_submissions":                    nil,
	"netlify.lock_deploy":                         []string{"deployId"},
	"netlify.notify_build_start":                  []string{"buildId"},
	"netlify.unlock_deploy":                       []string{"deployId"},
	"netlify.upload_deploy_file_from_url":         []string{"deployId", "path", "fileUrl"},
	"netlify.upload_deploy_function_from_zip_url": []string{"deployId", "name", "zipUrl"},
}

var netlifyRoutes = map[string]NetlifyRoute{
	"netlify.cancel_deploy": {
		Method: "POST",
		Path:   "/deploys/{deployId}/cancel",
		PathMap: map[string]string{
			"{deployId}": "deployId",
		},
	},
	"netlify.create_site": {
		Method: "POST",
		Path:   "/sites",
		Body:   []string{"name", "accountId", "customDomain", "domainAliases", "notificationEmail", "forceSsl", "configureDns"},
		BodyMap: map[string]string{
			"configure_dns":      "configureDns",
			"custom_domain":      "customDomain",
			"domain_aliases":     "domainAliases",
			"force_ssl":          "forceSsl",
			"notification_email": "notificationEmail",
		},
	},
	"netlify.create_site_build": {
		Method: "POST",
		Path:   "/sites/{siteId}/builds",
		PathMap: map[string]string{
			"{siteId}": "siteId",
		},
		Body: []string{"branch", "clearCache", "image", "templateId", "title"},
		BodyMap: map[string]string{
			"clear_cache": "clearCache",
			"template_id": "templateId",
		},
	},
	"netlify.create_site_deploy_from_zip_url": {
		Method: "POST",
		Path:   "/sites/{siteId}/deploys",
		PathMap: map[string]string{
			"{siteId}": "siteId",
		},
		Query: []string{"title"},
		Body:  []string{"zipUrl"},
	},
	"netlify.delete_submission": {
		Method: "DELETE",
		Path:   "/submissions/{submissionId}",
		PathMap: map[string]string{
			"{submissionId}": "submissionId",
		},
	},
	"netlify.get_account": {
		Method: "GET",
		Path:   "/accounts/{accountId}",
		PathMap: map[string]string{
			"{accountId}": "accountId",
		},
	},
	"netlify.get_build": {
		Method: "GET",
		Path:   "/builds/{buildId}",
		PathMap: map[string]string{
			"{buildId}": "buildId",
		},
	},
	"netlify.get_current_user": {
		Method: "GET",
		Path:   "/user",
	},
	"netlify.get_deploy": {
		Method: "GET",
		Path:   "/deploys/{deployId}",
		PathMap: map[string]string{
			"{deployId}": "deployId",
		},
	},
	"netlify.get_site": {
		Method: "GET",
		Path:   "/sites/{siteId}",
		PathMap: map[string]string{
			"{siteId}": "siteId",
		},
	},
	"netlify.list_accounts": {
		Method: "GET",
		Path:   "/accounts",
	},
	"netlify.list_site_deploys": {
		Method: "GET",
		Path:   "/sites/{siteId}/deploys",
		PathMap: map[string]string{
			"{siteId}": "siteId",
		},
		Query: []string{"page", "perPage"},
		QueryMap: map[string]string{
			"per_page": "perPage",
		},
	},
	"netlify.list_site_forms": {
		Method: "GET",
		Path:   "/sites/{siteId}/forms",
		PathMap: map[string]string{
			"{siteId}": "siteId",
		},
	},
	"netlify.list_sites": {
		Method: "GET",
		Path:   "/sites",
		Query:  []string{"page", "perPage", "name", "filter"},
		QueryMap: map[string]string{
			"per_page": "perPage",
		},
	},
	"netlify.list_submissions": {
		Method: "GET",
		Path:   "/submissions",
		Query:  []string{"siteId", "formId", "page", "perPage"},
		QueryMap: map[string]string{
			"per_page": "perPage",
		},
	},
	"netlify.lock_deploy": {
		Method: "POST",
		Path:   "/deploys/{deployId}/lock",
		PathMap: map[string]string{
			"{deployId}": "deployId",
		},
	},
	"netlify.notify_build_start": {
		Method: "POST",
		Path:   "/builds/{buildId}/start",
		PathMap: map[string]string{
			"{buildId}": "buildId",
		},
	},
	"netlify.unlock_deploy": {
		Method: "POST",
		Path:   "/deploys/{deployId}/unlock",
		PathMap: map[string]string{
			"{deployId}": "deployId",
		},
	},
	"netlify.upload_deploy_file_from_url": {
		Method: "PUT",
		Path:   "/deploys/{deployId}/files/{path}",
		PathMap: map[string]string{
			"{deployId}": "deployId",
		},
		Query: []string{"size"},
		Body:  []string{"fileUrl"},
	},
	"netlify.upload_deploy_function_from_zip_url": {
		Method: "PUT",
		Path:   "/deploys/{deployId}/functions/{name}",
		PathMap: map[string]string{
			"{deployId}": "deployId",
			"{name}":     "name",
		},
		Query: []string{"runtime", "invocation_mode", "timeout", "size"},
		QueryMap: map[string]string{
			"invocationMode": "invocation_mode",
		},
		Body: []string{"zipUrl"},
	},
}

type NetlifyExecutor struct {
	client  *http.Client
	baseURL string
}

func NewNetlifyExecutor() *NetlifyExecutor {
	return &NetlifyExecutor{client: http.DefaultClient, baseURL: netlifyAPIBaseURL}
}

func (e *NetlifyExecutor) Execute(ctx context.Context, req contract.ExecuteRequest) (any, error) {
	route, ok := netlifyRoutes[req.ActionID]
	if !ok {
		return nil, contract.Errorf(contract.ErrActionNotFound, "Action %s is not supported.", req.ActionID)
	}
	secret, tokenType, oauthValues, err := providers.ProviderOAuthCredential(req.Credentials, "Netlify")
	if err != nil {
		return nil, err
	}
	_, _ = tokenType, oauthValues

	input := req.Input
	if input == nil {
		input = map[string]any{}
	}
	for _, field := range netlifyRequiredFields[req.ActionID] {
		if err := netlifyRequireField(input, field); err != nil {
			return nil, err
		}
	}
	for _, field := range route.ExtraRequired {
		if err := netlifyRequireField(input, field); err != nil {
			return nil, err
		}
	}

	path := route.Path

	for _, key := range route.PathKeys {
		value, err := netlifyPathValue(input, key)
		if err != nil {
			return nil, err
		}
		path = strings.ReplaceAll(path, "{"+key+"}", value)
	}
	for segment, key := range route.PathMap {
		value, err := netlifyPathValue(input, key)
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

	body, err := netlifyBuildBody(input, route, secret)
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
		return nil, providers.ProviderRedactError(netlifyStatusError(status, providers.ProviderJSONErrorMessage(raw, "message", "error", "detail", "error_description", "title")), secret)
	}
	if parseErr != nil {
		if len(strings.TrimSpace(string(raw))) == 0 {
			return map[string]any{}, nil
		}
		return nil, providers.ProviderRedactError(contract.Errorf(contract.ErrProviderRequest, "Netlify"+" returned invalid JSON."), secret)
	}
	if route.OutputKey != "" {
		record, ok := payload.(map[string]any)
		if !ok {
			return nil, providers.ProviderRedactError(providers.ProviderStatusError(http.StatusBadGateway, "Netlify"+" returned invalid JSON."), secret)
		}
		payload = record[route.OutputKey]
	}

	if payload == nil {
		return map[string]any{}, nil
	}
	return payload, nil
}

func netlifyBuildBody(input map[string]any, route NetlifyRoute, secret string) (any, error) {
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

func netlifyRequireField(input map[string]any, name string) error {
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

func netlifyPathValue(input map[string]any, name string) (string, error) {
	if err := netlifyRequireField(input, name); err != nil {
		return "", err
	}
	return strings.ReplaceAll(url.QueryEscape(providers.ProviderStringValue(input[name])), "+", "%20"), nil
}

func netlifyStatusError(status int, message string) error {
	if status == http.StatusTooManyRequests {
		return &contract.RuntimeError{Code: "rate_limited", Status: status, Message: message}
	}
	if status == http.StatusBadRequest || status == http.StatusNotFound || status == http.StatusConflict || status == http.StatusUnprocessableEntity {
		return contract.Errorf(contract.ErrInvalidInput, "%s", message)
	}
	return providers.ProviderStatusError(status, message)
}
