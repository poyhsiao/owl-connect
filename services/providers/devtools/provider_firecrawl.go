package devtools

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/url"
	"strconv"
	"strings"

	"app/services/contract"
	"app/services/providers"
)

const firecrawlDefaultBaseURL = "https://api.firecrawl.dev"

type firecrawlCredential struct {
	BaseURL string `json:"baseUrl"`
}

type firecrawlRoute struct {
	method  string
	path    string
	body    string // "", "direct", "crawl", "search"
	query   string // "", "historical"
	require []string
}

var firecrawlScrapeOptionAliases = map[string]string{
	"scrapeOptions_actions": "actions", "scrapeOptions_formats": "formats", "scrapeOptions_headers": "headers",
	"scrapeOptions_location": "location", "scrapeOptions_jsonOptions": "jsonOptions", "scrapeOptions_timeout": "timeout",
	"scrapeOptions_waitFor": "waitFor", "scrapeOptions_maxAge": "maxAge",
	"scrapeOptions_onlyMainContent": "onlyMainContent", "scrapeOptions_mobile": "mobile",
	"scrapeOptions_includeTags": "includeTags", "scrapeOptions_excludeTags": "excludeTags",
	"scrapeOptions_proxy": "proxy", "scrapeOptions_parsers": "parsers", "scrapeOptions_parsePDF": "parsePDF",
	"scrapeOptions_blockAds": "blockAds", "scrapeOptions_storeInCache": "storeInCache",
	"scrapeOptions_removeBase64Images": "removeBase64Images", "scrapeOptions_skipTlsVerification": "skipTlsVerification",
	"scrapeOptions_changeTrackingOptions": "changeTrackingOptions",
}

var firecrawlRoutes = map[string]firecrawlRoute{
	"firecrawl.scrape":                             {method: http.MethodPost, path: "/v2/scrape", body: "direct"},
	"firecrawl.batch_scrape":                       {method: http.MethodPost, path: "/v2/batch/scrape", body: "direct", require: []string{"urls"}},
	"firecrawl.batch_scrape_get":                   {path: "/v2/batch/scrape/{id}", require: []string{"id"}},
	"firecrawl.batch_scrape_get_errors":            {path: "/v2/batch/scrape/{id}/errors", require: []string{"id"}},
	"firecrawl.batch_scrape_cancel":                {method: http.MethodDelete, path: "/v2/batch/scrape/{id}", require: []string{"id"}},
	"firecrawl.crawl":                              {method: http.MethodPost, path: "/v2/crawl", body: "crawl", require: []string{"url"}},
	"firecrawl.crawl_v2":                           {method: http.MethodPost, path: "/v2/crawl", body: "crawl", require: []string{"url"}},
	"firecrawl.crawl_get":                          {path: "/v2/crawl/{id}", require: []string{"id"}},
	"firecrawl.get_the_status_of_a_crawl_job":      {path: "/v2/crawl/{id}", require: []string{"id"}},
	"firecrawl.crawl_get_errors":                   {path: "/v2/crawl/{id}/errors", require: []string{"id"}},
	"firecrawl.crawl_cancel":                       {method: http.MethodDelete, path: "/v2/crawl/{id}", require: []string{"id"}},
	"firecrawl.crawl_delete":                       {method: http.MethodDelete, path: "/v2/crawl/{id}", require: []string{"id"}},
	"firecrawl.crawl_list_active":                  {path: "/v2/crawl/active"},
	"firecrawl.crawl_params_preview":               {method: http.MethodPost, path: "/v2/crawl/params-preview", body: "direct", require: []string{"url", "prompt"}},
	"firecrawl.extract":                            {method: http.MethodPost, path: "/v2/extract", body: "direct", require: []string{"urls"}},
	"firecrawl.extract_get":                        {path: "/v2/extract/{id}", require: []string{"id"}},
	"firecrawl.search":                             {method: http.MethodPost, path: "/v2/search", body: "search", require: []string{"query"}},
	"firecrawl.map_multiple_urls_based_on_options": {method: http.MethodPost, path: "/v2/map", body: "direct", require: []string{"url"}},
	"firecrawl.start_agent":                        {method: http.MethodPost, path: "/v2/agent", body: "direct", require: []string{"prompt"}},
	"firecrawl.get_agent_status":                   {path: "/v2/agent/{id}", require: []string{"id"}},
	"firecrawl.agent_cancel":                       {method: http.MethodDelete, path: "/v2/agent/{id}", require: []string{"id"}},
	"firecrawl.deep_research":                      {method: http.MethodPost, path: "/v1/deep-research", body: "direct", require: []string{"query"}},
	"firecrawl.get_deep_research_status":           {path: "/v1/deep-research/{id}", require: []string{"id"}},
	"firecrawl.llms_txt_generate":                  {method: http.MethodPost, path: "/v1/llmstxt", body: "direct", require: []string{"url"}},
	"firecrawl.llms_txt_get":                       {path: "/v1/llmstxt/{id}", require: []string{"id"}},
	"firecrawl.queue_get":                          {path: "/v2/team/queue-status"},
	"firecrawl.credit_usage_get":                   {path: "/v2/team/credit-usage"},
	"firecrawl.credit_usage_get_historical":        {path: "/v2/team/credit-usage/historical", query: "historical"},
	"firecrawl.token_usage_get":                    {path: "/v2/team/token-usage"},
	"firecrawl.token_usage_get_historical":         {path: "/v2/team/token-usage/historical", query: "historical"},
}

