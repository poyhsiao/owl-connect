package services

import (
	"context"
	"encoding/json"
	"net"
	"net/http"
	"net/url"
	"strconv"
	"strings"

	"app/services/contract"
)

const diffbotBaseURL = "https://api.diffbot.com"

type diffbotExecutor struct {
	client  *http.Client
	baseURL string
	resolve func(string) ([]net.IP, error)
}

func newDiffbotExecutor() *diffbotExecutor {
	return &diffbotExecutor{client: http.DefaultClient, baseURL: diffbotBaseURL, resolve: net.LookupIP}
}

func (e *diffbotExecutor) Execute(ctx context.Context, req contract.ExecuteRequest) (any, error) {
	if req.ActionID != "diffbot.extract_article" {
		return nil, contract.Errorf(contract.ErrActionNotFound, "Action %s is not supported.", req.ActionID)
	}

	auth, err := resolveAPIKey(req.Credentials, "Diffbot", apiKeyQuery("token"))
	if err != nil {
		return nil, err
	}
	target, err := e.publicTarget(req.Input["url"])
	if err != nil {
		return nil, err
	}

	query := url.Values{}
	query.Set(auth.QueryName, auth.QueryValue)
	query.Set("url", target)
	if fields, ok := req.Input["fields"].([]any); ok && len(fields) > 0 {
		query.Set("fields", diffbotJoin(fields))
	}
	if features, ok := req.Input["naturalLanguage"].([]any); ok && len(features) > 0 {
		query.Set("naturalLanguage", diffbotJoin(features))
	}
	for _, field := range []string{"proxy", "proxyAuth", "scroll", "useProxy"} {
		if value := strings.TrimSpace(providerOptionalString(req.Input, field)); value != "" {
			query.Set(field, value)
		}
	}
	for _, field := range []string{"timeout", "renderDelay", "maxTags", "tagConfidence", "categoryConfidence", "summaryNumSentences"} {
		if value, ok, err := providerOptionalNumber(req.Input, field); err != nil {
			return nil, err
		} else if ok {
			query.Set(field, strconv.FormatFloat(value, 'f', -1, 64))
		}
	}
	for _, field := range []string{"paging", "discussion"} {
		if value, ok := req.Input[field].(bool); ok {
			query.Set(field, strconv.FormatBool(value))
		}
	}

	raw, status, err := doProviderCall(ctx, e.client, providerCall{
		Method: http.MethodGet,
		URL:    e.baseURL + "/v3/article?" + query.Encode(),
	})
	if err != nil {
		return nil, providerRedactError(err, auth.QueryValue)
	}

	var payload any
	if len(strings.TrimSpace(string(raw))) > 0 {
		_ = json.Unmarshal(raw, &payload)
	}
	if status < 200 || status >= 300 {
		message := ""
		if object, ok := payload.(map[string]any); ok {
			if value, ok := object["error"].(string); ok && strings.TrimSpace(value) != "" {
				message = strings.TrimSpace(value)
			} else if value, ok := object["message"].(string); ok && strings.TrimSpace(value) != "" {
				message = strings.TrimSpace(value)
			}
		}
		if message == "" {
			message = strings.TrimSpace(string(raw))
		}
		if message == "" {
			message = "Diffbot request failed with " + strconv.Itoa(status)
		}
		message = providerRedactKey(message, auth.QueryValue)
		if status == http.StatusBadRequest {
			return nil, contract.Errorf(contract.ErrInvalidInput, "%s", message)
		}
		return nil, providerStatusError(status, message)
	}

	record, ok := payload.(map[string]any)
	if !ok {
		return nil, contract.Errorf(contract.ErrProviderRequest, "Diffbot response is not a JSON object.")
	}

	return diffbotNormalizeArticle(record), nil
}

// publicTarget validates the user-supplied extraction URL: HTTPS, no
// credentials, and not a private or reserved address.
func (e *diffbotExecutor) publicTarget(value any) (string, error) {
	text, ok := value.(string)
	if !ok || strings.TrimSpace(text) == "" {
		return "", contract.Errorf(contract.ErrInvalidInput, "url is required.")
	}
	parsed, err := url.Parse(strings.TrimSpace(text))
	if err != nil || parsed.Hostname() == "" {
		return "", contract.Errorf(contract.ErrInvalidInput, "url must be a valid public URL.")
	}
	if parsed.Scheme != "https" || parsed.User != nil {
		return "", contract.Errorf(contract.ErrInvalidInput, "url must use https and must not include credentials.")
	}

	host := parsed.Hostname()
	if ip := net.ParseIP(host); ip != nil {
		if blockedProxyIP(ip) {
			return "", contract.Errorf(contract.ErrInvalidInput, "url must not target a private address.")
		}
	} else {
		resolve := e.resolve
		if resolve == nil {
			resolve = net.LookupIP
		}
		ips, err := resolve(host)
		if err != nil || len(ips) == 0 {
			return "", contract.Errorf(contract.ErrInvalidInput, "url host could not be resolved.")
		}
		for _, ip := range ips {
			if blockedProxyIP(ip) {
				return "", contract.Errorf(contract.ErrInvalidInput, "url must not target a private address.")
			}
		}
	}

	return parsed.String(), nil
}

