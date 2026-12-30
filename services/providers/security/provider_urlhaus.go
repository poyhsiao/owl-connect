package security

import (
	"context"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strings"

	"app/services/contract"
	"app/services/providers"
)

const urlhausBaseURL = "https://urlhaus-api.abuse.ch"

// urlhausExecutor implements the URLhaus URL lookup action.
type urlhausExecutor struct {
	client  *http.Client
	baseURL string
}

func NewUrlhausExecutor() *urlhausExecutor {
	return &urlhausExecutor{client: http.DefaultClient, baseURL: urlhausBaseURL}
}

func (e *urlhausExecutor) Execute(ctx context.Context, req contract.ExecuteRequest) (any, error) {
	if req.ActionID != "urlhaus.lookup_url" {
		return nil, contract.Errorf(contract.ErrActionNotFound, "Action %s is not supported.", req.ActionID)
	}

	auth, err := providers.ResolveAPIKey(req.Credentials, "URLhaus", providers.APIKeyHeader("Auth-Key", ""))
	if err != nil {
		return nil, err
	}
	target, err := urlhausTarget(req.Input["url"])
	if err != nil {
		return nil, err
	}

	raw, status, err := e.post(ctx, e.baseURL+"/v1/url/", auth.HeaderValue, url.Values{"url": {target}}.Encode())
	if err != nil {
		return nil, providers.ProviderRedactError(err, auth.HeaderValue)
	}
	if status < 200 || status >= 300 {
		message := strings.TrimSpace(string(raw))
		if len(message) > 200 {
			message = message[:200]
		}
		if message == "" {
			message = fmt.Sprintf("URLhaus request failed with HTTP %d", status)
		}

		return nil, providers.ProviderStatusError(status, providers.ProviderRedactKey(message, auth.HeaderValue))
	}

	payload, err := providers.ProviderJSONValue(raw)
	if err != nil {
		return nil, contract.Errorf(contract.ErrProviderRequest, "URLhaus returned malformed JSON.")
	}
	record, _ := payload.(map[string]any)
	queryStatus := ""
	if value, ok := record["query_status"].(string); ok {
		queryStatus = strings.TrimSpace(value)
	}
	if queryStatus == "no_results" {
		return map[string]any{"found": false, "query_status": queryStatus}, nil
	}
	if queryStatus == "invalid_url" {
		return nil, contract.Errorf(contract.ErrInvalidInput, "URLhaus rejected the url as invalid.")
	}
	if queryStatus != "ok" || record == nil {
		label := queryStatus
		if label == "" {
			label = "missing"
		}

		return nil, contract.Errorf(contract.ErrProviderRequest, "URLhaus returned an unexpected query_status: %s.", label)
	}

	return map[string]any{"found": true, "query_status": queryStatus, "entry": urlhausNormalizeEntry(record)}, nil
}

func urlhausTarget(value any) (string, error) {
	text, ok := value.(string)
	if !ok || strings.TrimSpace(text) == "" {
		return "", contract.Errorf(contract.ErrInvalidInput, "url must be a valid absolute URL, for example https://example.com/payload.exe.")
	}
	target := strings.TrimSpace(text)
	parsed, err := url.Parse(target)
	if err != nil || !parsed.IsAbs() || parsed.Host == "" {
		return "", contract.Errorf(contract.ErrInvalidInput, "url must be a valid absolute URL, for example https://example.com/payload.exe.")
	}
	if parsed.Scheme != "http" && parsed.Scheme != "https" {
		return "", contract.Errorf(contract.ErrInvalidInput, "url must use the http or https scheme.")
	}

	return target, nil
}

