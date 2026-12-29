package devtools

import (
	"context"
	"net/http"
	"net/url"
	"strings"

	"app/services/contract"
	"app/services/providers"
)

const prerenderAPIBaseURL = "https://api.prerender.io"

type prerenderExecutor struct {
	client  *http.Client
	baseURL string
}

func NewPrerenderExecutor() *prerenderExecutor {
	return &prerenderExecutor{client: http.DefaultClient, baseURL: prerenderAPIBaseURL}
}

var prerenderActionNames = map[string]bool{
	"prerender.recache_urls":           true,
	"prerender.add_sitemap":            true,
	"prerender.clear_cache":            true,
	"prerender.get_cache_clear_status": true,
}

func (e *prerenderExecutor) Execute(ctx context.Context, req contract.ExecuteRequest) (any, error) {
	if !prerenderActionNames[req.ActionID] {
		return nil, contract.Errorf(contract.ErrActionNotFound, "Action %s is not supported.", req.ActionID)
	}
	_, secret, err := providers.ResolveAPIKeySecret(req.Credentials, "Prerender", providers.APIKeyJSONBody("prerenderToken"))
	if err != nil {
		return nil, err
	}

	var method, path string
	var body map[string]any
	expectedForbidden := false
	switch req.ActionID {
	case "prerender.recache_urls":
		urls, err := prerenderRequiredURLList(req.Input, "urls")
		if err != nil {
			return nil, err
		}
		body = map[string]any{"prerenderToken": secret, "urls": urls}
		if adaptive := providers.ProviderOptionalString(req.Input, "adaptiveType"); adaptive != "" {
			if adaptive != "mobile" && adaptive != "desktop" {
				return nil, contract.Errorf(contract.ErrInvalidInput, "adaptiveType must be mobile or desktop.")
			}
			body["adaptiveType"] = adaptive
		}
		method, path = http.MethodPost, "/recache"
	case "prerender.add_sitemap":
		u, err := prerenderRequiredURL(req.Input, "url")
		if err != nil {
			return nil, err
		}
		body = map[string]any{"prerenderToken": secret, "url": u}
		method, path = http.MethodPost, "/sitemap"
	case "prerender.clear_cache":
		query, err := providers.ProviderInputString(req.Input, "query")
		if err != nil {
			return nil, err
		}
		body = map[string]any{"prerenderToken": secret, "query": query}
		method, path, expectedForbidden = http.MethodPost, "/cache-clear", true
	case "prerender.get_cache_clear_status":
		method, path, expectedForbidden = http.MethodGet, "/cache-clear-status/"+url.PathEscape(secret), true
	}

	headers := map[string]string{"accept": "application/json"}
	if method == http.MethodPost {
		headers["content-type"] = "application/json"
	}
	raw, status, err := providers.DoProviderCall(ctx, e.client, providers.ProviderCall{
		Method:  method,
		URL:     strings.TrimRight(e.baseURL, "/") + path,
		Body:    body,
		Headers: headers,
	})
	if err != nil {
		return nil, providers.ProviderRedactError(err, secret)
	}
	if status < 200 || status >= 300 {
		if !(expectedForbidden && status == http.StatusForbidden) {
			message := providers.ProviderExtractErrorMessage(raw)
			return nil, providers.ProviderRedactError(providers.ProviderStatusError(status, message), secret)
		}
	}
	value, err := providers.ProviderJSONValue(raw)
	if err != nil {
		return nil, providers.ProviderRedactError(err, secret)
	}
	switch req.ActionID {
	case "prerender.clear_cache":
		outcome := "queued"
		if status == http.StatusForbidden {
			outcome = "in_progress"
		}
		return map[string]any{"status": outcome, "raw": value}, nil
	case "prerender.get_cache_clear_status":
		outcome := "idle"
		if status == http.StatusForbidden {
			outcome = "in_progress"
		}
		return map[string]any{"status": outcome, "raw": value}, nil
	default:
		return map[string]any{"accepted": true, "raw": value}, nil
	}
}

func prerenderRequiredURLList(input map[string]any, name string) ([]string, error) {
	items, ok := input[name].([]any)
	if !ok || len(items) == 0 {
		return nil, contract.Errorf(contract.ErrInvalidInput, "%s must be a non-empty array of URLs.", name)
	}
	result := make([]string, 0, len(items))
	for _, item := range items {
		text, ok := item.(string)
		if !ok || !prerenderValidURL(text) {
			return nil, contract.Errorf(contract.ErrInvalidInput, "Every entry in %s must be a valid URL.", name)
		}
		result = append(result, text)
	}
	return result, nil
}

func prerenderRequiredURL(input map[string]any, name string) (string, error) {
	text, err := providers.ProviderInputString(input, name)
	if err != nil {
		return "", err
	}
	if !prerenderValidURL(text) {
		return "", contract.Errorf(contract.ErrInvalidInput, "%s must be a valid URL.", name)
	}
	return text, nil
}

func prerenderValidURL(text string) bool {
	parsed, err := url.Parse(text)
	return err == nil && (parsed.Scheme == "http" || parsed.Scheme == "https") && parsed.Host != ""
}
