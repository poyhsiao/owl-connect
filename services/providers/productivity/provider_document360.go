package productivity

import (
	"context"
	"fmt"
	"net/http"
	"net/url"
	"strconv"
	"strings"

	"app/services/contract"
	"app/services/providers"
)

const document360BaseURL = "https://apihub.document360.io"

// Document360Executor implements Document360 workspace, article and search reads.
type Document360Executor struct {
	Client  *http.Client
	BaseURL string
}

func NewDocument360Executor() *Document360Executor { return &Document360Executor{} }

func (e *Document360Executor) baseURL() string {
	if e.BaseURL != "" {
		return e.BaseURL
	}

	return document360BaseURL
}

func (e *Document360Executor) client() *http.Client {
	if e.Client != nil {
		return e.Client
	}

	return http.DefaultClient
}

func (e *Document360Executor) Execute(ctx context.Context, req contract.ExecuteRequest) (any, error) {
	switch req.ActionID {
	case "document360.list_workspaces", "document360.list_workspace_articles",
		"document360.get_workspace_categories", "document360.search_workspace":
	default:
		return nil, contract.Errorf(contract.ErrActionNotFound, "Action %s is not supported.", req.ActionID)
	}

	auth, secret, err := providers.ResolveAPIKeySecret(req.Credentials, "Document360", providers.APIKeyHeader("api_token", ""))
	if err != nil {
		return nil, err
	}

	switch req.ActionID {
	case "document360.list_workspaces":
		payload, err := e.request(ctx, auth, secret, "/v2/ProjectVersions", nil)
		if err != nil {
			return nil, err
		}
		items := document360Array(payload["data"])
		workspaces := make([]any, 0, len(items))
		for _, item := range items {
			record, ok := item.(map[string]any)
			if !ok {
				continue
			}
			workspaces = append(workspaces, document360Workspace(record))
		}

		return map[string]any{
			"meta": document360Meta(payload), "workspaces": workspaces, "raw": payload,
		}, nil
	case "document360.list_workspace_articles":
		workspaceID, err := providers.ProviderInputString(req.Input, "projectVersionId")
		if err != nil {
			return nil, err
		}
		query, err := document360Query(req.Input, [][2]string{
			{"langCode", "langCode"}, {"page", "page"}, {"hitsPerPage", "hitsPerPage"}, {"securityVisibility", "securityVisibility"},
		})
		if err != nil {
			return nil, err
		}
		path := "/v2/ProjectVersions/" + url.PathEscape(workspaceID) + "/articles"
		payload, err := e.request(ctx, auth, secret, path, query)
		if err != nil {
			return nil, err
		}
		items := document360Array(payload["data"])
		articles := make([]any, 0, len(items))
		for _, item := range items {
			record, ok := item.(map[string]any)
			if !ok {
				continue
			}
			articles = append(articles, document360Article(record))
		}
		pagination := payload["pagination"]
		if pagination == nil {
			pagination = map[string]any{}
		}

		return map[string]any{
			"meta": document360Meta(payload), "articles": articles, "pagination": pagination, "raw": payload,
		}, nil
	case "document360.get_workspace_categories":
		workspaceID, err := providers.ProviderInputString(req.Input, "projectVersionId")
		if err != nil {
			return nil, err
		}
		query, err := document360Query(req.Input, [][2]string{
			{"excludeArticles", "excludeArticles"}, {"langCode", "langCode"},
			{"includeCategoryDescription", "includeCategoryDescription"}, {"securityVisibility", "securityVisibility"},
		})
		if err != nil {
			return nil, err
		}
		path := "/v2/ProjectVersions/" + url.PathEscape(workspaceID) + "/categories"
		payload, err := e.request(ctx, auth, secret, path, query)
		if err != nil {
			return nil, err
		}
		items := document360Array(payload["data"])
		categories := make([]any, 0, len(items))
		for _, item := range items {
			record, ok := item.(map[string]any)
			if !ok {
				continue
			}
			categories = append(categories, document360Category(record))
		}

		return map[string]any{
			"meta": document360Meta(payload), "categories": categories, "raw": payload,
		}, nil
	default:
		workspaceID, err := providers.ProviderInputString(req.Input, "projectVersionId")
		if err != nil {
			return nil, err
		}
		langCode, err := providers.ProviderInputString(req.Input, "langCode")
		if err != nil {
			return nil, err
		}
		searchQuery, err := providers.ProviderInputString(req.Input, "searchQuery")
		if err != nil {
			return nil, err
		}
		query, err := document360Query(req.Input, [][2]string{{"page", "page"}, {"hitsPerPage", "hitsPerPage"}})
		if err != nil {
			return nil, err
		}
		query.Set("searchQuery", searchQuery)
		path := "/v2/ProjectVersions/" + url.PathEscape(workspaceID) + "/" + url.PathEscape(langCode)
		payload, err := e.request(ctx, auth, secret, path, query)
		if err != nil {
			return nil, err
		}
		data, _ := payload["data"].(map[string]any)
		if data == nil {
			data = map[string]any{}
		}
		items := document360Array(data["hits"])
		hits := make([]any, 0, len(items))
		for _, item := range items {
			record, ok := item.(map[string]any)
			if !ok {
				continue
			}
			hits = append(hits, document360Hit(record))
		}

		return map[string]any{
			"meta": document360Meta(payload), "hits": hits,
			"totalHits": document360Int(data["nb_hits"]), "page": document360Int(data["page"]),
			"totalPages": document360Int(data["nb_pages"]), "hitsPerPage": document360Int(data["hits_per_page"]),
			"processingTimeMs": document360Int(data["processing_time_ms"]),
			"query":            document360String(data["query"]), "raw": payload,
		}, nil
	}
}

