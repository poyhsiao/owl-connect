package devtools

import (
	"context"
	"fmt"
	"net/http"
	"net/url"
	"strconv"

	"app/services/contract"
	"app/services/providers"
)

const braveSearchBaseURL = "https://api.search.brave.com"

var braveSearchPaths = map[string]string{
	"brave_search.web_search":   "/res/v1/web/search",
	"brave_search.news_search":  "/res/v1/news/search",
	"brave_search.video_search": "/res/v1/videos/search",
	"brave_search.image_search": "/res/v1/images/search",
}

type braveSearchExecutor struct {
	client  *http.Client
	baseURL string
}

func NewBraveSearchExecutor() *braveSearchExecutor {
	return &braveSearchExecutor{client: http.DefaultClient, baseURL: braveSearchBaseURL}
}

func (e *braveSearchExecutor) Execute(ctx context.Context, req contract.ExecuteRequest) (any, error) {
	path, ok := braveSearchPaths[req.ActionID]
	if !ok {
		return nil, contract.Errorf(contract.ErrActionNotFound, "Action %s is not supported.", req.ActionID)
	}

	auth, err := providers.ResolveAPIKey(req.Credentials, "Brave Search", providers.APIKeyHeader("X-Subscription-Token", ""))
	if err != nil {
		return nil, err
	}

	query, err := braveSearchQuery(req.ActionID, req.Input)
	if err != nil {
		return nil, err
	}

	raw, status, err := providers.DoProviderCall(ctx, e.client, providers.ProviderCall{
		Method: http.MethodGet,
		URL:    e.baseURL + path + "?" + query.Encode(),
		Headers: map[string]string{
			auth.HeaderName: auth.HeaderValue,
			"accept":        "application/json",
			"user-agent":    providers.ProviderUserAgent,
		},
	})
	if err != nil {
		return nil, providers.ProviderRedactError(err, auth.HeaderValue)
	}

	payload, err := providers.ProviderJSONValue(raw)
	if err != nil {
		return nil, err
	}
	if status < 200 || status >= 300 {
		return nil, providers.ProviderRedactError(braveSearchError(status, payload), auth.HeaderValue)
	}

	if req.ActionID == "brave_search.web_search" {
		return braveSearchWebResponse(payload)
	}

	return braveSearchCollectionResponse(payload)
}

func braveSearchQuery(actionID string, input map[string]any) (url.Values, error) {
	values := url.Values{}
	query, err := providers.ProviderInputString(input, "q")
	if err != nil {
		return nil, err
	}
	values.Set("q", query)

	fields := map[string][]string{
		"brave_search.web_search": {
			"search_lang", "ui_lang", "country", "safesearch", "count", "offset", "spellcheck",
			"freshness", "result_filter", "extra_snippets", "text_decorations", "units", "operators",
			"include_fetch_metadata",
		},
		"brave_search.news_search": {
			"search_lang", "ui_lang", "country", "safesearch", "count", "offset", "spellcheck",
			"freshness", "extra_snippets", "operators", "include_fetch_metadata",
		},
		"brave_search.video_search": {
			"search_lang", "ui_lang", "country", "safesearch", "count", "offset", "spellcheck",
			"freshness", "operators", "include_fetch_metadata",
		},
		"brave_search.image_search": {"search_lang", "country", "safesearch", "count", "spellcheck"},
	}[actionID]

	for _, name := range fields {
		switch value := input[name].(type) {
		case string:
			if value != "" {
				values.Set(name, value)
			}
		case bool:
			values.Set(name, strconv.FormatBool(value))
		case float64:
			values.Set(name, strconv.FormatFloat(value, 'f', -1, 64))
		}
	}

	if actionID == "brave_search.web_search" || actionID == "brave_search.news_search" {
		switch goggles := input["goggles"].(type) {
		case string:
			if goggles != "" {
				values.Set("goggles", goggles)
			}
		case []any:
			for _, item := range goggles {
				if text, ok := item.(string); ok && text != "" {
					values.Add("goggles", text)
				}
			}
		}
	}

	return values, nil
}

