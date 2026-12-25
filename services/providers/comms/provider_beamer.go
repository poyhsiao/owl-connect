package comms

import (
	"context"
	"encoding/json"
	"fmt"
	"math"
	"net/http"
	"net/url"
	"strconv"
	"strings"

	"app/services/contract"
	"app/services/providers"
)

const beamerAPIBaseURL = "https://api.getbeamer.com/v0"

// beamerExecutor implements the Beamer changelog and feed actions.
type beamerExecutor struct {
	client  *http.Client
	baseURL string
}

func NewBeamerExecutor() *beamerExecutor {
	return &beamerExecutor{client: http.DefaultClient, baseURL: beamerAPIBaseURL}
}

func (e *beamerExecutor) Execute(ctx context.Context, req contract.ExecuteRequest) (any, error) {
	switch req.ActionID {
	case "beamer.get_feed_url", "beamer.count_unread_posts", "beamer.list_posts", "beamer.create_post":
	default:
		return nil, contract.Errorf(contract.ErrActionNotFound, "Action %s is not supported.", req.ActionID)
	}

	auth, err := providers.ResolveAPIKey(req.Credentials, "Beamer", providers.APIKeyHeader("Beamer-Api-Key", ""))
	if err != nil {
		return nil, err
	}
	headers := map[string]string{auth.HeaderName: auth.HeaderValue}

	switch req.ActionID {
	case "beamer.get_feed_url":
		query := url.Values{}
		beamerSetString(query, "language", beamerOptionalLanguage(req.Input["language"]))
		beamerSetBool(query, "filterByUrl", req.Input["filterByUrl"])
		beamerSetString(query, "filter", beamerOptionalTrimmed(req.Input["filter"]))
		payload, err := e.request(ctx, http.MethodGet, "/url", query, nil, headers)
		if err != nil {
			return nil, err
		}
		feedURL, err := beamerRequiredString(payload, "url", "feed URL")
		if err != nil {
			return nil, err
		}

		return map[string]any{"feedUrl": feedURL}, nil

	case "beamer.count_unread_posts":
		if err := beamerRequireUserID(req.Input); err != nil {
			return nil, err
		}
		query := url.Values{}
		beamerSetBool(query, "filterByUserId", req.Input["filterByUserId"])
		beamerSetString(query, "userId", beamerOptionalTrimmed(req.Input["userId"]))
		payload, err := e.request(ctx, http.MethodGet, "/unread/count", query, nil, headers)
		if err != nil {
			return nil, err
		}
		count, err := beamerRequiredInteger(payload, "count")
		if err != nil {
			return nil, err
		}

		return map[string]any{"count": count}, nil

	case "beamer.list_posts":
		if err := beamerRequireUserID(req.Input); err != nil {
			return nil, err
		}
		query, err := beamerListPostsQuery(req.Input)
		if err != nil {
			return nil, err
		}
		payload, err := e.request(ctx, http.MethodGet, "/posts", query, nil, headers)
		if err != nil {
			return nil, err
		}
		items, ok := payload.([]any)
		if !ok {
			return nil, contract.Errorf(contract.ErrProviderRequest, "Beamer returned an invalid posts payload.")
		}
		posts := make([]any, 0, len(items))
		for _, item := range items {
			post, err := beamerNormalizePost(item)
			if err != nil {
				return nil, err
			}
			posts = append(posts, post)
		}

		return map[string]any{"posts": posts}, nil

	default:
		body, err := beamerCreatePostBody(req.Input)
		if err != nil {
			return nil, err
		}
		payload, err := e.request(ctx, http.MethodPost, "/posts", nil, body, headers)
		if err != nil {
			return nil, err
		}
		post, err := beamerNormalizePost(payload)
		if err != nil {
			return nil, err
		}

		return map[string]any{"post": post}, nil
	}
}

func (e *beamerExecutor) request(ctx context.Context, method, path string, query url.Values, body map[string]any, headers map[string]string) (any, error) {
	target := strings.TrimRight(e.baseURL, "/") + path
	if len(query) > 0 {
		target += "?" + query.Encode()
	}
	raw, status, err := providers.DoProviderCall(ctx, e.client, providers.ProviderCall{
		Method:  method,
		URL:     target,
		Body:    body,
		Headers: headers,
	})
	if err != nil {
		return nil, err
	}

	payload := beamerPayload(raw)
	if status < 200 || status >= 300 {
		return nil, beamerHTTPError(status, payload)
	}

	return payload, nil
}

func beamerPayload(raw []byte) any {
	text := strings.TrimSpace(string(raw))
	if text == "" {
		return nil
	}
	var value any
	if err := json.Unmarshal(raw, &value); err != nil {
		return text
	}

	return value
}

