package marketing

import (
	"context"
	"net/http"
	"net/url"
	"strconv"
	"strings"

	"app/services/contract"
	"app/services/providers"
)

const linklyAPIBaseURL = "https://api.linklyhq.com"

var linklyMutationFields = []string{
	"url", "domain", "domain_id", "slug", "name", "note", "enabled", "forward_params",
	"utm_source", "utm_medium", "utm_campaign", "utm_term", "utm_content",
	"expiry_datetime", "expiry_destination", "expiry_clicks", "public_analytics",
	"block_bots", "hide_referrer", "cloaking", "gtm_id", "ga4_tag_id", "fb_pixel_id",
	"tiktok_pixel_id", "og_title", "og_description", "og_image", "head_tags",
	"body_tags", "linkify_words", "replacements", "rules",
}

type linklyExecutor struct {
	client  *http.Client
	baseURL string
}

func NewLinklyExecutor() *linklyExecutor {
	return &linklyExecutor{client: http.DefaultClient, baseURL: linklyAPIBaseURL}
}

func (e *linklyExecutor) Execute(ctx context.Context, req contract.ExecuteRequest) (any, error) {
	switch req.ActionID {
	case "linkly.list_workspaces", "linkly.list_links", "linkly.get_link",
		"linkly.create_link", "linkly.update_link", "linkly.delete_link":
	default:
		return nil, contract.Errorf(contract.ErrActionNotFound, "Action %s is not supported.", req.ActionID)
	}

	auth, secret, err := providers.ResolveAPIKeySecret(req.Credentials, "Linkly", providers.APIKeyHeader("authorization", "Bearer "))
	if err != nil {
		return nil, err
	}

	method := http.MethodGet
	var path string
	query := url.Values{}
	var body map[string]any
	switch req.ActionID {
	case "linkly.list_workspaces":
		path = "/api/v1/workspaces"
	case "linkly.list_links":
		workspaceID, err := providers.ProviderInputString(req.Input, "workspace_id")
		if err != nil {
			return nil, err
		}
		path = "/api/v1/workspace/" + providers.JSEncode(workspaceID) + "/list_links"
		for _, field := range []string{"search", "page", "page_size", "sort_by", "sort_dir"} {
			if value, ok := req.Input[field]; ok && value != nil {
				query.Set(field, providers.ProviderStringValue(value))
			}
		}
		if filter, ok := req.Input["filter"].(map[string]any); ok {
			for _, field := range []string{"domain", "slug", "utm_campaign", "utm_content", "utm_medium", "utm_source", "utm_term"} {
				if value := providers.ProviderOptionalString(filter, field); value != "" {
					query.Set("filter["+field+"]", value)
				}
			}
		}
	case "linkly.get_link":
		id, err := linklyRequiredID(req.Input)
		if err != nil {
			return nil, err
		}
		path = "/api/v1/link/" + providers.JSEncode(id)
		if workspaceID := providers.ProviderOptionalString(req.Input, "workspace_id"); workspaceID != "" {
			query.Set("workspace_id", workspaceID)
		}
	case "linkly.create_link", "linkly.update_link":
		workspaceID, err := providers.ProviderInputString(req.Input, "workspace_id")
		if err != nil {
			return nil, err
		}
		path = "/api/v1/workspace/" + providers.JSEncode(workspaceID) + "/links"
		method = http.MethodPost
		body = map[string]any{}
		if req.ActionID == "linkly.update_link" {
			id, err := linklyRequiredID(req.Input)
			if err != nil {
				return nil, err
			}
			body["id"] = id
		}
		if req.ActionID == "linkly.create_link" {
			if _, err := providers.ProviderInputString(req.Input, "url"); err != nil {
				return nil, err
			}
		}
		for _, field := range linklyMutationFields {
			if value, ok := req.Input[field]; ok {
				body[field] = value
			}
		}
	case "linkly.delete_link":
		workspaceID, err := providers.ProviderInputString(req.Input, "workspace_id")
		if err != nil {
			return nil, err
		}
		id, err := linklyRequiredID(req.Input)
		if err != nil {
			return nil, err
		}
		path = "/api/v1/workspace/" + providers.JSEncode(workspaceID) + "/links/" + providers.JSEncode(id)
		method = http.MethodDelete
	}

	target := strings.TrimRight(e.baseURL, "/") + path
	if len(query) > 0 {
		target += "?" + query.Encode()
	}
	raw, status, err := providers.DoProviderCall(ctx, e.client, providers.ProviderCall{
		Method: method, URL: target, Headers: map[string]string{auth.HeaderName: auth.HeaderValue}, Body: body,
	})
	if err != nil {
		return nil, providers.ProviderRedactError(err, secret)
	}
	payload, parseErr := providers.ProviderJSONValue(raw)
	if parseErr != nil {
		if status < 200 || status >= 300 {
			payload = strings.TrimSpace(string(raw))
		} else {
			return nil, contract.Errorf(contract.ErrProviderRequest, "Linkly response was not valid JSON.")
		}
	}
	if status < 200 || status >= 300 {
		message := providers.ProviderRedactKey(linklyErrorMessage(payload, status), secret)
		return nil, providers.ProviderRedactError(providers.ProviderStatusError(status, message), secret)
	}
	switch req.ActionID {
	case "linkly.list_workspaces":
		items, ok := payload.([]any)
		if !ok {
			return nil, contract.Errorf(contract.ErrProviderRequest, "Linkly workspaces must be an array.")
		}
		return map[string]any{"workspaces": items}, nil
	case "linkly.list_links":
		record, ok := payload.(map[string]any)
		if !ok {
			return nil, contract.Errorf(contract.ErrProviderRequest, "Linkly link list must be an object.")
		}
		links, _ := record["links"].([]any)
		if links == nil {
			return nil, contract.Errorf(contract.ErrProviderRequest, "Linkly link list is missing links.")
		}
		result := map[string]any{"links": links}
		for _, key := range []string{"page_number", "page_size", "total_entries", "total_pages", "total_rows", "workspace_link_count"} {
			if value, ok := record[key]; ok {
				result[key] = value
			}
		}
		return result, nil
	case "linkly.get_link", "linkly.create_link", "linkly.update_link":
		return map[string]any{"link": payload}, nil
	default:
		message := "Link deleted."
		if record, ok := payload.(map[string]any); ok {
			if value := providers.ProviderOptionalString(record, "message"); value != "" {
				message = value
			}
		} else if text, ok := payload.(string); ok && strings.TrimSpace(text) != "" {
			message = strings.TrimSpace(text)
		}
		return map[string]any{"message": message}, nil
	}
}

func linklyRequiredID(input map[string]any) (string, error) {
	value, ok, err := providers.ProviderOptionalInt(input, "id")
	if !ok || err != nil {
		return "", contract.Errorf(contract.ErrInvalidInput, "id must be an integer.")
	}
	return strconv.Itoa(value), nil
}

func linklyErrorMessage(payload any, status int) string {
	if text, ok := payload.(string); ok && strings.TrimSpace(text) != "" {
		return strings.TrimSpace(text)
	}
	if record, ok := payload.(map[string]any); ok {
		for _, key := range []string{"error", "message"} {
			if value := providers.ProviderOptionalString(record, key); value != "" {
				return value
			}
		}
	}
	return ""
}
