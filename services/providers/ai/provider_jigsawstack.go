package ai

import (
	"context"
	"net/http"
	"net/url"
	"strings"

	"app/services/contract"
	"app/services/providers"
)

const jigsawstackDefaultBaseURL = "https://api.jigsawstack.com"

// JigsawstackExecutor implements the JigsawStack web and AI API actions.
type JigsawstackExecutor struct {
	Client  *http.Client
	BaseURL string
}

func NewJigsawstackExecutor() *JigsawstackExecutor {
	return &JigsawstackExecutor{Client: http.DefaultClient, BaseURL: jigsawstackDefaultBaseURL}
}

func (e *JigsawstackExecutor) baseURL() string {
	if strings.TrimSpace(e.BaseURL) == "" {
		return jigsawstackDefaultBaseURL
	}
	return strings.TrimRight(e.BaseURL, "/")
}

func (e *JigsawstackExecutor) Execute(ctx context.Context, req contract.ExecuteRequest) (any, error) {
	auth, apiKey, err := providers.ResolveAPIKeySecret(req.Credentials, "JigsawStack", providers.APIKeyHeader("x-api-key", ""))
	if err != nil {
		return nil, err
	}

	action := strings.TrimPrefix(req.ActionID, "jigsawstack.")
	var method, path string
	var query url.Values
	var body map[string]any
	switch action {
	case "search_web":
		if _, err := providers.ProviderInputString(req.Input, "query"); err != nil {
			return nil, err
		}
		if err := jigsawstackEnum(req.Input, "safeSearch", "moderate", "strict", "off"); err != nil {
			return nil, err
		}
		method, path = http.MethodPost, "/v1/web/search"
		body = jigsawstackPick(req.Input, map[string]string{
			"query": "query", "aiOverview": "ai_overview", "safeSearch": "safe_search", "spellCheck": "spell_check",
			"byoUrls": "byo_urls", "countryCode": "country_code", "autoScrape": "auto_scrape", "maxResults": "max_results",
		})
	case "get_search_suggestions":
		method, path = http.MethodGet, "/v1/web/search/suggest"
		if q := providers.ProviderOptionalString(req.Input, "query"); q != "" {
			query = url.Values{"query": {q}}
		}
	case "translate_text":
		if _, err := providers.ProviderInputString(req.Input, "text"); err != nil {
			return nil, err
		}
		if _, err := providers.ProviderInputString(req.Input, "targetLanguage"); err != nil {
			return nil, err
		}
		method, path = http.MethodPost, "/v1/ai/translate"
		body = jigsawstackPick(req.Input, map[string]string{
			"text": "text", "targetLanguage": "target_language", "currentLanguage": "current_language",
		})
	case "summarize_text":
		if !jigsawstackPresent(req.Input, "text") && !jigsawstackPresent(req.Input, "url") && !jigsawstackPresent(req.Input, "fileStoreKey") {
			return nil, contract.Errorf(contract.ErrInvalidInput, "one of text, url, or fileStoreKey is required.")
		}
		if err := jigsawstackEnum(req.Input, "type", "text", "points"); err != nil {
			return nil, err
		}
		if n, ok, err := providers.ProviderOptionalInt(req.Input, "maxPoints"); err != nil {
			return nil, err
		} else if ok && (n < 1 || n > 100) {
			return nil, contract.Errorf(contract.ErrInvalidInput, "maxPoints must be between 1 and 100.")
		}
		if n, ok, err := providers.ProviderOptionalInt(req.Input, "maxCharacters"); err != nil {
			return nil, err
		} else if ok && n < 1 {
			return nil, contract.Errorf(contract.ErrInvalidInput, "maxCharacters must be a positive integer.")
		}
		method, path = http.MethodPost, "/v1/ai/summary"
		body = jigsawstackPick(req.Input, map[string]string{
			"text": "text", "url": "url", "fileStoreKey": "file_store_key", "type": "type",
			"maxPoints": "max_points", "maxCharacters": "max_characters",
		})
	case "check_spam":
		method, path = http.MethodPost, "/v1/validate/spam_check"
		body = jigsawstackPick(req.Input, map[string]string{"text": "text"})
	case "check_profanity":
		if _, err := providers.ProviderInputString(req.Input, "text"); err != nil {
			return nil, err
		}
		method, path = http.MethodPost, "/v1/validate/profanity"
		body = jigsawstackPick(req.Input, map[string]string{"text": "text", "censorReplacement": "censor_replacement"})
	default:
		return nil, contract.Errorf(contract.ErrActionNotFound, "Action %s is not supported.", req.ActionID)
	}

	target := e.baseURL() + path
	if len(query) > 0 {
		target += "?" + query.Encode()
	}
	client := e.Client
	if client == nil {
		client = http.DefaultClient
	}
	call := providers.ProviderCall{
		Method:  method,
		URL:     target,
		Headers: map[string]string{"x-api-key": auth.HeaderValue},
	}
	if len(body) > 0 {
		call.Body = body
	}
	raw, status, err := providers.DoProviderCall(ctx, client, call)
	if err != nil {
		return nil, providers.ProviderRedactError(err, apiKey)
	}
	payload, err := providers.ProviderJSONObject(raw, "JigsawStack")
	if err != nil {
		return nil, providers.ProviderRedactError(err, apiKey)
	}
	if status < 200 || status >= 300 {
		return nil, providers.ProviderRedactError(providers.ProviderStatusError(status, jigsawstackErrorMessage(payload)), apiKey)
	}

	out := map[string]any{
		"success": jigsawstackBool(payload["success"], true),
		"logId":   payload["log_id"],
		"usage":   payload["_usage"],
		"raw":     payload,
	}
	switch action {
	case "search_web":
		out["query"] = payload["query"]
		out["aiOverview"] = payload["ai_overview"]
		out["spellFixed"] = payload["spell_fixed"]
		out["isSafe"] = payload["is_safe"]
		out["results"] = jigsawstackObjects(payload["results"])
		out["links"] = jigsawstackStrings(payload["links"])
		out["imageUrls"] = jigsawstackStrings(payload["image_urls"])
		out["geoResults"] = jigsawstackObjects(payload["geo_results"])
	case "get_search_suggestions":
		out["suggestions"] = jigsawstackStrings(payload["suggestions"])
	case "translate_text":
		out["translatedText"] = payload["translated_text"]
	case "summarize_text":
		out["summary"] = payload["summary"]
	case "check_spam":
		out["check"] = payload["check"]
	case "check_profanity":
		out["message"] = payload["message"]
		out["cleanText"] = payload["clean_text"]
		out["profanities"] = jigsawstackObjects(payload["profanities"])
		out["profanitiesFound"] = payload["profanities_found"]
	}
	return out, nil
}

