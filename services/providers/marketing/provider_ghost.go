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

const ghostContentPath = "/ghost/api/content/v5.0"

type ghostExecutor struct {
	client  *http.Client
	siteURL string
}

func NewGhostExecutor() *ghostExecutor {
	return &ghostExecutor{client: http.DefaultClient}
}

func (e *ghostExecutor) Execute(ctx context.Context, req contract.ExecuteRequest) (any, error) {
	apiKey, err := providers.ResolveAPIKey(req.Credentials, "Ghost", providers.APIKeyQuery("key"))
	if err != nil {
		return nil, err
	}
	base := e.siteURL
	if base != "" {
		base += ghostContentPath
	}

	var path string
	var query = url.Values{}
	query.Set(apiKey.QueryName, apiKey.QueryValue)
	collection := ""
	switch req.ActionID {
	case "ghost.list_posts", "ghost.get_post":
		collection = "posts"
	case "ghost.list_pages", "ghost.get_page":
		collection = "pages"
	case "ghost.list_tags", "ghost.get_tag":
		collection = "tags"
	case "ghost.list_authors", "ghost.get_author":
		collection = "authors"
	case "ghost.read_settings":
		path = "/settings/"
	default:
		return nil, contract.Errorf(contract.ErrActionNotFound, "Action %q is not supported by ghost.", req.ActionID)
	}
	if collection != "" {
		if strings.HasPrefix(req.ActionID, "ghost.list_") {
			path = "/" + collection + "/"
			for _, key := range []string{"include", "fields", "formats", "filter", "order"} {
				if v := providers.ProviderOptionalString(req.Input, key); v != "" {
					query.Set(key, v)
				}
			}
			for _, key := range []string{"limit", "page"} {
				if v, ok, err := providers.ProviderOptionalInt(req.Input, key); err != nil {
					return nil, err
				} else if ok {
					query.Set(key, strconv.Itoa(v))
				}
			}
		} else {
			id := providers.ProviderOptionalString(req.Input, "id")
			slug := providers.ProviderOptionalString(req.Input, "slug")
			if id == "" && slug == "" {
				return nil, contract.Errorf(contract.ErrInvalidInput, "id or slug is required.")
			}
			if id != "" {
				path = "/" + collection + "/" + providers.JSEncode(id) + "/"
			} else {
				path = "/" + collection + "/slug/" + providers.JSEncode(slug) + "/"
			}
			for _, key := range []string{"include", "fields", "formats"} {
				if v := providers.ProviderOptionalString(req.Input, key); v != "" {
					query.Set(key, v)
				}
			}
		}
	}

	raw, status, err := providers.DoProviderCall(ctx, e.client, providers.ProviderCall{
		Method: http.MethodGet, URL: base + path + "?" + query.Encode(),
		Headers: map[string]string{"accept": "application/json"},
	})
	if err != nil {
		return nil, providers.ProviderRedactError(err, apiKey.QueryValue)
	}
	payload, decodeErr := providers.ProviderJSONObject(raw, "Ghost")
	if decodeErr != nil {
		return nil, providers.ProviderRedactError(decodeErr, apiKey.QueryValue)
	}
	if status < 200 || status >= 300 {
		return nil, providers.ProviderRedactError(ghostError(status, payload), apiKey.QueryValue)
	}
	if req.ActionID == "ghost.read_settings" {
		settings, _ := payload["settings"].(map[string]any)
		return map[string]any{"settings": settings}, nil
	}
	if collection != "" {
		if strings.HasPrefix(req.ActionID, "ghost.list_") {
			items, _ := payload[collection].([]any)
			if items == nil {
				items = []any{}
			}
			normalized := make([]any, 0, len(items))
			for _, item := range items {
				object, _ := item.(map[string]any)
				if object == nil {
					object = map[string]any{}
				}
				normalized = append(normalized, object)
			}
			meta, _ := payload["meta"].(map[string]any)
			return map[string]any{collection: normalized, "meta": meta}, nil
		}
		singular := strings.TrimSuffix(collection, "s")
		items, _ := payload[collection].([]any)
		var resource any
		if len(items) > 0 {
			resource, _ = items[0].(map[string]any)
		}
		return map[string]any{singular: resource}, nil
	}
	return payload, nil
}

func ghostError(status int, payload map[string]any) error {
	message := "Ghost request failed"
	if errors, ok := payload["errors"].([]any); ok && len(errors) > 0 {
		if first, ok := errors[0].(map[string]any); ok {
			if text, ok := first["message"].(string); ok && strings.TrimSpace(text) != "" {
				message = strings.TrimSpace(text)
			}
		}
	}
	if message == "Ghost request failed" {
		if text, ok := payload["message"].(string); ok && strings.TrimSpace(text) != "" {
			message = strings.TrimSpace(text)
		}
	}
	return providers.ProviderStatusError(http.StatusBadGateway, message)
}