func braveSearchWebResponse(payload any) (map[string]any, error) {
	record, ok := payload.(map[string]any)
	if !ok {
		return nil, contract.Errorf(contract.ErrProviderRequest, "Brave Search response must be a JSON object.")
	}

	out := map[string]any{"type": "search"}
	if value, ok := record["type"].(string); ok && value != "" {
		out["type"] = value
	}
	for _, name := range []string{
		"query", "web", "news", "videos", "locations", "discussions", "faq",
		"infobox", "mixed", "summarizer", "rich",
	} {
		value, present := record[name]
		if !present {
			continue
		}
		if value == nil {
			out[name] = nil
			continue
		}
		if object, ok := value.(map[string]any); ok {
			out[name] = object
		}
	}

	return out, nil
}

func braveSearchCollectionResponse(payload any) (map[string]any, error) {
	record, ok := payload.(map[string]any)
	if !ok {
		return nil, contract.Errorf(contract.ErrProviderRequest, "Brave Search response must be a JSON object.")
	}

	out := map[string]any{"type": "search"}
	if value, ok := record["type"].(string); ok && value != "" {
		out["type"] = value
	}
	for _, name := range []string{"query", "extra"} {
		value, present := record[name]
		if !present {
			continue
		}
		if value == nil {
			out[name] = nil
			continue
		}
		if object, ok := value.(map[string]any); ok {
			out[name] = object
		}
	}
	if value, present := record["results"]; present {
		if items, ok := value.([]any); ok {
			results := make([]map[string]any, 0, len(items))
			for _, item := range items {
				object, ok := item.(map[string]any)
				if !ok {
					return nil, contract.Errorf(contract.ErrProviderRequest, "Brave Search result item must be a JSON object.")
				}
				results = append(results, object)
			}
			out["results"] = results
		}
	}

	return out, nil
}

func braveSearchError(status int, payload any) error {
	message := braveSearchErrorMessage(payload)
	if message == "" {
		if status == 0 {
			status = 500
		}
		message = fmt.Sprintf("Brave Search request failed with %d", status)
	}
	code := braveSearchErrorCode(payload)

	switch {
	case status == http.StatusTooManyRequests || code == "QUOTA_LIMITED" || code == "RATE_LIMITED" || code == "USAGE_LIMIT_EXCEEDED":
		return providers.ProviderStatusError(http.StatusTooManyRequests, message)
	case status == http.StatusUnauthorized || code == "SUBSCRIPTION_TOKEN_INVALID" || code == "SUBSCRIPTION_NOT_FOUND":
		return providers.ProviderStatusError(http.StatusUnauthorized, message)
	case status == http.StatusBadRequest || status == http.StatusForbidden || status == http.StatusNotFound || status == http.StatusUnprocessableEntity ||
		code == "RESOURCE_NOT_ALLOWED" || code == "OPTION_NOT_IN_PLAN" || code == "INVALID_URL":
		return providers.ProviderStatusError(http.StatusBadRequest, message)
	case status >= 500 || status == 0:
		return providers.ProviderStatusError(http.StatusBadGateway, message)
	default:
		return providers.ProviderStatusError(status, message)
	}
}

func braveSearchErrorMessage(payload any) string {
	record, ok := payload.(map[string]any)
	if !ok {
		return ""
	}
	errorRecord, ok := record["error"].(map[string]any)
	if !ok {
		return ""
	}
	if detail, ok := errorRecord["detail"].(string); ok && detail != "" {
		return detail
	}
	code, _ := errorRecord["code"].(string)

	return code
}

func braveSearchErrorCode(payload any) string {
	record, ok := payload.(map[string]any)
	if !ok {
		return ""
	}
	errorRecord, ok := record["error"].(map[string]any)
	if !ok {
		return ""
	}
	code, _ := errorRecord["code"].(string)

	return code
}