func (e *Document360Executor) request(ctx context.Context, auth providers.APIKeyAuth, secret, path string, query url.Values) (map[string]any, error) {
	endpoint := e.baseURL() + path
	if encoded := query.Encode(); encoded != "" {
		endpoint += "?" + encoded
	}
	raw, status, err := providers.DoProviderCall(ctx, e.client(), providers.ProviderCall{
		Method:  http.MethodGet,
		URL:     endpoint,
		Headers: map[string]string{auth.HeaderName: auth.HeaderValue},
	})
	if err != nil {
		return nil, providers.ProviderRedactError(err, secret)
	}
	payload, err := providers.ProviderJSONValue(raw)
	if err != nil {
		return nil, providers.ProviderRedactError(err, secret)
	}
	record, ok := payload.(map[string]any)
	if !ok {
		return nil, contract.Errorf(contract.ErrProviderRequest, "Document360 returned an invalid payload")
	}
	message := document360ErrorMessage(record)
	if status < 200 || status >= 300 || message != "" {
		if status >= 200 && status < 300 {
			status = http.StatusBadRequest
		}
		if message == "" {
			message = fmt.Sprintf("Document360 request failed with status %d", status)
		}

		return nil, providers.ProviderRedactError(providers.ProviderStatusError(status, message), secret)
	}

	return record, nil
}

func document360ErrorMessage(record map[string]any) string {
	if success, ok := record["success"].(bool); ok && !success {
		for _, item := range document360Array(record["errors"]) {
			if entry, ok := item.(map[string]any); ok {
				if text, ok := entry["description"].(string); ok && text != "" {
					return text
				}
			}
		}
		if text, ok := record["message"].(string); ok && text != "" {
			return text
		}

		return "Document360 request failed"
	}

	return ""
}

func document360Query(input map[string]any, fields [][2]string) (url.Values, error) {
	query := url.Values{}
	intFields := map[string]bool{"page": true, "hitsPerPage": true, "securityVisibility": true}
	boolFields := map[string]bool{"excludeArticles": true, "includeCategoryDescription": true}
	for _, field := range fields {
		value, ok := input[field[0]]
		if !ok || value == nil {
			continue
		}
		switch {
		case intFields[field[0]]:
			number, ok, err := providers.ProviderOptionalInt(input, field[0])
			if err != nil || !ok {
				return nil, contract.Errorf(contract.ErrInvalidInput, "%s must be an integer.", field[0])
			}
			query.Set(field[1], strconv.Itoa(number))
		case boolFields[field[0]]:
			boolean, ok := value.(bool)
			if !ok {
				return nil, contract.Errorf(contract.ErrInvalidInput, "%s must be a boolean.", field[0])
			}
			query.Set(field[1], strconv.FormatBool(boolean))
		default:
			text, ok := value.(string)
			if !ok || strings.TrimSpace(text) == "" {
				return nil, contract.Errorf(contract.ErrInvalidInput, "%s must be a non-empty string.", field[0])
			}
			query.Set(field[1], text)
		}
	}

	return query, nil
}

func document360Array(value any) []any {
	items, ok := value.([]any)
	if !ok {
		return []any{}
	}

	return items
}

func document360Meta(payload map[string]any) map[string]any {
	success, _ := payload["success"].(bool)

	return map[string]any{
		"success":     success,
		"errors":      document360Notifications(payload["errors"]),
		"warnings":    document360Notifications(payload["warnings"]),
		"information": document360Notifications(payload["information"]),
	}
}

func document360Notifications(value any) []any {
	items := document360Array(value)
	out := make([]any, 0, len(items))
	for _, item := range items {
		record, ok := item.(map[string]any)
		if !ok {
			record = map[string]any{}
		}
		code := document360String(record["error_code"])
		if code == nil {
			code = document360String(record["errorCode"])
		}
		out = append(out, map[string]any{"description": document360String(record["description"]), "errorCode": code, "raw": record})
	}

	return out
}

func document360String(value any) any {
	if text, ok := value.(string); ok {
		return text
	}

	return nil
}