type firecrawlExecutor struct {
	client              *http.Client
	baseURL             string
	allowPrivateNetwork bool
}

func NewFirecrawlExecutor() *firecrawlExecutor {
	return &firecrawlExecutor{client: http.DefaultClient, baseURL: firecrawlDefaultBaseURL, allowPrivateNetwork: providers.AllowPrivateNetwork()}
}

func (e *firecrawlExecutor) Execute(ctx context.Context, req contract.ExecuteRequest) (any, error) {
	route, ok := firecrawlRoutes[req.ActionID]
	if !ok {
		return nil, contract.Errorf(contract.ErrActionNotFound, "Action %s is not supported.", req.ActionID)
	}
	auth, secret, err := providers.ResolveAPIKeySecret(req.Credentials, "Firecrawl", providers.APIKeyHeader("Authorization", "Bearer "))
	if err != nil {
		return nil, err
	}
	var credential firecrawlCredential
	if err := json.Unmarshal([]byte(req.Credentials), &credential); err != nil {
		return nil, contract.Errorf(contract.ErrCredentialInvalid, "The Firecrawl Connection credential must be JSON.")
	}
	apiBase := firecrawlDefaultBaseURL
	if base := strings.TrimSpace(credential.BaseURL); base != "" {
		apiBase, err = firecrawlNormalizeBaseURL(base, e.allowPrivateNetwork)
		if err != nil {
			return nil, err
		}
	}
	if e.baseURL != "" {
		apiBase = e.baseURL
	}
	if err := firecrawlValidateInput(req.ActionID, req.Input); err != nil {
		return nil, err
	}

	path := route.path
	if strings.Contains(path, "{id}") {
		id, _ := req.Input["id"].(string)
		path = strings.ReplaceAll(path, "{id}", providers.JSEncode(id))
	}
	target := strings.TrimRight(apiBase, "/") + path
	if route.query == "historical" {
		if value, ok := req.Input["byApiKey"].(bool); ok {
			target += "?byApiKey=" + strconv.FormatBool(value)
		}
	}

	client := *e.client
	previousRedirect := client.CheckRedirect
	client.CheckRedirect = func(request *http.Request, via []*http.Request) error {
		if len(via) >= 10 {
			return errors.New("stopped after 10 redirects")
		}
		if previousRedirect != nil {
			if err := previousRedirect(request, via); err != nil {
				return err
			}
		}
		if !e.allowPrivateNetwork {
			return providers.CheckPublicProviderTarget(request.URL.Hostname())
		}

		return nil
	}
	var body any
	switch route.body {
	case "direct":
		body = firecrawlCopyBody(req.Input, nil)
	case "crawl":
		body = firecrawlCrawlBody(req.Input)
	case "search":
		body = firecrawlSearchBody(req.Input)
	}
	method := route.method
	if method == "" {
		method = http.MethodGet
	}
	raw, status, err := providers.DoProviderCall(ctx, &client, providers.ProviderCall{
		Method:  method,
		URL:     target,
		Headers: map[string]string{"Authorization": auth.HeaderValue},
		Body:    body,
	})
	if err != nil {
		return nil, providers.ProviderRedactError(err, secret)
	}
	payload, decodeErr := providers.ProviderJSONValue(raw)
	if status < 200 || status >= 300 {
		message := firecrawlErrorMessage(payload)
		if message == "" {
			message = "Firecrawl request failed with " + strconv.Itoa(status)
		}
		return nil, providers.ProviderStatusError(status, providers.ProviderRedactKey(message, secret))
	}
	if decodeErr != nil {
		return nil, providers.ProviderRedactError(decodeErr, secret)
	}
	if payload == nil {
		return map[string]any{}, nil
	}

	return payload, nil
}

