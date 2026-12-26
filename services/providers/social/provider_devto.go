package social

import (
	"context"
	"net/http"
	"net/url"
	"strconv"
	"strings"

	"app/services/contract"
	"app/services/providers"
)

const devtoBaseURL = "https://dev.to/api"

type devtoExecutor struct {
	client  *http.Client
	baseURL string
}

func NewDevtoExecutor() *devtoExecutor {
	return &devtoExecutor{}
}

var devtoActions = map[string]struct{}{
	"devto.list_articles": {}, "devto.list_latest_articles": {}, "devto.get_article": {},
	"devto.get_article_by_path": {}, "devto.list_organization_articles": {}, "devto.get_organization": {},
	"devto.list_videos": {}, "devto.list_tags": {}, "devto.get_current_user": {},
	"devto.list_my_articles": {}, "devto.create_article": {}, "devto.update_article": {},
}

func (e *devtoExecutor) Execute(ctx context.Context, req contract.ExecuteRequest) (any, error) {
	if _, ok := devtoActions[req.ActionID]; !ok {
		return nil, contract.Errorf(contract.ErrActionNotFound, "Action %s is not supported.", req.ActionID)
	}

	auth, secret, err := providers.ResolveAPIKeySecret(req.Credentials, "Dev.to", providers.APIKeyHeader("api-key", ""))
	if err != nil {
		return nil, err
	}
	headers := providers.ProviderRequestHeaders(auth, map[string]string{
		"accept":       "application/vnd.forem.api-v1+json",
		"content-type": "application/json",
	})
	input := req.Input

	switch req.ActionID {
	case "devto.list_articles":
		return e.call(ctx, http.MethodGet, "/articles", devtoQuery(map[string]any{
			"page": input["page"], "per_page": input["perPage"], "tag": input["tag"],
			"tags": devtoTags(input["tags"]), "tags_exclude": devtoTags(input["tagsExclude"]),
			"username": input["username"], "state": input["state"], "top": input["top"],
			"collection_id": input["collectionId"],
		}), headers, nil, secret)
	case "devto.list_latest_articles", "devto.list_videos", "devto.list_tags":
		path := map[string]string{
			"devto.list_latest_articles": "/articles/latest",
			"devto.list_videos":          "/videos",
			"devto.list_tags":            "/tags",
		}[req.ActionID]
		return e.call(ctx, http.MethodGet, path, devtoQuery(map[string]any{
			"page": input["page"], "per_page": input["perPage"],
		}), headers, nil, secret)
	case "devto.get_article":
		id, err := devtoArticleID(input, "articleId")
		if err != nil {
			return nil, err
		}
		return e.call(ctx, http.MethodGet, "/articles/"+providers.JSEncode(id), nil, headers, nil, secret)
	case "devto.get_article_by_path":
		username, err := providers.ProviderInputString(input, "username")
		if err != nil {
			return nil, err
		}
		slug, err := providers.ProviderInputString(input, "slug")
		if err != nil {
			return nil, err
		}
		return e.call(ctx, http.MethodGet, "/articles/"+providers.JSEncode(username)+"/"+providers.JSEncode(slug), nil, headers, nil, secret)
	case "devto.list_organization_articles", "devto.get_organization":
		username, err := providers.ProviderInputString(input, "organizationUsername")
		if err != nil {
			return nil, err
		}
		path := "/organizations/" + providers.JSEncode(username)
		if req.ActionID == "devto.list_organization_articles" {
			path += "/articles"
		}
		return e.call(ctx, http.MethodGet, path, devtoQuery(map[string]any{
			"page": input["page"], "per_page": input["perPage"],
		}), headers, nil, secret)
	case "devto.get_current_user":
		return e.call(ctx, http.MethodGet, "/users/me", nil, headers, nil, secret)
	case "devto.list_my_articles":
		path := "/articles/me"
		switch providers.ProviderOptionalString(input, "status") {
		case "published":
			path += "/published"
		case "unpublished":
			path += "/unpublished"
		case "all":
			path += "/all"
		}
		return e.call(ctx, http.MethodGet, path, devtoQuery(map[string]any{
			"page": input["page"], "per_page": input["perPage"],
		}), headers, nil, secret)
	default:
		body := map[string]any{"article": devtoCompact(map[string]any{
			"title": input["title"], "body_markdown": input["bodyMarkdown"],
			"published": input["published"], "series": devtoNullableString(input, "series"),
			"main_image":    devtoNullableString(input, "mainImage"),
			"canonical_url": devtoNullableString(input, "canonicalUrl"),
			"description":   input["description"], "tags": devtoTags(input["tags"]),
			"organization_id": devtoNullableNumber(input, "organizationId"),
		})}
		if providers.ProviderOptionalString(input, "title") == "" {
			return nil, contract.Errorf(contract.ErrInvalidInput, "title must be a non-empty string.")
		}
		if providers.ProviderOptionalString(input, "bodyMarkdown") == "" {
			return nil, contract.Errorf(contract.ErrInvalidInput, "bodyMarkdown must be a non-empty string.")
		}
		method := http.MethodPost
		path := "/articles"
		if req.ActionID == "devto.update_article" {
			id, err := devtoArticleID(input, "articleId")
			if err != nil {
				return nil, err
			}
			method = http.MethodPut
			path += "/" + providers.JSEncode(id)
		}
		return e.call(ctx, method, path, nil, headers, body, secret)
	}
}

