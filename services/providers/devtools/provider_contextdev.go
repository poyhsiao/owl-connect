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

const contextdevAPIBaseURL = "https://api.context.dev/v1"

type contextdevEndpoint struct {
	name       string
	path       string
	method     string
	pathKeys   []string
	queryKeys  []string
	headerKeys map[string]string
}

var contextdevEndpoints = []contextdevEndpoint{
	{"submit_feedback", "/feedback", "POST", []string{}, []string{}, map[string]string{}},
	{"list_logs", "/org/logs", "GET", []string{}, []string{"from", "to", "path", "key_id", "status_code", "error_code", "errors_only", "tags", "search", "page", "limit"}, map[string]string{}},
	{"get_log", "/org/logs/{request_id}", "GET", []string{"request_id"}, []string{}, map[string]string{}},
	{"list_profiles", "/org/browser/profiles", "GET", []string{}, []string{"limit", "cursor"}, map[string]string{}},
	{"get_usage", "/org/usage", "GET", []string{}, []string{}, map[string]string{}},
	{"get_usage_history", "/org/usage/history", "GET", []string{}, []string{"from", "to", "interval", "group_by"}, map[string]string{}},
	{"list_webhook_deliveries", "/webhooks/deliveries", "POST", []string{}, []string{}, map[string]string{}},
	{"get_webhook_delivery", "/webhooks/deliveries/{delivery_id}", "GET", []string{"delivery_id"}, []string{"tags"}, map[string]string{}},
	{"list_webhook_delivery_attempts", "/webhooks/deliveries/{delivery_id}/attempts", "GET", []string{"delivery_id"}, []string{"limit", "cursor", "tags"}, map[string]string{}},
	{"retry_webhook_delivery", "/webhooks/deliveries/{delivery_id}/retry", "POST", []string{"delivery_id"}, []string{}, map[string]string{"idempotencyKey": "Idempotency-Key"}},
	{"scrape_web", "/web/scrape", "POST", []string{}, []string{}, map[string]string{}},
	{"search_news", "/news/search", "POST", []string{}, []string{}, map[string]string{}},
	{"answer_research", "/web/answers", "POST", []string{}, []string{}, map[string]string{}},
	{"parse_file", "/parse", "POST", []string{}, []string{"extension", "includeLinks", "includeImages", "shortenBase64Images", "useMainContentOnly", "ocr", "pdf", "client", "zdr", "tags"}, map[string]string{}},
	{"map_urls", "/web/urls", "GET", []string{}, []string{"domain", "includeSubdomains", "maxLinks", "sitemapUrl", "urlRegex", "excludeUrlRegex", "search", "headers", "timeoutOpts", "zdr", "tags"}, map[string]string{}},
	{"crawl_website", "/web/crawl", "POST", []string{}, []string{}, map[string]string{}},
	{"extract_data", "/web/extract", "POST", []string{}, []string{}, map[string]string{}},
	{"search_web", "/web/search", "POST", []string{}, []string{}, map[string]string{}},
	{"enrich_person", "/people/enrich", "POST", []string{}, []string{}, map[string]string{}},
	{"retrieve_brand", "/brand/retrieve", "POST", []string{}, []string{}, map[string]string{}},
	{"search_brands", "/brand/search", "GET", []string{}, []string{"query", "country", "language", "autocomplete", "queryBy", "typoTolerance", "tags"}, map[string]string{}},
	{"extract_styleguide", "/web/styleguide", "GET", []string{}, []string{"domain", "directUrl", "maxAgeMs", "timeoutOpts", "colorScheme", "zdr", "tags"}, map[string]string{}},
	{"extract_fonts", "/web/fonts", "GET", []string{}, []string{"directUrl", "domain", "maxAgeMs", "timeoutOpts", "tags"}, map[string]string{}},
	{"classify_naics", "/web/naics", "GET", []string{}, []string{"input", "minResults", "maxResults", "timeoutOpts", "zdr", "tags"}, map[string]string{}},
	{"classify_sic", "/web/sic", "GET", []string{}, []string{"input", "type", "minResults", "maxResults", "timeoutOpts", "zdr", "tags"}, map[string]string{}},
	{"prefetch_brand", "/utility/prefetch", "POST", []string{}, []string{}, map[string]string{}},
	{"create_monitor", "/monitors", "POST", []string{}, []string{}, map[string]string{}},
	{"list_monitors", "/monitors", "GET", []string{}, []string{"q", "search_by", "search_type", "status", "target_type", "change_detection_type", "tags", "tag", "limit", "cursor"}, map[string]string{}},
	{"get_monitor", "/monitors/{monitor_id}", "GET", []string{"monitor_id"}, []string{}, map[string]string{}},
	{"update_monitor", "/monitors/{monitor_id}", "PATCH", []string{"monitor_id"}, []string{}, map[string]string{}},
	{"delete_monitor", "/monitors/{monitor_id}", "DELETE", []string{"monitor_id"}, []string{}, map[string]string{}},
	{"list_monitor_runs", "/monitors/{monitor_id}/runs", "GET", []string{"monitor_id"}, []string{"status", "limit", "cursor"}, map[string]string{}},
	{"get_monitor_run", "/monitors/{monitor_id}/runs/{run_id}", "GET", []string{"monitor_id", "run_id"}, []string{}, map[string]string{}},
	{"list_monitor_changes", "/monitors/{monitor_id}/changes", "GET", []string{"monitor_id"}, []string{"tag", "since", "until", "limit", "cursor"}, map[string]string{}},
	{"list_account_runs", "/monitors/runs", "GET", []string{}, []string{"status", "limit", "cursor"}, map[string]string{}},
	{"list_monitor_credit_usage", "/monitors/credit-usage", "GET", []string{}, []string{"since", "until"}, map[string]string{}},
	{"get_monitor_limits", "/monitors/limits", "GET", []string{}, []string{}, map[string]string{}},
	{"list_changes", "/monitors/changes", "GET", []string{}, []string{"monitor_id", "target_type", "change_detection_type", "tag", "since", "until", "limit", "cursor"}, map[string]string{}},
	{"get_change", "/monitors/changes/{change_id}", "GET", []string{"change_id"}, []string{}, map[string]string{}},
	{"run_monitor_now", "/monitors/{monitor_id}/run", "POST", []string{"monitor_id"}, []string{}, map[string]string{}},
	{"rotate_monitor_webhook_secret", "/monitors/{monitor_id}/webhook/rotate-secret", "POST", []string{"monitor_id"}, []string{}, map[string]string{}},
	{"submit_batch", "/batch/submit", "POST", []string{}, []string{}, map[string]string{"idempotencyKey": "Idempotency-Key"}},
	{"list_batches", "/batch/list", "GET", []string{}, []string{"shouldIncludeUnified", "limit", "cursor", "status", "q", "search_type", "tags"}, map[string]string{}},
	{"get_batch", "/batch/{batch_id}", "GET", []string{"batch_id"}, []string{}, map[string]string{}},
	{"delete_batch", "/batch/{batch_id}", "DELETE", []string{"batch_id"}, []string{}, map[string]string{}},
	{"get_batch_results", "/batch/{batch_id}/results", "GET", []string{"batch_id"}, []string{"limit", "cursor"}, map[string]string{}},
	{"cancel_batch", "/batch/{batch_id}/cancel", "POST", []string{"batch_id"}, []string{}, map[string]string{}},
	{"search_companies", "/company/search", "POST", []string{}, []string{}, map[string]string{}},
}