func jigsawstackPresent(input map[string]any, key string) bool {
	value, ok := input[key]
	return ok && value != nil && value != ""
}

func jigsawstackPick(input map[string]any, fields map[string]string) map[string]any {
	out := map[string]any{}
	for from, to := range fields {
		if value, ok := input[from]; ok && value != nil {
			out[to] = value
		}
	}
	return out
}

func jigsawstackEnum(input map[string]any, key string, allowed ...string) error {
	value, ok := input[key].(string)
	if !ok || value == "" {
		return nil
	}
	for _, candidate := range allowed {
		if value == candidate {
			return nil
		}
	}
	return contract.Errorf(contract.ErrInvalidInput, "%s must be one of %s.", key, strings.Join(allowed, ", "))
}

func jigsawstackBool(value any, fallback bool) bool {
	if typed, ok := value.(bool); ok {
		return typed
	}
	return fallback
}

func jigsawstackStrings(value any) []any {
	items, _ := value.([]any)
	out := []any{}
	for _, item := range items {
		if text, ok := item.(string); ok {
			out = append(out, text)
		}
	}
	return out
}

func jigsawstackObjects(value any) []any {
	items, _ := value.([]any)
	out := []any{}
	for _, item := range items {
		if record, ok := item.(map[string]any); ok {
			out = append(out, record)
		}
	}
	return out
}

func jigsawstackErrorMessage(payload map[string]any) string {
	if text, ok := payload["message"].(string); ok && strings.TrimSpace(text) != "" {
		return text
	}
	switch errValue := payload["error"].(type) {
	case string:
		if strings.TrimSpace(errValue) != "" {
			return errValue
		}
	case map[string]any:
		if text, ok := errValue["message"].(string); ok && strings.TrimSpace(text) != "" {
			return text
		}
	}
	return ""
}
