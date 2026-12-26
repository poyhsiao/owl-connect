package devtools

import (
	"context"
	"net/http"
	"net/url"
	"strconv"
	"strings"

	"app/services/contract"
	"app/services/providers"
)

const opengraphIOAPIBaseURL = "https://opengraph.io"

type opengraphIOExecutor struct {
	client       *http.Client
	baseURL      string
	allowPrivate bool
}

func NewOpengraphIOExecutor() *opengraphIOExecutor {
	return &opengraphIOExecutor{
		client:       http.DefaultClient,
		baseURL:      opengraphIOAPIBaseURL,
		allowPrivate: providers.AllowPrivateNetwork(),
	}
}

func (e *opengraphIOExecutor) Execute(ctx context.Context, req contract.ExecuteRequest) (any, error) {
	auth, secret, err := providers.ResolveAPIKeySecret(req.Credentials, "OpenGraph.io", providers.APIKeyQuery("app_id"))
	if err != nil {
		return nil, err
	}

	family, targetKey := "site", "site"
	switch req.ActionID {
	case "opengraph_io.extract_site", "opengraph_io.scrape_site":
	case "opengraph_io.scrape_url":
		family, targetKey = "scrape", "url"
	case "opengraph_io.capture_screenshot":
		family, targetKey = "screenshot", "url"
	default:
		return nil, contract.Errorf(contract.ErrActionNotFound, "Action %s is not supported.", req.ActionID)
	}
	targetURL, err := providers.ProviderInputString(req.Input, targetKey)
	if err != nil {
		return nil, err
	}
	parsed, err := url.Parse(targetURL)
	if err != nil || (parsed.Scheme != "https" && parsed.Scheme != "http") || parsed.Hostname() == "" {
		return nil, contract.Errorf(contract.ErrInvalidInput, "%s must be an absolute http or https URL.", targetKey)
	}
	if !e.allowPrivate {
		if err := providers.CheckPublicProviderTarget(parsed.Hostname()); err != nil {
			return nil, contract.Errorf(contract.ErrInvalidInput, "%s must not target a private address.", targetKey)
		}
	}

	query := url.Values{}
	query.Set(auth.QueryName, auth.QueryValue)
	switch family {
	case "site":
		opengraphIOSiteQuery(query, req.Input)
	case "scrape":
		opengraphIOScrapeQuery(query, req.Input)
	case "screenshot":
		opengraphIOScreenshotQuery(query, req.Input)
	}

	target := strings.TrimRight(e.baseURL, "/") + "/api/1.1/" + family + "/" + providers.JSEncode(parsed.String()) + "?" + query.Encode()
	raw, status, err := providers.DoProviderCall(ctx, e.client, providers.ProviderCall{
		Method: http.MethodGet,
		URL:    target,
	})
	if err != nil {
		return nil, providers.ProviderRedactError(err, secret)
	}
	payload, decodeErr := providers.ProviderJSONValue(raw)
	if status < 200 || status >= 300 {
		message := opengraphIOErrorMessage(payload)
		if message == "" {
			message = strings.TrimSpace(string(raw))
		}
		if message == "" {
			message = http.StatusText(status)
		}
		return nil, providers.ProviderRedactError(providers.ProviderStatusError(status, message), secret)
	}
	if decodeErr != nil {
		return nil, providers.ProviderRedactError(decodeErr, secret)
	}
	unwrapped := payload
	if record, ok := payload.(map[string]any); ok {
		if _, hasSuccessful := record["successful"]; hasSuccessful && record["data"] != nil {
			unwrapped = record["data"]
		}
	}

	switch family {
	case "site":
		record, ok := unwrapped.(map[string]any)
		if !ok {
			return nil, contract.Errorf(contract.ErrProviderRequest, "OpenGraph.io site response was not a JSON object.")
		}
		return opengraphIONormalizeSite(record), nil
	case "scrape":
		if text, ok := unwrapped.(string); ok {
			return map[string]any{"htmlContent": text}, nil
		}
		record, ok := unwrapped.(map[string]any)
		if !ok {
			return nil, contract.Errorf(contract.ErrProviderRequest, "OpenGraph.io scrape response was not a JSON object.")
		}
		html, _ := opengraphIOAnyString(record["htmlContent"], record["html_content"], record["html"])
		if html == "" {
			return nil, contract.Errorf(contract.ErrProviderRequest, "OpenGraph.io scrape response did not include html content.")
		}
		return map[string]any{
			"htmlContent": html,
			"requestInfo": opengraphIORequestInfo(opengraphIOAnyValue(record, "requestInfo", "request_info")),
			"retryInfo":   opengraphIOAnyValue(record, "retryInfo", "retry_info"),
		}, nil
	case "screenshot":
		record, ok := unwrapped.(map[string]any)
		if !ok {
			return nil, contract.Errorf(contract.ErrProviderRequest, "OpenGraph.io screenshot response was not a JSON object.")
		}
		screenshotURL, _ := opengraphIOAnyString(record["screenshotUrl"], record["screenshot_url"])
		if screenshotURL == "" {
			return nil, contract.Errorf(contract.ErrProviderRequest, "OpenGraph.io screenshot response did not include screenshotUrl.")
		}
		dimensions, _ := record["dimensions"].(map[string]any)
		width, wOK := opengraphIOInt(dimensions["width"])
		height, hOK := opengraphIOInt(dimensions["height"])
		if !wOK || !hOK {
			return nil, contract.Errorf(contract.ErrProviderRequest, "OpenGraph.io screenshot response did not include dimensions.")
		}
		return map[string]any{
			"screenshotUrl": screenshotURL, "dimensions": map[string]any{"width": width, "height": height},
			"requestInfo": opengraphIORequestInfo(opengraphIOAnyValue(record, "requestInfo", "request_info")),
		}, nil
	}

	return payload, nil
}

