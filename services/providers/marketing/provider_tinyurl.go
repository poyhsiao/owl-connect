package marketing

import (
	"context"
	"net/http"
	"net/url"
	"strconv"

	"app/services/contract"
	"app/services/providers"
)

const tinyurlAPIBaseURL = "https://api.tinyurl.com"

// tinyurlExecutor implements the TinyURL create and list actions.
type tinyurlExecutor struct {
	client  *http.Client
	baseURL string
}

func NewTinyurlExecutor() *tinyurlExecutor {
	return &tinyurlExecutor{client: http.DefaultClient, baseURL: tinyurlAPIBaseURL}
}

func (e *tinyurlExecutor) Execute(ctx context.Context, req contract.ExecuteRequest) (any, error) {
	auth, err := providers.ResolveAPIKey(req.Credentials, "TinyURL", providers.APIKeyHeader("Authorization", "Bearer "))
	if err != nil {
		return nil, err
	}

	call := providers.ProviderCall{Headers: map[string]string{auth.HeaderName: auth.HeaderValue}}
	switch req.ActionID {
	case "tinyurl.create_short_url":
		body := map[string]any{}
		for _, field := range []string{"url", "alias", "domain", "expires_at"} {
			if value, ok := req.Input[field].(string); ok && value != "" {
				body[field] = value
			}
		}
		if tags, ok := req.Input["tags"].([]any); ok {
			filtered := []string{}
			for _, item := range tags {
				if tag, ok := item.(string); ok {
					filtered = append(filtered, tag)
				}
			}
			if len(filtered) > 0 {
				body["tags"] = filtered
			}
		}
		call.Method, call.URL, call.Body = http.MethodPost, e.baseURL+"/create", body
	case "tinyurl.list_urls":
		kind, err := providers.ProviderInputString(req.Input, "type")
		if err != nil {
			return nil, err
		}
		query := url.Values{}
		for _, field := range []string{"page", "limit"} {
			if value, ok, err := providers.ProviderOptionalInt(req.Input, field); err != nil {
				return nil, err
			} else if ok {
				query.Set(field, strconv.Itoa(value))
			}
		}
		requestURL := e.baseURL + "/urls/" + url.PathEscape(kind)
		if encoded := query.Encode(); encoded != "" {
			requestURL += "?" + encoded
		}
		call.Method, call.URL = http.MethodGet, requestURL
	default:
		return nil, contract.Errorf(contract.ErrActionNotFound, "Action %s is not supported.", req.ActionID)
	}

	raw, status, err := providers.DoProviderCall(ctx, e.client, call)
	if err != nil {
		return nil, err
	}

	payload, err := providers.ProviderJSONValue(raw)
	if err != nil {
		payload = string(raw)
	}
	if status < 200 || status >= 300 {
		return nil, providers.ProviderStatusError(status, tinyurlMessage(payload, status))
	}

	record, ok := payload.(map[string]any)
	if !ok {
		return nil, contract.Errorf(contract.ErrProviderRequest, "tinyurl response is invalid.")
	}
	if req.ActionID == "tinyurl.create_short_url" {
		return tinyurlCreateResult(record)
	}

	return tinyurlListResult(record)
}

func tinyurlMessage(payload any, status int) string {
	if text, ok := payload.(string); ok && text != "" {
		return text
	}
	if record, ok := payload.(map[string]any); ok {
		if message, ok := record["error"].(string); ok && message != "" {
			return message
		}
		if message, ok := record["message"].(string); ok && message != "" {
			return message
		}
		if errors, ok := record["errors"].([]any); ok {
			for _, item := range errors {
				if message, ok := item.(string); ok && message != "" {
					return message
				}
				if nested, ok := item.(map[string]any); ok {
					if message, ok := nested["message"].(string); ok && message != "" {
						return message
					}
				}
			}
		}
	}

	return "tinyurl request failed with status " + http.StatusText(status)
}

func tinyurlCreateResult(record map[string]any) (map[string]any, error) {
	data, ok := record["data"].(map[string]any)
	if !ok {
		data = record
	}
	tinyURL, err := tinyurlRequired(data, "tiny_url", "create")
	if err != nil {
		return nil, err
	}
	alias, err := tinyurlRequired(data, "alias", "create")
	if err != nil {
		return nil, err
	}
	out := map[string]any{"tiny_url": tinyURL, "alias": alias}
	for _, field := range []string{"domain", "url", "expires_at", "created_at"} {
		if value, ok := data[field].(string); ok && value != "" {
			out[field] = value
		}
	}
	if tags, ok := data["tags"].([]any); ok {
		filtered := []string{}
		for _, item := range tags {
			if tag, ok := item.(string); ok {
				filtered = append(filtered, tag)
			}
		}
		if len(filtered) > 0 {
			out["tags"] = filtered
		}
	}

	return out, nil
}

func tinyurlListResult(record map[string]any) (map[string]any, error) {
	data, ok := record["data"].(map[string]any)
	envelope := record
	if ok {
		if _, nested := data["data"].([]any); nested {
			envelope = data
		}
	}
	items, ok := envelope["data"].([]any)
	if !ok {
		return nil, contract.Errorf(contract.ErrProviderRequest, "tinyurl list response is missing data.")
	}
	parsed := make([]any, 0, len(items))
	for index, item := range items {
		entry, ok := item.(map[string]any)
		if !ok {
			return nil, contract.Errorf(contract.ErrProviderRequest, "tinyurl list item %d is invalid.", index+1)
		}
		tinyURL, err := tinyurlRequired(entry, "tiny_url", "list item "+strconv.Itoa(index+1))
		if err != nil {
			return nil, err
		}
		alias, err := tinyurlRequired(entry, "alias", "list item "+strconv.Itoa(index+1))
		if err != nil {
			return nil, err
		}
		domain, err := tinyurlRequired(entry, "domain", "list item "+strconv.Itoa(index+1))
		if err != nil {
			return nil, err
		}
		createdAt, err := tinyurlRequired(entry, "created_at", "list item "+strconv.Itoa(index+1))
		if err != nil {
			return nil, err
		}
		normalized := map[string]any{
			"tiny_url":   tinyURL,
			"alias":      alias,
			"domain":     domain,
			"archived":   false,
			"created_at": createdAt,
		}
		if value, ok := entry["url"].(string); ok && value != "" {
			normalized["url"] = value
		}
		if archived, ok := entry["archived"].(bool); ok {
			normalized["archived"] = archived
		}
		parsed = append(parsed, normalized)
	}

	out := map[string]any{"data": parsed}
	for _, field := range []string{"code", "page", "limit", "total"} {
		if value, ok, err := providers.ProviderOptionalInt(envelope, field); err != nil {
			return nil, err
		} else if ok {
			out[field] = value
		}
	}

	return out, nil
}

func tinyurlRequired(record map[string]any, field, label string) (string, error) {
	value, ok := record[field].(string)
	if !ok {
		return "", contract.Errorf(contract.ErrProviderRequest, "tinyurl %s response %s is invalid.", label, field)
	}

	return value, nil
}
