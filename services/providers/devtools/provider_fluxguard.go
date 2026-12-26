package devtools

import (
	"context"
	"net/http"
	"strconv"
	"strings"

	"app/services/contract"
	"app/services/providers"
)

const fluxguardBaseURL = "https://api.fluxguard.com"

type fluxguardExecutor struct {
	client  *http.Client
	baseURL string
}

func NewFluxguardExecutor() *fluxguardExecutor {
	return &fluxguardExecutor{client: http.DefaultClient, baseURL: fluxguardBaseURL}
}

func (e *fluxguardExecutor) Execute(ctx context.Context, req contract.ExecuteRequest) (any, error) {
	auth, secret, err := providers.ResolveAPIKeySecret(req.Credentials, "Fluxguard", providers.APIKeyHeader("x-api-key", ""))
	if err != nil {
		return nil, err
	}

	var method, path string
	var body any
	switch req.ActionID {
	case "fluxguard.get_account":
		path = "/account"
	case "fluxguard.add_page":
		url, err := providers.ProviderInputString(req.Input, "url")
		if err != nil {
			return nil, err
		}
		method, path = http.MethodPost, "/add-page"
		pageBody := map[string]any{"url": url}
		fluxguardOptionalString(pageBody, req.Input, "siteId", "sessionId", "nickname")
		if ids := fluxguardStringList(req.Input["categoryIds"]); len(ids) > 0 {
			pageBody["categoryIds"] = ids
		}
		body = pageBody
	case "fluxguard.initiate_crawl":
		site, session, err := fluxguardSiteSession(req.Input)
		if err != nil {
			return nil, err
		}
		method, path = http.MethodPost, "/site/"+site+"/session/"+session+"/crawl"
	case "fluxguard.get_page", "fluxguard.delete_page":
		pagePath, err := fluxguardPagePath(req.Input)
		if err != nil {
			return nil, err
		}
		method, path = http.MethodGet, pagePath
		if req.ActionID == "fluxguard.delete_page" {
			method = http.MethodDelete
		}
	case "fluxguard.get_sample_webhook":
		path = "/account/webhook/sample"
	case "fluxguard.list_webhooks":
		path = "/account/webhook"
	case "fluxguard.upsert_webhook":
		url, err := providers.ProviderInputString(req.Input, "url")
		if err != nil {
			return nil, err
		}
		method, path = http.MethodPut, "/account/webhook"
		body = map[string]any{"url": url}
		if ids := fluxguardStringList(req.Input["siteCategoryIds"]); len(ids) > 0 {
			body.(map[string]any)["siteCategoryIds"] = ids
		}
	case "fluxguard.delete_webhook":
		method, path = http.MethodDelete, "/account/webhook"
	case "fluxguard.list_categories":
		path = "/account/category"
	case "fluxguard.create_category":
		name, err := providers.ProviderInputString(req.Input, "name")
		if err != nil {
			return nil, err
		}
		method, path, body = http.MethodPost, "/account/category", map[string]any{"name": name}
	case "fluxguard.delete_site":
		site, err := providers.ProviderInputString(req.Input, "siteId")
		if err != nil {
			return nil, err
		}
		method, path = http.MethodDelete, "/site/"+providers.JSEncode(site)
	default:
		return nil, contract.Errorf(contract.ErrActionNotFound, "Action %s is not supported.", req.ActionID)
	}
	if method == "" {
		method = http.MethodGet
	}

	raw, status, err := providers.DoProviderCall(ctx, e.client, providers.ProviderCall{
		Method:  method,
		URL:     strings.TrimRight(e.baseURL, "/") + path,
		Headers: map[string]string{"x-api-key": auth.HeaderValue},
		Body:    body,
	})
	if err != nil {
		return nil, providers.ProviderRedactError(err, secret)
	}
	payload, decodeErr := providers.ProviderJSONValue(raw)
	if status < 200 || status >= 300 {
		message := fluxguardErrorMessage(payload)
		if message == "" {
			message = "Fluxguard request failed with status " + strconv.Itoa(status)
		}
		return nil, providers.ProviderStatusError(status, providers.ProviderRedactKey(message, secret))
	}
	if decodeErr != nil {
		return nil, providers.ProviderRedactError(decodeErr, secret)
	}
	if payload == nil {
		payload = map[string]any{}
	}

	switch req.ActionID {
	case "fluxguard.get_account":
		object, ok := payload.(map[string]any)
		if !ok {
			return nil, contract.Errorf(contract.ErrProviderRequest, "Fluxguard returned an invalid payload.")
		}
		return map[string]any{
			"account": map[string]any{
				"id":     fluxguardFirstString(object, "id", "accountId", "account_id", "orgId", "org_id"),
				"status": fluxguardFirstString(object, "status", "accountStatus", "account_status"),
				"raw":    object,
			},
		}, nil
	case "fluxguard.add_page":
		object, ok := payload.(map[string]any)
		if !ok {
			return nil, contract.Errorf(contract.ErrProviderRequest, "Fluxguard returned an invalid payload.")
		}
		return map[string]any{"page": map[string]any{
			"siteId":    fluxguardFirstString(object, "siteId", "site_id"),
			"sessionId": fluxguardFirstString(object, "sessionId", "session_id"),
			"pageId":    fluxguardFirstString(object, "pageId", "page_id"),
			"raw":       object,
		}}, nil
	case "fluxguard.get_page":
		object, ok := payload.(map[string]any)
		if !ok {
			return nil, contract.Errorf(contract.ErrProviderRequest, "Fluxguard returned an invalid payload.")
		}
		return map[string]any{"page": map[string]any{
			"siteId":    fluxguardFirstString(object, "siteId", "site_id"),
			"sessionId": fluxguardFirstString(object, "sessionId", "session_id"),
			"pageId":    fluxguardFirstString(object, "pageId", "page_id", "id"),
			"url":       fluxguardFirstString(object, "url", "href"),
			"raw":       object,
		}}, nil
	case "fluxguard.get_sample_webhook":
		object, ok := payload.(map[string]any)
		if !ok {
			return nil, contract.Errorf(contract.ErrProviderRequest, "Fluxguard returned an invalid payload.")
		}
		return map[string]any{"sample": object}, nil
	case "fluxguard.list_webhooks":
		return map[string]any{"webhooks": fluxguardWebhookList(payload)}, nil
	case "fluxguard.upsert_webhook":
		object, ok := payload.(map[string]any)
		if !ok {
			return nil, contract.Errorf(contract.ErrProviderRequest, "Fluxguard returned an invalid payload.")
		}
		return map[string]any{"webhook": map[string]any{
			"id":  fluxguardFirstString(object, "id", "webhookId", "webhook_id"),
			"url": fluxguardFirstString(object, "url", "webhookUrl", "webhook_url"),
			"raw": object,
		}}, nil
	case "fluxguard.list_categories":
		object, ok := payload.(map[string]any)
		if !ok {
			return nil, contract.Errorf(contract.ErrProviderRequest, "Fluxguard returned an invalid payload.")
		}
		return map[string]any{"categories": fluxguardCategoryList(object), "raw": object}, nil
	case "fluxguard.create_category":
		object, ok := payload.(map[string]any)
		if !ok {
			return nil, contract.Errorf(contract.ErrProviderRequest, "Fluxguard returned an invalid payload.")
		}
		id := fluxguardFirstString(object, "id", "categoryId", "category_id")
		if id == "" {
			return nil, contract.Errorf(contract.ErrProviderRequest, "Fluxguard returned a category without an ID.")
		}
		return map[string]any{"category": map[string]any{
			"id":   id,
			"name": fluxguardFirstString(object, "name"),
			"type": fluxguardFirstString(object, "type", "categoryType", "category_type"),
			"raw":  object,
		}}, nil
	default:
		object, _ := payload.(map[string]any)
		return map[string]any{"result": map[string]any{"ok": true, "raw": object}}, nil
	}
}

