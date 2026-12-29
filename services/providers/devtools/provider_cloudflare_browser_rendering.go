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

const cloudflarebrowserrenderingAPIBaseURL = "https://api.cloudflare.com/client/v4"

type CloudflareBrowserRenderingRoute struct {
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

var cloudflarebrowserrenderingRequiredFields = map[string][]string{
	"cloudflare_browser_rendering.get_html_content": nil,
	"cloudflare_browser_rendering.get_json":         nil,
	"cloudflare_browser_rendering.get_links":        nil,
	"cloudflare_browser_rendering.get_markdown":     nil,
	"cloudflare_browser_rendering.list_accounts":    nil,
	"cloudflare_browser_rendering.scrape_elements":  []string{"elements"},
}

var cloudflarebrowserrenderingRoutes = map[string]CloudflareBrowserRenderingRoute{
	"cloudflare_browser_rendering.get_html_content": {
		Method:   "POST",
		Path:     "/accounts/{accountId}/browser-rendering/content",
		PathKeys: []string{"accountId"},
		Query:    []string{"cacheTtl"},
		QueryMap: map[string]string{
			"cacheTTL": "cacheTtl",
		},
		Body: []string{"url", "html", "cacheTtl", "actionTimeout", "bestAttempt", "gotoOptions", "setJavaScriptEnabled", "userAgent", "viewport", "waitForSelector", "waitForTimeout"},
	},
	"cloudflare_browser_rendering.get_json": {
		Method:   "POST",
		Path:     "/accounts/{accountId}/browser-rendering/json",
		PathKeys: []string{"accountId"},
		Query:    []string{"cacheTtl"},
		QueryMap: map[string]string{
			"cacheTTL": "cacheTtl",
		},
		Body: []string{"url", "html", "cacheTtl", "actionTimeout", "bestAttempt", "gotoOptions", "setJavaScriptEnabled", "userAgent", "viewport", "waitForSelector", "waitForTimeout", "prompt", "responseFormat"},
	},
	"cloudflare_browser_rendering.get_links": {
		Method:   "POST",
		Path:     "/accounts/{accountId}/browser-rendering/links",
		PathKeys: []string{"accountId"},
		Query:    []string{"cacheTtl"},
		QueryMap: map[string]string{
			"cacheTTL": "cacheTtl",
		},
		Body: []string{"url", "html", "cacheTtl", "actionTimeout", "bestAttempt", "gotoOptions", "setJavaScriptEnabled", "userAgent", "viewport", "waitForSelector", "waitForTimeout", "excludeExternalLinks", "visibleLinksOnly"},
	},
	"cloudflare_browser_rendering.get_markdown": {
		Method:   "POST",
		Path:     "/accounts/{accountId}/browser-rendering/markdown",
		PathKeys: []string{"accountId"},
		Query:    []string{"cacheTtl"},
		QueryMap: map[string]string{
			"cacheTTL": "cacheTtl",
		},
		Body: []string{"url", "html", "cacheTtl", "actionTimeout", "bestAttempt", "gotoOptions", "setJavaScriptEnabled", "userAgent", "viewport", "waitForSelector", "waitForTimeout"},
	},
	"cloudflare_browser_rendering.list_accounts": {
		Method: "GET",
		Path:   "/accounts",
		Query:  []string{"page", "perPage"},
		QueryMap: map[string]string{
			"per_page": "perPage",
		},
	},
	"cloudflare_browser_rendering.scrape_elements": {
		Method:   "POST",
		Path:     "/accounts/{accountId}/browser-rendering/scrape",
		PathKeys: []string{"accountId"},
		Query:    []string{"cacheTtl"},
		QueryMap: map[string]string{
			"cacheTTL": "cacheTtl",
		},
		Body: []string{"url", "html", "cacheTtl", "actionTimeout", "bestAttempt", "gotoOptions", "setJavaScriptEnabled", "userAgent", "viewport", "waitForSelector", "waitForTimeout", "elements"},
	},
}

type CloudflareBrowserRenderingExecutor struct {
	client  *http.Client
	baseURL string
}

func NewCloudflareBrowserRenderingExecutor() *CloudflareBrowserRenderingExecutor {
	return &CloudflareBrowserRenderingExecutor{client: http.DefaultClient, baseURL: cloudflarebrowserrenderingAPIBaseURL}
}

func (e *CloudflareBrowserRenderingExecutor) Execute(ctx context.Context, req contract.ExecuteRequest) (any, error) {
	route, ok := cloudflarebrowserrenderingRoutes[req.ActionID]
	if !ok {
		return nil, contract.Errorf(contract.ErrActionNotFound, "Action %s is not supported.", req.ActionID)
	}
	secret, tokenType, oauthValues, err := providers.ProviderOAuthCredential(req.Credentials, "Cloudflare Browser Run")
	if err != nil {
		return nil, err
	}
	_ = tokenType

	input := make(map[string]any, len(req.Input)+len(oauthValues))
	for key, value := range oauthValues {
		input[key] = value
	}
	for key, value := range req.Input {
		input[key] = value
	}
	if strings.TrimSpace(providers.ProviderOptionalString(input, "accountId")) == "" {
		if account := strings.TrimSpace(oauthValues["accountId"]); account != "" {
			copied := make(map[string]any, len(input)+1)
			for k, v := range input {
				copied[k] = v
			}
			copied["accountId"] = account
			input = copied
		}
	}
	if input["accountId"] == nil && oauthValues["accountId"] != "" {
		copied := make(map[string]any, len(input)+1)
		for k, v := range input {
			copied[k] = v
		}
		copied["accountId"] = oauthValues["accountId"]
		input = copied
	}
	for _, field := range cloudflarebrowserrenderingRequiredFields[req.ActionID] {
		if err := cloudflarebrowserrenderingRequireField(input, field); err != nil {
			return nil, err
		}
	}
	for _, field := range route.ExtraRequired {
		if err := cloudflarebrowserrenderingRequireField(input, field); err != nil {
			return nil, err
		}
	}

	path := route.Path
	if providers.ProviderOptionalString(input, "accountId") == "" {
		if accountID := strings.TrimSpace(oauthValues["accountId"]); accountID != "" {
			input["accountId"] = accountID
		}
	}

	for _, key := range route.PathKeys {
		value, err := cloudflarebrowserrenderingPathValue(input, key)
		if err != nil {
			return nil, err
		}
		path = strings.ReplaceAll(path, "{"+key+"}", value)
	}
	for segment, key := range route.PathMap {
		value, err := cloudflarebrowserrenderingPathValue(input, key)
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

	body, err := cloudflarebrowserrenderingBuildBody(input, route, secret)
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
		return nil, providers.ProviderRedactError(cloudflarebrowserrenderingStatusError(status, providers.ProviderJSONErrorMessage(raw, "message", "error", "detail", "error_description", "title")), secret)
	}
	if parseErr != nil {
		if len(strings.TrimSpace(string(raw))) == 0 {
			return map[string]any{}, nil
		}
		return nil, providers.ProviderRedactError(contract.Errorf(contract.ErrProviderRequest, "Cloudflare Browser Run"+" returned invalid JSON."), secret)
	}
	if route.OutputKey != "" {
		record, ok := payload.(map[string]any)
		if !ok {
			return nil, providers.ProviderRedactError(providers.ProviderStatusError(http.StatusBadGateway, "Cloudflare Browser Run"+" returned invalid JSON."), secret)
		}
		payload = record[route.OutputKey]
	}

	if payload == nil {
		return map[string]any{}, nil
	}
	return payload, nil
}

func cloudflarebrowserrenderingBuildBody(input map[string]any, route CloudflareBrowserRenderingRoute, secret string) (any, error) {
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

func cloudflarebrowserrenderingRequireField(input map[string]any, name string) error {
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

func cloudflarebrowserrenderingPathValue(input map[string]any, name string) (string, error) {
	if err := cloudflarebrowserrenderingRequireField(input, name); err != nil {
		return "", err
	}
	return strings.ReplaceAll(url.QueryEscape(providers.ProviderStringValue(input[name])), "+", "%20"), nil
}

func cloudflarebrowserrenderingStatusError(status int, message string) error {
	if status == http.StatusTooManyRequests {
		return &contract.RuntimeError{Code: "rate_limited", Status: status, Message: message}
	}
	if status == http.StatusBadRequest || status == http.StatusNotFound || status == http.StatusConflict || status == http.StatusUnprocessableEntity {
		return contract.Errorf(contract.ErrInvalidInput, "%s", message)
	}
	return providers.ProviderStatusError(status, message)
}
