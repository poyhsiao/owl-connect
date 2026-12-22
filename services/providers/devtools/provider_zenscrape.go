package devtools

import (
	"context"
	"encoding/json"
	"net/http"
	"net/url"
	"strconv"
	"strings"

	"app/services/contract"
	"app/services/providers"
)

const zenscrapeBaseURL = "https://app.zenscrape.com/api/v1"

type zenscrapeExecutor struct {
	client  *http.Client
	baseURL string
}

func NewZenscrapeExecutor() *zenscrapeExecutor {
	return &zenscrapeExecutor{client: http.DefaultClient, baseURL: zenscrapeBaseURL}
}

func (e *zenscrapeExecutor) Execute(ctx context.Context, req contract.ExecuteRequest) (any, error) {
	if req.ActionID != "zenscrape.fetch_url" {
		return nil, contract.Errorf(contract.ErrActionNotFound, "Action %s is not supported.", req.ActionID)
	}

	auth, err := providers.ResolveAPIKey(req.Credentials, "Zenscrape", providers.APIKeyQuery("apikey"))
	if err != nil {
		return nil, err
	}

	forwardHeaders, err := zenscrapeForwardHeaders(req.Input)
	if err != nil {
		return nil, err
	}
	query, err := zenscrapeFetchQuery(req.Input, forwardHeaders)
	if err != nil {
		return nil, err
	}

	values := url.Values{}
	values.Set(auth.QueryName, auth.QueryValue)
	for name, value := range query {
		values.Set(name, value)
	}
	headers := map[string]string{"accept": "*/*"}
	for name, value := range forwardHeaders {
		headers[name] = value
	}

	var responseHeader http.Header
	raw, status, err := providers.DoProviderCall(ctx, e.client, providers.ProviderCall{
		Method:         http.MethodGet,
		URL:            e.baseURL + "/get?" + values.Encode(),
		Headers:        headers,
		ResponseHeader: &responseHeader,
	})
	if err != nil {
		return nil, providers.ProviderRedactError(err, auth.QueryValue)
	}
	body := string(raw)
	if status < 200 || status >= 300 {
		message := zenscrapeErrorMessage(body)
		if message == "" {
			message = "Zenscrape request failed with status " + strconv.Itoa(status)
		}
		message = providers.ProviderRedactKey(message, auth.QueryValue)
		switch {
		case status == http.StatusTooManyRequests:
			return nil, providers.ProviderStatusError(http.StatusTooManyRequests, message)
		case status == http.StatusBadRequest:
			return nil, contract.Errorf(contract.ErrInvalidInput, "%s", message)
		default:
			return nil, providers.ProviderStatusError(status, message)
		}
	}

	headerValues := map[string]string{}
	for name, entries := range responseHeader {
		if len(entries) > 0 {
			headerValues[name] = entries[len(entries)-1]
		}
	}
	var contentType any
	if value := responseHeader.Get("content-type"); value != "" {
		contentType = value
	}

	return map[string]any{
		"body": body,
		"metadata": map[string]any{
			"statusCode":  status,
			"contentType": contentType,
		},
		"headers": headerValues,
	}, nil
}

func zenscrapeFetchQuery(input map[string]any, forwardHeaders map[string]string) (map[string]string, error) {
	query := map[string]string{}
	target, _ := input["url"].(string)
	if target == "" {
		return nil, contract.Errorf(contract.ErrInvalidInput, "url is required.")
	}
	query["url"] = target

	render, hasRender := input["render"].(bool)
	if value, ok := input["render"].(bool); ok {
		query["render"] = strconv.FormatBool(value)
	}
	waitForCss, _ := input["waitForCss"].(string)
	javascriptSnippet, _ := input["javascriptSnippet"].(string)
	if (waitForCss != "" || javascriptSnippet != "") && (!hasRender || !render) {
		return nil, contract.Errorf(contract.ErrInvalidInput, "waitForCss and javascriptSnippet require render to be true.")
	}
	if len(forwardHeaders) > 0 {
		if keepHeaders, ok := input["keepHeaders"].(bool); ok && !keepHeaders {
			return nil, contract.Errorf(contract.ErrInvalidInput, "customHeaders and cookies require keepHeaders to be true or omitted.")
		}
	}
	if value, ok := input["premium"].(bool); ok {
		query["premium"] = strconv.FormatBool(value)
	}
	for inputName, queryName := range map[string]string{
		"location":          "location",
		"deviceType":        "device_type",
		"waitForCss":        "wait_for_css",
		"javascriptSnippet": "javascript_snippet",
	} {
		if value, ok := input[inputName].(string); ok && value != "" {
			query[queryName] = value
		}
	}
	if value, ok, err := providers.ProviderOptionalNumber(input, "waitFor"); err != nil {
		return nil, err
	} else if ok {
		query["wait_for"] = strconv.FormatFloat(value, 'f', -1, 64)
	}
	if value, ok := input["blockAds"].(bool); ok {
		query["block_ads"] = strconv.FormatBool(value)
	}
	if values, ok := input["blockResources"].([]any); ok {
		parts := make([]string, 0, len(values))
		for _, value := range values {
			parts = append(parts, providers.ProviderStringValue(value))
		}
		query["block_resources"] = strings.Join(parts, ",")
	}
	if keepHeaders, ok := input["keepHeaders"].(bool); ok {
		query["keep_headers"] = strconv.FormatBool(keepHeaders)
	} else if len(forwardHeaders) > 0 {
		query["keep_headers"] = "true"
	}

	return query, nil
}

func zenscrapeForwardHeaders(input map[string]any) (map[string]string, error) {
	headers := map[string]string{}
	if value, exists := input["customHeaders"]; exists {
		record, ok := value.(map[string]any)
		if !ok {
			return nil, contract.Errorf(contract.ErrInvalidInput, "customHeaders must be an object.")
		}
		for name, child := range record {
			headers[name] = providers.ProviderStringValue(child)
		}
	}
	if cookies, ok := input["cookies"].(string); ok && cookies != "" {
		headers["Cookie"] = cookies
	}
	if len(headers) == 0 {
		return nil, nil
	}

	return headers, nil
}

func zenscrapeErrorMessage(body string) string {
	trimmed := strings.TrimSpace(body)
	if trimmed == "" {
		return ""
	}
	var payload any
	if err := json.Unmarshal([]byte(trimmed), &payload); err == nil {
		if message := zenscrapeFindMessage(payload); message != "" {
			return message
		}
	}
	prefix := strings.ToLower(trimmed)
	if len(prefix) > 32 {
		prefix = prefix[:32]
	}
	if strings.HasPrefix(prefix, "<!doctype") || strings.HasPrefix(prefix, "<html") {
		return "Zenscrape returned a non-JSON error response"
	}
	if len(trimmed) > 300 {
		return trimmed[:300] + "..."
	}

	return trimmed
}

func zenscrapeFindMessage(value any) string {
	record, ok := value.(map[string]any)
	if !ok {
		return ""
	}
	for _, field := range []string{"message", "error"} {
		if text, ok := record[field].(string); ok && strings.TrimSpace(text) != "" {
			return strings.TrimSpace(text)
		}
	}
	for _, child := range record {
		if message := zenscrapeFindMessage(child); message != "" {
			return message
		}
	}

	return ""
}