func fluxguardOptionalString(body, input map[string]any, keys ...string) {
	for _, key := range keys {
		if value := providers.ProviderOptionalString(input, key); value != "" {
			body[key] = value
		}
	}
}

func fluxguardStringList(value any) []string {
	list, ok := value.([]any)
	if !ok {
		return nil
	}
	out := make([]string, 0, len(list))
	for _, item := range list {
		if text, ok := item.(string); ok && text != "" {
			out = append(out, text)
		}
	}

	return out
}

func fluxguardSiteSession(input map[string]any) (string, string, error) {
	site, err := providers.ProviderInputString(input, "siteId")
	if err != nil {
		return "", "", err
	}
	session, err := providers.ProviderInputString(input, "sessionId")
	if err != nil {
		return "", "", err
	}

	return providers.JSEncode(site), providers.JSEncode(session), nil
}

func fluxguardPagePath(input map[string]any) (string, error) {
	site, session, err := fluxguardSiteSession(input)
	if err != nil {
		return "", err
	}
	page, err := providers.ProviderInputString(input, "pageId")
	if err != nil {
		return "", err
	}

	return "/site/" + site + "/session/" + session + "/page/" + providers.JSEncode(page), nil
}

func fluxguardFirstString(object map[string]any, keys ...string) string {
	for _, key := range keys {
		if value, ok := object[key].(string); ok && value != "" {
			return value
		}
	}

	return ""
}

func fluxguardWebhookList(payload any) []any {
	items := make([]any, 0)
	var list []any
	switch value := payload.(type) {
	case []any:
		list = value
	case map[string]any:
		if webhooks, ok := value["webhooks"].([]any); ok {
			list = webhooks
		} else if data, ok := value["data"].([]any); ok {
			list = data
		}
	}
	for _, item := range list {
		object, ok := item.(map[string]any)
		if !ok {
			continue
		}
		items = append(items, map[string]any{
			"id":  fluxguardFirstString(object, "id", "webhookId", "webhook_id"),
			"url": fluxguardFirstString(object, "url", "webhookUrl", "webhook_url"),
			"raw": object,
		})
	}

	return items
}

func fluxguardCategoryList(object map[string]any) []any {
	items := make([]any, 0)
	var list []any
	if categories, ok := object["categories"].([]any); ok {
		list = categories
	} else if data, ok := object["data"].([]any); ok {
		list = data
	}
	for _, item := range list {
		if category, ok := item.(map[string]any); ok {
			items = append(items, fluxguardNormalizeCategory(category, ""))
		}
	}
	if list == nil {
		for key, value := range object {
			if category, ok := value.(map[string]any); ok {
				items = append(items, fluxguardNormalizeCategory(category, key))
			}
		}
	}

	return items
}

func fluxguardNormalizeCategory(object map[string]any, idOverride string) map[string]any {
	id := fluxguardFirstString(object, "id", "categoryId", "category_id")
	if id == "" {
		id = idOverride
	}

	return map[string]any{
		"id":   id,
		"name": fluxguardFirstString(object, "name"),
		"type": fluxguardFirstString(object, "type", "categoryType", "category_type"),
		"raw":  object,
	}
}

func fluxguardErrorMessage(payload any) string {
	object, ok := payload.(map[string]any)
	if !ok {
		if text, ok := payload.(string); ok {
			return text
		}
		return ""
	}
	for _, key := range []string{"message", "error", "errorMessage"} {
		if value, ok := object[key].(string); ok && value != "" {
			return value
		}
	}

	return ""
}
