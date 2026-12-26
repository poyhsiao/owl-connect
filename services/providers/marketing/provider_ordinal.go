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

const ordinalAPIBaseURL = "https://app.tryordinal.com/api/v1"

type ordinalExecutor struct {
	client  *http.Client
	baseURL string
}

func NewOrdinalExecutor() *ordinalExecutor {
	return &ordinalExecutor{client: http.DefaultClient, baseURL: ordinalAPIBaseURL}
}

func (e *ordinalExecutor) Execute(ctx context.Context, req contract.ExecuteRequest) (any, error) {
	auth, secret, err := providers.ResolveAPIKeySecret(req.Credentials, "Ordinal", providers.APIKeyHeader("Authorization", "Bearer "))
	if err != nil {
		return nil, err
	}

	var path string
	query := url.Values{}
	switch req.ActionID {
	case "ordinal.get_workspace":
		path = "/workspace"
	case "ordinal.list_scheduling_profiles":
		path = "/profiles/scheduling"
	case "ordinal.list_engagement_profiles":
		path = "/profiles/engagement"
	case "ordinal.list_users":
		path = "/users"
	case "ordinal.list_labels", "ordinal.list_posts", "ordinal.list_ideas":
		switch req.ActionID {
		case "ordinal.list_labels":
			path = "/labels"
		case "ordinal.list_posts":
			path = "/posts"
		case "ordinal.list_ideas":
			path = "/ideas"
		}
		for key, value := range req.Input {
			if value == nil {
				continue
			}
			if items, ok := value.([]any); ok {
				cleaned := make([]string, 0, len(items))
				for _, item := range items {
					text := providers.ProviderStringValue(item)
					if text != "" {
						cleaned = append(cleaned, text)
					}
				}
				if len(cleaned) > 0 {
					query.Set(key, strings.Join(cleaned, ","))
				}
				continue
			}
			switch typed := value.(type) {
			case string:
				if typed != "" {
					query.Set(key, typed)
				}
			case bool:
				query.Set(key, strconv.FormatBool(typed))
			case int:
				query.Set(key, strconv.Itoa(typed))
			case float64:
				query.Set(key, strconv.FormatFloat(typed, 'f', -1, 64))
			}
		}
	case "ordinal.get_post", "ordinal.get_idea":
		id, err := providers.ProviderInputString(req.Input, "id")
		if err != nil {
			return nil, err
		}
		field := "post"
		if req.ActionID == "ordinal.get_idea" {
			field = "idea"
		}
		path = "/" + field + "s/" + providers.JSEncode(id)
	default:
		return nil, contract.Errorf(contract.ErrActionNotFound, "Action %s is not supported.", req.ActionID)
	}

	target := strings.TrimRight(e.baseURL, "/") + path
	if len(query) > 0 {
		target += "?" + query.Encode()
	}
	raw, status, err := providers.DoProviderCall(ctx, e.client, providers.ProviderCall{
		Method:  http.MethodGet,
		URL:     target,
		Headers: map[string]string{"Authorization": auth.HeaderValue},
	})
	if err != nil {
		return nil, providers.ProviderRedactError(err, secret)
	}
	payload, decodeErr := providers.ProviderJSONValue(raw)
	if status < 200 || status >= 300 {
		return nil, providers.ProviderRedactError(providers.ProviderError("Ordinal", secret, status, payload), secret)
	}
	if decodeErr != nil {
		return nil, providers.ProviderRedactError(decodeErr, secret)
	}

	switch req.ActionID {
	case "ordinal.get_workspace":
		record, ok := payload.(map[string]any)
		if !ok {
			return nil, contract.Errorf(contract.ErrProviderRequest, "Ordinal returned invalid workspace response.")
		}
		return map[string]any{"workspace": record}, nil
	case "ordinal.list_scheduling_profiles", "ordinal.list_engagement_profiles", "ordinal.list_users":
		items, ok := payload.([]any)
		if !ok {
			return nil, contract.Errorf(contract.ErrProviderRequest, "Ordinal returned an invalid array response.")
		}
		field := "users"
		if req.ActionID == "ordinal.list_scheduling_profiles" {
			field = "profiles"
		} else if req.ActionID == "ordinal.list_engagement_profiles" {
			field = "profiles"
		}
		return map[string]any{field: items}, nil
	case "ordinal.list_labels":
		record, _ := payload.(map[string]any)
		if labels, ok := record["labels"].([]any); ok {
			return map[string]any{"labels": labels}, nil
		}
		return nil, contract.Errorf(contract.ErrProviderRequest, "Ordinal returned invalid labels.")
	case "ordinal.list_posts", "ordinal.list_ideas":
		record, ok := payload.(map[string]any)
		if !ok {
			return nil, contract.Errorf(contract.ErrProviderRequest, "Ordinal returned an invalid list response.")
		}
		field := "posts"
		if req.ActionID == "ordinal.list_ideas" {
			field = "ideas"
		}
		items, ok := record[field].([]any)
		if !ok {
			return nil, contract.Errorf(contract.ErrProviderRequest, "Ordinal returned invalid %s.", field)
		}
		nextCursor, _ := record["nextCursor"].(string)
		return map[string]any{field: items, "nextCursor": nextCursor, "hasMore": record["hasMore"] == true}, nil
	case "ordinal.get_post", "ordinal.get_idea":
		record, ok := payload.(map[string]any)
		if !ok {
			return nil, contract.Errorf(contract.ErrProviderRequest, "Ordinal returned an invalid response.")
		}
		field := "post"
		if req.ActionID == "ordinal.get_idea" {
			field = "idea"
		}
		item, ok := record[field].(map[string]any)
		if !ok {
			return nil, contract.Errorf(contract.ErrProviderRequest, "Ordinal returned invalid %s.", field)
		}
		return map[string]any{field: item}, nil
	}

	return payload, nil
}
