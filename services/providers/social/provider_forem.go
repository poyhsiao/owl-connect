package social

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/url"
	"strconv"
	"strings"

	"app/services/contract"
	"app/services/providers"
)

const foremDefaultBaseURL = "https://dev.to"

var foremArticleMutableKeys = map[string]bool{
	"title": true, "bodyMarkdown": true, "published": true, "series": true,
	"mainImage": true, "canonicalUrl": true, "description": true, "tags": true, "organizationId": true,
}

type foremCredential struct {
	BaseURL string `json:"baseUrl"`
}

type foremExecutor struct {
	client  *http.Client
	baseURL string
}

func NewForemExecutor() *foremExecutor {
	return &foremExecutor{client: http.DefaultClient, baseURL: foremDefaultBaseURL}
}

func (e *foremExecutor) Execute(ctx context.Context, req contract.ExecuteRequest) (any, error) {
	auth, secret, err := providers.ResolveAPIKeySecret(req.Credentials, "Forem", providers.APIKeyHeader("api-key", ""))
	if err != nil {
		return nil, err
	}
	var credential foremCredential
	if err := json.Unmarshal([]byte(req.Credentials), &credential); err != nil {
		return nil, contract.Errorf(contract.ErrCredentialInvalid, "The Forem Connection credential must be JSON.")
	}
	baseURL, err := foremNormalizeBaseURL(credential.BaseURL)
	if err != nil {
		return nil, err
	}
	if e.baseURL != "" {
		baseURL = e.baseURL
	}

	var method, path, key string
	var body any
	query := url.Values{}
	switch req.ActionID {
	case "forem.get_current_user":
		path, key = "/users/me", "user"
	case "forem.list_articles":
		path, key = "/articles", "articles"
		foremIntQuery(query, req.Input, map[string]string{"page": "page", "perPage": "per_page", "top": "top", "collectionId": "collection_id"})
		foremStringQuery(query, req.Input, map[string]string{"tag": "tag", "username": "username", "state": "state"})
		foremTagsQuery(query, req.Input, map[string]string{"tags": "tags", "tagsExclude": "tags_exclude"})
		if value := providers.ProviderOptionalString(req.Input, "state"); value != "" && value != "fresh" && value != "rising" && value != "all" {
			return nil, contract.Errorf(contract.ErrInvalidInput, "state must be fresh, rising, or all.")
		}
		if value, ok, err := providers.ProviderOptionalInt(req.Input, "perPage"); err != nil || (ok && (value < 1 || value > 1000)) {
			return nil, contract.Errorf(contract.ErrInvalidInput, "perPage must be between 1 and 1000.")
		}
	case "forem.list_my_articles":
		path, key = "/articles/me", "articles"
		scope := providers.ProviderOptionalString(req.Input, "scope")
		switch scope {
		case "published", "unpublished", "all":
			path += "/" + scope
		case "", "default":
		default:
			return nil, contract.Errorf(contract.ErrInvalidInput, "scope is not a supported value.")
		}
		foremIntQuery(query, req.Input, map[string]string{"page": "page", "perPage": "per_page"})
	case "forem.get_article":
		id, err := foremPositiveInt(req.Input, "articleId")
		if err != nil {
			return nil, err
		}
		path, key = "/articles/"+strconv.Itoa(id), "article"
	case "forem.get_article_by_path":
		username, err := providers.ProviderInputString(req.Input, "username")
		if err != nil {
			return nil, err
		}
		slug, err := providers.ProviderInputString(req.Input, "slug")
		if err != nil {
			return nil, err
		}
		path, key = "/articles/"+providers.JSEncode(username)+"/"+providers.JSEncode(slug), "article"
	case "forem.create_article":
		if _, err := providers.ProviderInputString(req.Input, "title"); err != nil {
			return nil, err
		}
		if _, err := providers.ProviderInputString(req.Input, "bodyMarkdown"); err != nil {
			return nil, err
		}
		method, path, key = http.MethodPost, "/articles", "article"
		body = foremArticleBody(req.Input)
	case "forem.update_article":
		id, err := foremPositiveInt(req.Input, "articleId")
		if err != nil {
			return nil, err
		}
		mutable := false
		for field := range foremArticleMutableKeys {
			if _, ok := req.Input[field]; ok {
				mutable = true
				break
			}
		}
		if !mutable {
			return nil, contract.Errorf(contract.ErrInvalidInput, "at least one article field is required.")
		}
		method, path, key = http.MethodPut, "/articles/"+strconv.Itoa(id), "article"
		body = foremArticleBody(req.Input)
	case "forem.list_comments":
		hasArticle := req.Input["articleId"] != nil
		hasPodcast := req.Input["podcastEpisodeId"] != nil
		if hasArticle == hasPodcast {
			return nil, contract.Errorf(contract.ErrInvalidInput, "exactly one of articleId or podcastEpisodeId is required.")
		}
		path, key = "/comments", "comments"
		foremIntQuery(query, req.Input, map[string]string{"articleId": "a_id", "podcastEpisodeId": "p_id", "page": "page", "perPage": "per_page"})
	case "forem.get_comment":
		id, err := foremPositiveInt(req.Input, "commentId")
		if err != nil {
			return nil, err
		}
		path, key = "/comments/"+strconv.Itoa(id), "comment"
	case "forem.list_tags":
		path, key = "/tags", "tags"
		foremIntQuery(query, req.Input, map[string]string{"page": "page", "perPage": "per_page"})
	default:
		return nil, contract.Errorf(contract.ErrActionNotFound, "Action %s is not supported.", req.ActionID)
	}

	target := strings.TrimRight(baseURL, "/") + "/api" + path
	if encoded := query.Encode(); encoded != "" {
		target += "?" + encoded
	}
	raw, status, err := providers.DoProviderCall(ctx, e.client, providers.ProviderCall{
		Method:  method,
		URL:     target,
		Headers: map[string]string{"api-key": auth.HeaderValue, "accept": "application/vnd.forem.api-v1+json"},
		Body:    body,
	})
	if err != nil {
		return nil, providers.ProviderRedactError(err, secret)
	}
	payload, decodeErr := providers.ProviderJSONValue(raw)
	if status < 200 || status >= 300 {
		message := foremErrorMessage(payload)
		if message == "" {
			message = "Forem request failed with status " + strconv.Itoa(status)
		}
		return nil, providers.ProviderStatusError(status, providers.ProviderRedactKey(message, secret))
	}
	if decodeErr != nil {
		return nil, providers.ProviderRedactError(decodeErr, secret)
	}
	if key == "" {
		return payload, nil
	}

	return map[string]any{key: payload, "raw": payload}, nil
}