func (e *devtoExecutor) call(ctx context.Context, method, path string, query url.Values, headers map[string]string, body any, secret string) (any, error) {
	client := e.client
	if client == nil {
		client = http.DefaultClient
	}
	base := e.baseURL
	if base == "" {
		base = devtoBaseURL
	}

	return providers.ProviderCallJSON(ctx, client, providers.ProviderCall{
		Method:  method,
		URL:     providers.ProviderURL(base, path, query),
		Body:    body,
		Headers: headers,
	}, "Dev.to", secret)
}

func devtoArticleID(input map[string]any, name string) (string, error) {
	switch value := input[name].(type) {
	case string:
		if _, err := strconv.ParseUint(value, 10, 64); err == nil {
			return value, nil
		}
	case int:
		if value > 0 {
			return strconv.Itoa(value), nil
		}
	case float64:
		if value > 0 && value == float64(int64(value)) {
			return strconv.FormatInt(int64(value), 10), nil
		}
	}

	return "", contract.Errorf(contract.ErrInvalidInput, "%s must be a positive integer or numeric string.", name)
}

func devtoQuery(values map[string]any) url.Values {
	query := url.Values{}
	for key, value := range values {
		switch typed := value.(type) {
		case string:
			if typed != "" {
				query.Set(key, typed)
			}
		case float64:
			query.Set(key, providers.ProviderStringValue(typed))
		case int:
			query.Set(key, providers.ProviderStringValue(float64(typed)))
		}
	}

	return query
}

func devtoTags(value any) string {
	switch typed := value.(type) {
	case string:
		return typed
	case []any:
		parts := make([]string, 0, len(typed))
		for _, item := range typed {
			if text, ok := item.(string); ok && text != "" {
				parts = append(parts, text)
			}
		}
		return strings.Join(parts, ",")
	default:
		return ""
	}
}

func devtoCompact(input map[string]any) map[string]any {
	result := make(map[string]any, len(input))
	for key, value := range input {
		if value == nil {
			continue
		}
		if text, ok := value.(string); ok && text == "" {
			continue
		}
		result[key] = value
	}

	return result
}

func devtoNullableString(input map[string]any, name string) any {
	if value, exists := input[name]; exists && value == nil {
		return nil
	}
	if text := providers.ProviderOptionalString(input, name); text != "" {
		return text
	}

	return nil
}

func devtoNullableNumber(input map[string]any, name string) any {
	if value, exists := input[name]; exists && value == nil {
		return nil
	}
	if number, ok, err := providers.ProviderOptionalNumber(input, name); err == nil && ok {
		return number
	}

	return nil
}

func NewDevtoProxy() *providers.PinnedProxy {
	return providers.NewPinnedProxy("Dev.to", devtoBaseURL, func(apiKey string) (string, string) {
		return "api-key", apiKey
	})
}