func diffbotJoin(values []any) string {
	parts := make([]string, 0, len(values))
	for _, value := range values {
		parts = append(parts, providerStringValue(value))
	}

	return strings.Join(parts, ",")
}

func providerStringValue(value any) string {
	switch typed := value.(type) {
	case string:
		return typed
	case float64:
		return strconv.FormatFloat(typed, 'f', -1, 64)
	case bool:
		return strconv.FormatBool(typed)
	default:
		return ""
	}
}

func diffbotNormalizeArticle(payload map[string]any) map[string]any {
	out := map[string]any{
		"request": diffbotNormalizeRequest(payload["request"]),
		"article": nil,
	}
	if objects, ok := payload["objects"].([]any); ok && len(objects) > 0 {
		out["article"] = diffbotNormalizeObject(objects[0], diffbotArticleFields)
	}
	if value, ok := diffbotOptionalString(payload["humanLanguage"]); ok {
		out["humanLanguage"] = value
	}
	if value, ok := diffbotOptionalString(payload["type"]); ok {
		out["type"] = value
	}
	if value, ok := diffbotOptionalString(payload["title"]); ok {
		out["title"] = value
	}

	return out
}

func diffbotNormalizeRequest(value any) any {
	record, ok := value.(map[string]any)
	if !ok {
		return nil
	}
	normalized := diffbotNormalizeObject(record, []string{"pageUrl", "api"})
	if version, ok := record["version"].(float64); ok {
		normalized["version"] = int(version)
	} else {
		delete(normalized, "version")
	}
	if len(normalized) == 0 {
		return nil
	}

	return normalized
}

// diffbotArticleFields lists the article properties that the reference
// normalizes to a specific type; every other upstream field is kept as-is.
var diffbotArticleFields = []string{
	"type", "title", "pageUrl", "text", "html", "date", "estimatedDate", "author", "authorUrl",
	"siteName", "publisherCountry", "publisherRegion", "humanLanguage", "icon", "diffbotUri",
}

func diffbotNormalizeObject(value any, stringFields []string) map[string]any {
	record, ok := value.(map[string]any)
	if !ok {
		return map[string]any{}
	}
	normalized := make(map[string]any, len(record))
	for key, item := range record {
		normalized[key] = item
	}
	for _, field := range stringFields {
		if text, ok := diffbotOptionalString(record[field]); ok {
			normalized[field] = text
		} else {
			delete(normalized, field)
		}
	}
	if sentiment, ok := record["sentiment"].(float64); ok {
		normalized["sentiment"] = sentiment
	} else if _, exists := record["sentiment"]; exists {
		delete(normalized, "sentiment")
	}
	for _, field := range []string{"authors", "images", "tags", "categories"} {
		if items, ok := diffbotObjectArray(record[field]); ok {
			normalized[field] = items
		} else if _, exists := record[field]; exists {
			delete(normalized, field)
		}
	}
	for _, field := range []string{"meta", "querystring", "naturalLanguage", "discussion"} {
		if record, ok := record[field].(map[string]any); ok {
			normalized[field] = record
		} else if _, exists := record[field]; exists {
			delete(normalized, field)
		}
	}
	for _, field := range []string{"breadcrumb", "links", "extlinks", "quotes"} {
		if items, ok := record[field].([]any); ok {
			normalized[field] = items
		} else if _, exists := record[field]; exists {
			delete(normalized, field)
		}
	}

	return normalized
}

func diffbotObjectArray(value any) ([]any, bool) {
	items, ok := value.([]any)
	if !ok {
		return nil, false
	}
	out := make([]any, 0, len(items))
	for _, item := range items {
		if record, ok := item.(map[string]any); ok {
			out = append(out, record)
		}
	}

	return out, true
}

func diffbotOptionalString(value any) (string, bool) {
	text, ok := value.(string)
	if !ok {
		return "", false
	}
	text = strings.TrimSpace(text)

	return text, text != ""
}