func foremNormalizeBaseURL(raw string) (string, error) {
	value := strings.TrimSpace(raw)
	if value == "" {
		return foremDefaultBaseURL, nil
	}
	parsed, err := url.Parse(value)
	if err != nil || parsed.Scheme != "https" || parsed.Host == "" {
		return "", contract.Errorf(contract.ErrInvalidInput, "Forem baseUrl must use https.")
	}
	if parsed.User != nil || parsed.RawQuery != "" || parsed.Fragment != "" {
		return "", contract.Errorf(contract.ErrInvalidInput, "Forem baseUrl must not include credentials, query, or hash.")
	}
	parsed.Path = ""

	return strings.TrimRight(parsed.String(), "/"), nil
}

func foremPositiveInt(input map[string]any, key string) (int, error) {
	value, ok, err := providers.ProviderOptionalInt(input, key)
	if err != nil || !ok || value < 1 {
		return 0, contract.Errorf(contract.ErrInvalidInput, "%s must be a positive integer.", key)
	}

	return value, nil
}

func foremArticleBody(input map[string]any) map[string]any {
	article := map[string]any{}
	if title := providers.ProviderOptionalString(input, "title"); title != "" {
		article["title"] = title
	}
	if markdown, ok := input["bodyMarkdown"].(string); ok {
		article["body_markdown"] = markdown
	}
	if published, ok := input["published"].(bool); ok {
		article["published"] = published
	}
	for camel, snake := range map[string]string{"series": "series", "mainImage": "main_image", "canonicalUrl": "canonical_url", "description": "description"} {
		if value, ok := input[camel]; ok {
			article[snake] = value
		}
	}
	if tags := foremTags(input["tags"]); len(tags) > 0 {
		article["tags"] = strings.Join(tags, ", ")
	}
	if org, ok := input["organizationId"]; ok {
		if org == nil {
			article["organization_id"] = nil
		} else if value, ok, err := providers.ProviderOptionalInt(input, "organizationId"); err == nil && ok && value > 0 {
			article["organization_id"] = value
		}
	}

	return map[string]any{"article": article}
}

func foremIntQuery(query url.Values, input map[string]any, fields map[string]string) {
	for key, target := range fields {
		if value := input[key]; value != nil {
			query.Set(target, fmt.Sprint(value))
		}
	}
}

func foremStringQuery(query url.Values, input map[string]any, fields map[string]string) {
	for key, target := range fields {
		if value := providers.ProviderOptionalString(input, key); value != "" {
			query.Set(target, value)
		}
	}
}

func foremTagsQuery(query url.Values, input map[string]any, fields map[string]string) {
	for key, target := range fields {
		if tags := foremTags(input[key]); len(tags) > 0 {
			query.Set(target, strings.Join(tags, ","))
		}
	}
}

func foremTags(value any) []string {
	list, ok := value.([]any)
	if !ok {
		return nil
	}
	out := make([]string, 0, len(list))
	for _, item := range list {
		if text, ok := item.(string); ok && strings.TrimSpace(text) != "" {
			out = append(out, strings.TrimSpace(text))
		}
	}

	return out
}

func foremErrorMessage(payload any) string {
	if text, ok := payload.(string); ok && text != "" {
		return text
	}
	object, ok := payload.(map[string]any)
	if !ok {
		return ""
	}
	for _, key := range []string{"error", "message", "detail"} {
		if value, ok := object[key].(string); ok && value != "" {
			return value
		}
	}
	if list, ok := object["errors"].([]any); ok && len(list) > 0 {
		if first, ok := list[0].(map[string]any); ok {
			if value, ok := first["message"].(string); ok {
				return value
			}
		}
	}

	return ""
}