func beamerHTTPError(status int, payload any) error {
	message := beamerMessage(payload)
	if message == "" {
		message = fmt.Sprintf("Beamer request failed with status %d", status)
	}
	if status == http.StatusTooManyRequests {
		return providers.ProviderStatusError(status, message)
	}

	return providers.ProviderStatusError(status, message)
}

func beamerMessage(payload any) string {
	switch value := payload.(type) {
	case string:
		return strings.TrimSpace(value)
	case map[string]any:
		for _, name := range []string{"message", "error", "errorMessage"} {
			if text, ok := value[name].(string); ok && strings.TrimSpace(text) != "" {
				return strings.TrimSpace(text)
			}
		}
	}

	return ""
}

func beamerListPostsQuery(input map[string]any) (url.Values, error) {
	query := url.Values{}
	for _, field := range []string{
		"filter", "forceFilter", "filterUrl", "dateFrom", "dateTo", "category",
		"userFirstName", "userLastName", "userEmail", "userId",
	} {
		beamerSetString(query, field, beamerOptionalTrimmed(input[field]))
	}
	beamerSetString(query, "language", beamerOptionalLanguage(input["language"]))
	for _, field := range []string{
		"published", "archived", "expired", "filterByUserId", "traceableLinks",
		"ignoreRequestDetails", "saveViews", "ignoreFilters",
	} {
		beamerSetBool(query, field, input[field])
	}
	for _, field := range []string{"maxResults", "page"} {
		value, ok, err := providers.ProviderOptionalInt(input, field)
		if err != nil {
			return nil, err
		}
		if ok {
			if value <= 0 {
				return nil, contract.Errorf(contract.ErrInvalidInput, "%s must be a positive integer.", field)
			}
			query.Set(field, strconv.Itoa(value))
		}
	}

	return query, nil
}

func beamerRequireUserID(input map[string]any) error {
	if filter, ok := input["filterByUserId"].(bool); ok && filter && beamerOptionalTrimmed(input["userId"]) == "" {
		return contract.Errorf(contract.ErrInvalidInput, "userId is required when filterByUserId is true.")
	}

	return nil
}

func beamerCreatePostBody(input map[string]any) (map[string]any, error) {
	titles, err := beamerRequiredStringArray(input["title"], "title")
	if err != nil {
		return nil, err
	}
	contents, err := beamerRequiredStringArray(input["content"], "content")
	if err != nil {
		return nil, err
	}
	body := map[string]any{"title": titles, "content": contents}
	for _, field := range []string{
		"category", "boostedAnnouncement", "date", "dueDate", "filter", "filterUserId",
		"filterUrl", "userEmail",
	} {
		if text := beamerOptionalTrimmed(input[field]); text != "" {
			body[field] = text
		}
	}
	for _, field := range []string{
		"publish", "archive", "pinned", "showInWidget", "showInStandalone", "linksInNewWindow",
		"enableFeedback", "enableReactions", "enableSocialShare", "autoOpen", "sendPushNotification",
		"fixedBoostedAnnouncement",
	} {
		if value, ok := input[field].(bool); ok {
			body[field] = value
		}
	}
	for _, field := range []string{"linkUrl", "linkText"} {
		if values := beamerOptionalStringArray(input[field]); len(values) > 0 {
			body[field] = values
		}
	}
	if values := beamerOptionalLanguageArray(input["language"]); len(values) > 0 {
		body["language"] = values
	}

	return body, nil
}

func beamerNormalizePost(value any) (map[string]any, error) {
	record, ok := value.(map[string]any)
	if !ok {
		return nil, contract.Errorf(contract.ErrProviderRequest, "Beamer returned an invalid post payload.")
	}
	out := map[string]any{}
	for _, field := range []string{
		"id", "date", "dueDate", "category", "boostedAnnouncement", "filter", "filterUrl", "editionDate",
	} {
		if text, ok := beamerOptionalStringLike(record[field]); ok {
			out[field] = text
		}
	}
	for _, field := range []string{
		"published", "pinned", "showInWidget", "showInStandalone", "autoOpen", "feedbackEnabled", "reactionsEnabled",
	} {
		if value, ok := beamerOptionalBooleanLike(record[field]); ok {
			out[field] = value
		}
	}
	for _, field := range []string{
		"views", "uniqueViews", "clicks", "feedbacks", "positiveReactions", "neutralReactions", "negativeReactions",
	} {
		if value, ok := beamerOptionalIntegerLike(record[field]); ok {
			out[field] = value
		}
	}
	if translations, ok := record["translations"].([]any); ok {
		normalized := make([]any, 0, len(translations))
		for _, item := range translations {
			translation, ok := item.(map[string]any)
			if !ok {
				return nil, contract.Errorf(contract.ErrProviderRequest, "Beamer returned an invalid translation payload.")
			}
			entry := map[string]any{}
			for _, field := range []string{"title", "content", "contentHtml", "language", "category", "linkUrl", "linkText"} {
				if text, ok := beamerOptionalStringLike(translation[field]); ok {
					entry[field] = text
				}
			}
			if images := beamerOptionalStringArray(translation["images"]); len(images) > 0 {
				entry["images"] = images
			}
			normalized = append(normalized, entry)
		}
		out["translations"] = normalized
	}

	return out, nil
}