func opengraphIOSiteQuery(query url.Values, input map[string]any) {
	for inputKey, queryKey := range map[string]string{
		"cacheOk": "cache_ok", "fullRender": "full_render", "useProxy": "use_proxy",
		"usePremium": "use_premium", "useSuperior": "use_superior", "useAi": "use_ai",
		"autoProxy": "auto_proxy", "autoRender": "auto_render", "retry": "retry", "retryEscalate": "retry_escalate",
	} {
		opengraphIOBoolQuery(query, queryKey, input[inputKey])
	}
	for inputKey, queryKey := range map[string]string{"maxCacheAge": "max_cache_age", "maxRetries": "max_retries"} {
		opengraphIOIntQuery(query, queryKey, input[inputKey])
	}
	for inputKey, queryKey := range map[string]string{"acceptLang": "accept_lang", "proxyCountry": "proxy_country"} {
		if value := providers.ProviderOptionalString(input, inputKey); value != "" {
			query.Set(queryKey, value)
		}
	}
}

func opengraphIOScrapeQuery(query url.Values, input map[string]any) {
	for inputKey, queryKey := range map[string]string{
		"cacheOk": "cache_ok", "fullRender": "full_render", "useProxy": "use_proxy",
		"usePremium": "use_premium", "useSuperior": "use_superior", "autoProxy": "auto_proxy",
		"autoRender": "auto_render", "retry": "retry",
	} {
		opengraphIOBoolQuery(query, queryKey, input[inputKey])
	}
	if value := providers.ProviderOptionalString(input, "acceptLang"); value != "" {
		query.Set("accept_lang", value)
	}
}

func opengraphIOScreenshotQuery(query url.Values, input map[string]any) {
	for inputKey, queryKey := range map[string]string{
		"cacheOk": "cache_ok", "darkMode": "dark_mode", "fullPage": "full_page",
		"useProxy": "use_proxy", "blockCookieBanner": "block_cookie_banner",
	} {
		opengraphIOBoolQuery(query, queryKey, input[inputKey])
	}
	for inputKey, queryKey := range map[string]string{
		"quality": "quality", "captureDelay": "capture_delay", "navigationTimeout": "navigation_timeout",
	} {
		opengraphIOIntQuery(query, queryKey, input[inputKey])
	}
	for inputKey, queryKey := range map[string]string{
		"format": "format", "selector": "selector", "dimensions": "dimensions", "excludeSelectors": "exclude_selectors",
	} {
		if value := providers.ProviderOptionalString(input, inputKey); value != "" {
			query.Set(queryKey, value)
		}
	}
}