var contextdevEndpointByName = func() map[string]contextdevEndpoint {
	out := make(map[string]contextdevEndpoint, len(contextdevEndpoints))
	for _, endpoint := range contextdevEndpoints {
		out["contextdev."+endpoint.name] = endpoint
	}
	return out
}()

type contextdevExecutor struct {
	client  *http.Client
	baseURL string
}

func NewContextdevExecutor() *contextdevExecutor {
	return &contextdevExecutor{client: http.DefaultClient, baseURL: contextdevAPIBaseURL}
}

func (e *contextdevExecutor) Execute(ctx context.Context, req contract.ExecuteRequest) (any, error) {
	endpoint, ok := contextdevEndpointByName[req.ActionID]
	if !ok {
		return nil, contract.Errorf(contract.ErrActionNotFound, "Action %s is not supported.", req.ActionID)
	}
	auth, secret, err := providers.ResolveAPIKeySecret(req.Credentials, "Context.dev", providers.APIKeyHeader("Authorization", "Bearer "))
	if err != nil {
		return nil, err
	}

	body := make(map[string]any, len(req.Input))
	for key, value := range req.Input {
		body[key] = value
	}
	path := endpoint.path
	for _, key := range endpoint.pathKeys {
		value, err := providers.ProviderInputString(body, key)
		if err != nil {
			return nil, err
		}
		if value == "." || value == ".." {
			return nil, contract.Errorf(contract.ErrInvalidInput, "Invalid %s.", key)
		}
		path = strings.ReplaceAll(path, "{"+key+"}", providers.JSEncode(value))
		delete(body, key)
	}
	query := url.Values{}
	for _, key := range endpoint.queryKeys {
		if value, exists := body[key]; exists && value != nil {
			query.Set(key, contextdevQueryValue(value))
		}
		delete(body, key)
	}
	headers := map[string]string{auth.HeaderName: auth.HeaderValue}
	for key, header := range endpoint.headerKeys {
		if value, exists := body[key]; exists && value != nil {
			headers[header] = providers.ProviderStringValue(value)
		}
		delete(body, key)
	}

	hasBody := endpoint.method == http.MethodPost || endpoint.method == http.MethodPatch
	if hasBody {
		headers["content-type"] = "application/json"
	}
	if endpoint.name == "scrape_web" {
		formats, _ := body["formats"].(map[string]any)
		if formats["screenshot"] == true || formats["bytes"] == true {
			return nil, contract.Errorf(contract.ErrInvalidInput, "Context.dev binary outputs require file transit and execution context.")
		}
	}

	var call providers.ProviderCall
	call.Method = endpoint.method
	call.Headers = headers
	if endpoint.name == "parse_file" {
		fileURL, err := providers.ProviderInputString(body, "fileUrl")
		if err != nil {
			return nil, err
		}
		parsed, err := url.Parse(fileURL)
		if err != nil || (parsed.Scheme != "http" && parsed.Scheme != "https") || parsed.Host == "" {
			return nil, contract.Errorf(contract.ErrInvalidInput, "fileUrl must be a public HTTP(S) URL.")
		}
		if err := providers.CheckPublicProviderTarget(parsed.Hostname()); err != nil {
			return nil, contract.Errorf(contract.ErrInvalidInput, "fileUrl must be a public HTTP(S) URL.")
		}
		rawFile, status, err := providers.DoProviderCall(ctx, e.client, providers.ProviderCall{
			Method: http.MethodGet, URL: fileURL,
		})
		if err != nil {
			return nil, providers.ProviderRedactError(err, secret)
		}
		if status < 200 || status >= 300 {
			return nil, providers.ProviderStatusError(status, "Context.dev could not download the parse file.")
		}
		call.RawBody = string(rawFile)
		call.Headers["content-type"] = "application/octet-stream"
	} else if hasBody {
		call.Body = body
	}
	target := strings.TrimRight(e.baseURL, "/") + path
	if len(query) > 0 {
		target += "?" + query.Encode()
	}
	call.URL = target

	raw, status, err := providers.DoProviderCall(ctx, e.client, call)
	if err != nil {
		return nil, providers.ProviderRedactError(err, secret)
	}
	payload, message := contextdevDecode(raw)
	if status < 200 || status >= 300 {
		message = providers.ProviderRedactKey(message, secret)
		return nil, providers.ProviderStatusError(status, message)
	}
	record, ok := payload.(map[string]any)
	if !ok {
		return nil, contract.Errorf(contract.ErrProviderRequest, "Context.dev response must be a JSON object.")
	}
	return record, nil
}

func contextdevQueryValue(value any) string {
	switch typed := value.(type) {
	case string:
		return typed
	case bool:
		return providers.ProviderStringValue(typed)
	case float64:
		return providers.ProviderStringValue(typed)
	case int:
		return providers.ProviderStringValue(typed)
	case []any:
		parts := make([]string, 0, len(typed))
		for _, item := range typed {
			parts = append(parts, providers.ProviderStringValue(item))
		}
		return strings.Join(parts, ",")
	default:
		encoded, err := json.Marshal(typed)
		if err != nil {
			return ""
		}
		return string(encoded)
	}
}

func contextdevDecode(raw []byte) (any, string) {
	value, err := providers.ProviderJSONValue(raw)
	if err != nil {
		return nil, strings.TrimSpace(string(raw))
	}
	if record, ok := value.(map[string]any); ok {
		for _, key := range []string{"message", "error", "error_code"} {
			if text, ok := record[key].(string); ok && strings.TrimSpace(text) != "" {
				return value, strings.TrimSpace(text)
			}
		}
		return value, ""
	}
	if text, ok := value.(string); ok {
		return value, strings.TrimSpace(text)
	}
	return value, ""
}