// post sends the form-encoded request URLhaus requires; doProviderCall only
// speaks JSON bodies.
func (e *urlhausExecutor) post(ctx context.Context, endpoint, apiKey, form string) ([]byte, int, error) {
	ctx, cancel := context.WithTimeout(ctx, providers.ProviderRequestTimeout)
	defer cancel()

	request, err := http.NewRequestWithContext(ctx, http.MethodPost, endpoint, strings.NewReader(form))
	if err != nil {
		return nil, 0, contract.Errorf(contract.ErrInvalidInput, "The provider request URL is invalid.")
	}
	request.Header.Set("accept", "application/json")
	request.Header.Set("user-agent", providers.ProviderUserAgent)
	request.Header.Set("content-type", "application/x-www-form-urlencoded")
	request.Header.Set("Auth-Key", apiKey)

	response, err := providers.ProviderHTTPClient(ctx, e.client).Do(request)
	if err != nil {
		return nil, 0, contract.Errorf(contract.ErrProviderRequest, "Provider request failed: %s.", err)
	}
	defer response.Body.Close()

	raw, err := io.ReadAll(io.LimitReader(response.Body, providers.ProviderMaxResponseBytes+1))
	if err != nil {
		return nil, response.StatusCode, contract.Errorf(contract.ErrProviderRequest, "Reading the provider response failed: %s.", err)
	}
	if int64(len(raw)) > providers.ProviderMaxResponseBytes {
		return nil, response.StatusCode, contract.Errorf(contract.ErrProviderRequest, "The provider response exceeded %d bytes.", providers.ProviderMaxResponseBytes)
	}

	return raw, response.StatusCode, nil
}

func urlhausNormalizeEntry(record map[string]any) map[string]any {
	entry := make(map[string]any, len(record)+14)
	for name, value := range record {
		entry[name] = value
	}
	entry["id"] = urlhausID(record["id"])
	for _, name := range []string{"urlhaus_reference", "url", "url_status", "host", "date_added", "threat", "reporter", "larted"} {
		entry[name] = urlhausTrimmedString(record[name])
	}
	entry["last_online"] = urlhausStringOrNull(record["last_online"])
	blacklists, _ := record["blacklists"].(map[string]any)
	normalizedBlacklists := make(map[string]any, len(blacklists)+2)
	for name, value := range blacklists {
		normalizedBlacklists[name] = value
	}
	normalizedBlacklists["surbl"] = urlhausTrimmedString(blacklists["surbl"])
	normalizedBlacklists["spamhaus_dbl"] = urlhausTrimmedString(blacklists["spamhaus_dbl"])
	entry["blacklists"] = normalizedBlacklists
	if seconds, ok := record["takedown_time_seconds"].(float64); ok && seconds == float64(int(seconds)) {
		entry["takedown_time_seconds"] = int(seconds)
	} else {
		entry["takedown_time_seconds"] = nil
	}
	entry["tags"] = urlhausStringArray(record["tags"])
	payloads := []any{}
	if items, ok := record["payloads"].([]any); ok {
		payloads = make([]any, 0, len(items))
		for _, item := range items {
			payload, ok := item.(map[string]any)
			if !ok {
				payloads = append(payloads, map[string]any{})
				continue
			}
			payloads = append(payloads, urlhausNormalizePayload(payload))
		}
	}
	entry["payloads"] = payloads

	return entry
}

func urlhausNormalizePayload(record map[string]any) map[string]any {
	payload := make(map[string]any, len(record)+8)
	for name, value := range record {
		payload[name] = value
	}
	for _, name := range []string{"firstseen", "file_type", "response_md5", "response_sha256", "urlhaus_download"} {
		payload[name] = urlhausTrimmedString(record[name])
	}
	payload["filename"] = urlhausStringOrNull(record["filename"])
	payload["signature"] = urlhausStringOrNull(record["signature"])
	payload["response_size"] = urlhausSize(record["response_size"])

	return payload
}

func urlhausID(value any) string {
	switch typed := value.(type) {
	case string:
		return typed
	case float64:
		return fmt.Sprintf("%d", int64(typed))
	default:
		return ""
	}
}

func urlhausTrimmedString(value any) string {
	text, ok := value.(string)
	if !ok {
		return ""
	}

	return strings.TrimSpace(text)
}

func urlhausStringOrNull(value any) any {
	if text := urlhausTrimmedString(value); text != "" {
		return text
	}

	return nil
}

func urlhausStringArray(value any) []any {
	items, ok := value.([]any)
	if !ok {
		return []any{}
	}
	result := make([]any, 0, len(items))
	for _, item := range items {
		text, ok := item.(string)
		if !ok {
			return []any{}
		}
		result = append(result, text)
	}

	return result
}

func urlhausSize(value any) string {
	if number, ok := value.(float64); ok {
		return fmt.Sprintf("%d", int64(number))
	}

	return urlhausTrimmedString(value)
}