func opengraphIOBoolQuery(query url.Values, key string, value any) {
	if b, ok := value.(bool); ok {
		query.Set(key, strconv.FormatBool(b))
	}
}

func opengraphIOIntQuery(query url.Values, key string, value any) {
	switch typed := value.(type) {
	case int:
		query.Set(key, strconv.Itoa(typed))
	case float64:
		if typed == float64(int(typed)) {
			query.Set(key, strconv.Itoa(int(typed)))
		}
	}
}

func opengraphIOInt(value any) (int, bool) {
	switch typed := value.(type) {
	case int:
		return typed, true
	case float64:
		if typed == float64(int(typed)) {
			return int(typed), true
		}
	}

	return 0, false
}

func opengraphIOAnyValue(record map[string]any, keys ...string) any {
	for _, key := range keys {
		if value, ok := record[key]; ok && value != nil {
			return value
		}
	}

	return nil
}

func opengraphIOAnyString(keys ...any) (string, bool) {
	for _, key := range keys {
		if text, ok := key.(string); ok && text != "" {
			return text, true
		}
	}

	return "", false
}

func opengraphIORequestInfo(value any) map[string]any {
	record, ok := value.(map[string]any)
	if !ok {
		return nil
	}
	out := map[string]any{}
	if host, ok := record["host"].(string); ok && host != "" {
		out["host"] = host
	}
	if redirects, ok := opengraphIOInt(record["redirects"]); ok {
		out["redirects"] = redirects
	}
	if code, ok := opengraphIOInt(opengraphIOAnyValue(record, "responseCode", "response_code")); ok {
		out["responseCode"] = code
	}
	if contentType, ok := opengraphIOAnyString(opengraphIOAnyValue(record, "responseContentType", "response_content_type")); ok {
		out["responseContentType"] = contentType
	}
	if len(out) == 0 {
		return nil
	}

	return out
}

func opengraphIONormalizeSite(record map[string]any) map[string]any {
	out := map[string]any{}
	for outputKey, inputKeys := range map[string][]string{
		"hybridGraph": {"hybridGraph", "hybrid_graph"}, "openGraph": {"openGraph", "open_graph"},
		"twitterCard": {"twitterCard", "twitter_card"}, "htmlInferred": {"htmlInferred", "html_inferred"},
		"oEmbed": {"oEmbed", "oembed", "oEmbed"}, "retryInfo": {"retryInfo", "retry_info"},
		"aiSafety": {"aiSafety", "ai_safety", "AI_SAFETY"},
	} {
		if value, ok := opengraphIOAnyValue(record, inputKeys...).(map[string]any); ok {
			out[outputKey] = value
		}
	}
	if requestURL, ok := opengraphIOAnyString(opengraphIOAnyValue(record, "requestUrl", "request_url")); ok {
		out["requestUrl"] = requestURL
	}
	if info := opengraphIORequestInfo(opengraphIOAnyValue(record, "requestInfo", "request_info")); info != nil {
		out["requestInfo"] = info
	}
	if cached, ok := record["cached"].(bool); ok {
		out["cached"] = cached
	}
	if value := opengraphIOAnyValue(record, "createdAt", "created_at"); value != nil {
		if text, ok := value.(string); ok {
			out["createdAt"] = text
		}
	} else if _, exists := record["createdAt"]; exists {
		out["createdAt"] = nil
	} else if _, exists := record["created_at"]; exists {
		out["createdAt"] = nil
	}
	if domain, ok := record["domain"].(string); ok && domain != "" {
		out["domain"] = domain
	}
	if tags, ok := record["tags"].([]any); ok {
		items := make([]any, 0, len(tags))
		for _, tag := range tags {
			if object, ok := tag.(map[string]any); ok {
				items = append(items, object)
			}
		}
		if len(items) > 0 {
			out["tags"] = items
		}
	}

	return out
}

func opengraphIOErrorMessage(payload any) string {
	if text, ok := payload.(string); ok && strings.TrimSpace(text) != "" {
		return strings.TrimSpace(text)
	}
	record, ok := payload.(map[string]any)
	if !ok {
		return ""
	}
	for _, key := range []string{"error_description", "error_message", "error", "message", "detail"} {
		if text, ok := record[key].(string); ok && strings.TrimSpace(text) != "" {
			return strings.TrimSpace(text)
		}
	}

	return ""
}