func beamerRequiredString(payload any, key, label string) (string, error) {
	record, ok := payload.(map[string]any)
	if !ok {
		return "", contract.Errorf(contract.ErrProviderRequest, "Beamer response is missing %s.", label)
	}
	text, ok := beamerOptionalStringLike(record[key])
	if !ok {
		return "", contract.Errorf(contract.ErrProviderRequest, "Beamer response is missing %s.", label)
	}

	return text, nil
}

func beamerRequiredInteger(payload any, key string) (int, error) {
	record, ok := payload.(map[string]any)
	if !ok {
		return 0, contract.Errorf(contract.ErrProviderRequest, "Beamer response is missing %s.", key)
	}
	value, ok := beamerOptionalIntegerLike(record[key])
	if !ok {
		return 0, contract.Errorf(contract.ErrProviderRequest, "Beamer response is missing %s.", key)
	}

	return value, nil
}

func beamerOptionalStringLike(value any) (string, bool) {
	switch typed := value.(type) {
	case string:
		text := strings.TrimSpace(typed)
		return text, text != ""
	case float64:
		if math.IsInf(typed, 0) || math.IsNaN(typed) {
			return "", false
		}
		return strconv.FormatFloat(typed, 'f', -1, 64), true
	}

	return "", false
}

func beamerOptionalBooleanLike(value any) (bool, bool) {
	switch typed := value.(type) {
	case bool:
		return typed, true
	case string:
		switch typed {
		case "true":
			return true, true
		case "false":
			return false, true
		}
	}

	return false, false
}

func beamerOptionalIntegerLike(value any) (int, bool) {
	switch typed := value.(type) {
	case float64:
		if typed == math.Trunc(typed) && !math.IsInf(typed, 0) && !math.IsNaN(typed) {
			return int(typed), true
		}
	case string:
		if parsed, err := strconv.Atoi(strings.TrimSpace(typed)); err == nil && parsed >= 0 {
			return parsed, true
		}
	}

	return 0, false
}

func beamerOptionalTrimmed(value any) string {
	text, ok := value.(string)
	if !ok {
		return ""
	}

	return strings.TrimSpace(text)
}

func beamerOptionalLanguage(value any) string {
	text := beamerOptionalTrimmed(value)

	return strings.ToUpper(text)
}

func beamerOptionalLanguageArray(value any) []string {
	items, ok := value.([]any)
	if !ok {
		return nil
	}
	out := make([]string, 0, len(items))
	for _, item := range items {
		if text := beamerOptionalLanguage(item); text != "" {
			out = append(out, text)
		}
	}

	return out
}

func beamerOptionalStringArray(value any) []string {
	items, ok := value.([]any)
	if !ok {
		return nil
	}
	out := make([]string, 0, len(items))
	for _, item := range items {
		if text := beamerOptionalTrimmed(item); text != "" {
			out = append(out, text)
		}
	}

	return out
}

func beamerRequiredStringArray(value any, field string) ([]string, error) {
	values := beamerOptionalStringArray(value)
	if len(values) == 0 {
		return nil, contract.Errorf(contract.ErrInvalidInput, "%s is required.", field)
	}

	return values, nil
}

func beamerSetString(query url.Values, name, value string) {
	if value != "" {
		query.Set(name, value)
	}
}

func beamerSetBool(query url.Values, name string, value any) {
	if flag, ok := value.(bool); ok {
		query.Set(name, strconv.FormatBool(flag))
	}
}

type beamerProxy struct{}

func NewBeamerProxy() *beamerProxy {
	return &beamerProxy{}
}

// Proxy forwards a caller request to the Beamer API with the API key header.
func (p *beamerProxy) Proxy(ctx context.Context, req contract.ProxyRequest) (*contract.ProxyResponse, error) {
	apiKey, err := providers.ParseAPIKeyCredential(req.Credentials, "Beamer")
	if err != nil {
		return nil, err
	}
	forwarded, err := json.Marshal(map[string]string{"baseUrl": beamerAPIBaseURL, "apiKey": apiKey})
	if err != nil {
		return nil, contract.Errorf(contract.ErrCredentialInvalid, "The Beamer Connection credential is invalid.")
	}
	req.Credentials = string(forwarded)
	forward := &providers.HTTPProxyExecutor{
		MaxResponseBytes: contract.DefaultProxyMaxResponseBytes,
		Headers: func(apiKey string) map[string]string {
			return map[string]string{"Beamer-Api-Key": apiKey, "accept": "application/json"}
		},
	}

	return forward.Proxy(ctx, req)
}