func firecrawlNormalizeBaseURL(raw string, allowPrivateNetwork bool) (string, error) {
	parsed, err := url.Parse(raw)
	if err != nil || (parsed.Scheme != "http" && parsed.Scheme != "https") || parsed.Host == "" {
		return "", contract.Errorf(contract.ErrInvalidInput, "baseUrl must be an absolute HTTP or HTTPS URL.")
	}
	if parsed.User != nil {
		return "", contract.Errorf(contract.ErrInvalidInput, "baseUrl must not include credentials.")
	}
	if !allowPrivateNetwork {
		if err := providers.CheckPublicProviderTarget(parsed.Hostname()); err != nil {
			return "", contract.Errorf(contract.ErrInvalidInput, "baseUrl must not target a private address.")
		}
	}
	parsed.RawQuery, parsed.Fragment = "", ""
	parsed.Path = strings.TrimRight(parsed.Path, "/")

	return parsed.String(), nil
}

func firecrawlValidateInput(action string, input map[string]any) error {
	route := firecrawlRoutes[action]
	for _, key := range route.require {
		if key == "urls" {
			list, ok := input[key].([]any)
			if !ok || len(list) == 0 {
				return contract.Errorf(contract.ErrInvalidInput, "urls must be a non-empty array.")
			}
			continue
		}
		if _, err := providers.ProviderInputString(input, key); err != nil {
			return err
		}
	}
	proxy := providers.ProviderOptionalString(input, "proxy")
	if proxy != "" {
		allowed := map[string]bool{"basic": true, "stealth": true, "auto": true}
		if action == "firecrawl.scrape" {
			allowed = map[string]bool{"basic": true, "enhanced": true, "auto": true}
		}
		if !allowed[proxy] {
			return contract.Errorf(contract.ErrInvalidInput, "proxy is not a supported value.")
		}
	}
	if optionProxy := providers.ProviderOptionalString(input, "scrapeOptions_proxy"); optionProxy != "" && optionProxy != "basic" && optionProxy != "stealth" && optionProxy != "auto" {
		return contract.Errorf(contract.ErrInvalidInput, "scrapeOptions_proxy must be basic, stealth, or auto.")
	}
	if value, ok, err := providers.ProviderOptionalInt(input, "timeout"); err != nil || (ok && (value < 1000 || value > 300000)) {
		return contract.Errorf(contract.ErrInvalidInput, "timeout must be between 1000 and 300000.")
	}

	return nil
}

func firecrawlCopyBody(input map[string]any, skip map[string]bool) map[string]any {
	out := map[string]any{}
	for key, value := range input {
		if skip != nil && skip[key] {
			continue
		}
		if value != nil {
			out[key] = value
		}
	}

	return out
}

func firecrawlCrawlBody(input map[string]any) map[string]any {
	skip := map[string]bool{"scrapeOptions": true}
	for key := range firecrawlScrapeOptionAliases {
		skip[key] = true
	}
	body := firecrawlCopyBody(input, skip)
	scrapeOptions := map[string]any{}
	if existing, ok := input["scrapeOptions"].(map[string]any); ok {
		for key, value := range existing {
			if value != nil {
				scrapeOptions[key] = value
			}
		}
	}
	for alias, target := range firecrawlScrapeOptionAliases {
		if value := input[alias]; value != nil {
			scrapeOptions[target] = value
		}
	}
	if len(scrapeOptions) > 0 {
		body["scrapeOptions"] = scrapeOptions
	}

	return body
}

func firecrawlSearchBody(input map[string]any) map[string]any {
	body := firecrawlCopyBody(input, map[string]bool{"formats": true})
	if formats, ok := input["formats"].([]any); ok {
		scrapeOptions, _ := body["scrapeOptions"].(map[string]any)
		if scrapeOptions == nil {
			scrapeOptions = map[string]any{}
		}
		scrapeOptions["formats"] = formats
		body["scrapeOptions"] = scrapeOptions
	}

	return body
}

func firecrawlErrorMessage(payload any) string {
	if text, ok := payload.(string); ok && text != "" {
		return text
	}
	object, ok := payload.(map[string]any)
	if !ok {
		return ""
	}
	if text, ok := object["error"].(string); ok && text != "" {
		return text
	}
	if nested, ok := object["error"].(map[string]any); ok {
		if text, ok := nested["message"].(string); ok && text != "" {
			return text
		}
	}
	if text, ok := object["message"].(string); ok && text != "" {
		return text
	}
	if data, ok := object["data"].(map[string]any); ok {
		if text, ok := data["error"].(string); ok && text != "" {
			return text
		}
	}

	return ""
}