func document360Bool(value any) any {
	if boolean, ok := value.(bool); ok {
		return boolean
	}

	return nil
}

func document360Int(value any) any {
	switch typed := value.(type) {
	case float64:
		if typed == float64(int(typed)) {
			return int(typed)
		}

		return typed
	case int:
		return typed
	}

	return nil
}

func document360Number(value any) any {
	switch typed := value.(type) {
	case float64, int:
		return typed
	}

	return nil
}

func document360Workspace(record map[string]any) map[string]any {
	languages := make([]any, 0)
	for _, item := range document360Array(record["language_versions"]) {
		lang, ok := item.(map[string]any)
		if !ok {
			continue
		}
		languages = append(languages, map[string]any{
			"id": document360String(lang["id"]), "code": document360String(lang["code"]),
			"name": document360String(lang["name"]), "displayName": document360String(lang["display_name"]),
			"setAsDefault": document360Bool(lang["set_as_default"]), "hidden": document360Bool(lang["hidden"]),
			"raw": lang,
		})
	}
	id, _ := record["id"].(string)

	return map[string]any{
		"id": id, "versionNumber": document360Number(record["version_number"]),
		"baseVersionNumber": document360Number(record["base_version_number"]),
		"versionCodeName":   document360String(record["version_code_name"]),
		"isMainVersion":     document360Bool(record["is_main_version"]), "isBeta": document360Bool(record["is_beta"]),
		"isPublic": document360Bool(record["is_public"]), "isDeprecated": document360Bool(record["is_deprecated"]),
		"slug": document360String(record["slug"]), "order": document360Int(record["order"]),
		"versionType": record["version_type"], "createdAt": document360String(record["created_at"]),
		"modifiedAt": document360String(record["modified_at"]), "languages": languages, "raw": record,
	}
}

func document360Article(record map[string]any) map[string]any {
	id, _ := record["id"].(string)

	return map[string]any{
		"id": id, "title": document360String(record["title"]), "url": document360String(record["url"]),
		"slug": document360String(record["slug"]), "languageCode": document360String(record["language_code"]),
		"publicVersion": document360Number(record["public_version"]), "latestVersion": document360Number(record["latest_version"]),
		"hidden": document360Bool(record["hidden"]), "status": record["status"], "order": document360Int(record["order"]),
		"contentType": record["content_type"], "translationOption": record["translation_option"],
		"isSharedArticle":           document360Bool(record["is_shared_article"]),
		"excludeFromExternalSearch": document360Bool(record["exclude_from_external_search"]),
		"securityVisibility":        record["security_visibility"],
		"currentWorkflowStatusId":   document360String(record["current_workflow_status_id"]),
		"createdAt":                 document360String(record["created_at"]), "modifiedAt": document360String(record["modified_at"]),
		"raw": record,
	}
}

func document360Category(record map[string]any) map[string]any {
	articles := make([]any, 0)
	for _, item := range document360Array(record["articles"]) {
		if child, ok := item.(map[string]any); ok {
			articles = append(articles, document360Article(child))
		}
	}
	children := make([]any, 0)
	for _, item := range document360Array(record["child_categories"]) {
		if child, ok := item.(map[string]any); ok {
			children = append(children, document360Category(child))
		}
	}
	id, _ := record["id"].(string)

	return map[string]any{
		"id": id, "name": document360String(record["name"]), "description": document360String(record["description"]),
		"slug": document360String(record["slug"]), "languageCode": document360String(record["language_code"]),
		"categoryType": record["category_type"], "hidden": document360Bool(record["hidden"]),
		"order": document360Int(record["order"]), "icon": document360String(record["icon"]),
		"status": record["status"], "excludeFromExternalSearch": document360Bool(record["exclude_from_external_search"]),
		"securityVisibility": record["security_visibility"],
		"createdAt":          document360String(record["created_at"]), "modifiedAt": document360String(record["modified_at"]),
		"articles": articles, "childCategories": children, "raw": record,
	}
}

func document360Hit(record map[string]any) map[string]any {
	var snippet any
	if result, ok := record["_snippet_result"].(map[string]any); ok {
		if content, ok := result["content"].(map[string]any); ok {
			snippet = map[string]any{
				"value": document360String(content["value"]), "matchLevel": document360String(content["match_level"]),
			}
		}
	}

	return map[string]any{
		"articleId": document360String(record["article_id"]), "categoryId": document360String(record["category_id"]),
		"title": document360String(record["title"]), "content": document360String(record["content"]),
		"snippet": snippet, "slug": document360String(record["slug"]),
		"version": document360Number(record["version"]), "order": document360Int(record["order"]),
		"isHidden": document360Bool(record["is_hidden"]), "isDraft": document360Bool(record["is_draft"]),
		"isPrivate": document360Bool(record["is_private"]), "langCode": document360String(record["lang_code"]),
		"objectId": document360String(record["object_id"]), "raw": record,
	}
}
