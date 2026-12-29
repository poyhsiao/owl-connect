package productivity

import (
	"context"
	"net/http"
	"net/url"

	"app/services/contract"
	"app/services/providers"
)

const stormboardAPIBaseURL = "https://api.stormboard.com"

type stormboardExecutor struct {
	client  *http.Client
	baseURL string
}

func NewStormboardExecutor() *stormboardExecutor {
	return &stormboardExecutor{client: http.DefaultClient, baseURL: stormboardAPIBaseURL}
}

func (e *stormboardExecutor) Execute(ctx context.Context, req contract.ExecuteRequest) (any, error) {
	auth, secret, err := providers.ResolveAPIKeySecret(req.Credentials, "Stormboard", providers.APIKeyHeader("x-api-key", ""))
	if err != nil {
		return nil, err
	}
	input := req.Input
	if input == nil {
		input = map[string]any{}
	}
	path := ""
	switch req.ActionID {
	case "stormboard.get_profile":
		path = "/users/profile"
	case "stormboard.list_storms":
		query := providers.ProviderQuery(input, []string{"team", "folder", "needle", "status", "start", "order", "results"}, nil)
		path = "/storms/list"
		if len(query) > 0 {
			path += "?" + query.Encode()
		}
	case "stormboard.list_template_categories":
		path = "/templates/categories"
	case "stormboard.list_templates":
		path = "/templates"
		if category := providers.ProviderOptionalString(input, "category"); category != "" {
			path += "/" + providers.JSEncode(category)
		}
	case "stormboard.get_storm", "stormboard.get_storm_access", "stormboard.list_storm_ideas", "stormboard.list_storm_users", "stormboard.list_storm_connectors", "stormboard.list_storm_tags":
		stormID, err := providers.ProviderPositiveInt(input, "stormId")
		if err != nil {
			return nil, err
		}
		base := "/storms/" + url.PathEscape(providers.ProviderQueryString(stormID))
		switch req.ActionID {
		case "stormboard.get_storm":
			path = base
		case "stormboard.get_storm_access":
			path = base + "/access"
		case "stormboard.list_storm_ideas":
			path = base + "/ideas"
			if value := input["lastModifiedMin"]; value != nil && value != "" {
				query := url.Values{}
				query.Set("lastModifiedMin", providers.ProviderQueryString(value))
				path += "?" + query.Encode()
			}
		case "stormboard.list_storm_users":
			path = base + "/users"
		case "stormboard.list_storm_connectors":
			path = base + "/connectors"
		case "stormboard.list_storm_tags":
			path = base + "/tags"
		}
	default:
		return nil, contract.Errorf(contract.ErrActionNotFound, "Action %s is not supported.", req.ActionID)
	}
	raw, _, err := providers.ProviderRESTCall(ctx, e.client, providers.ProviderCall{
		Method:  http.MethodGet,
		URL:     e.baseURL + path,
		Headers: map[string]string{auth.HeaderName: auth.HeaderValue, "accept": "application/json"},
	}, "Stormboard", secret, false)
	if err != nil {
		return nil, err
	}
	payload, err := providers.ProviderJSONObjectExact(raw, "Stormboard response")
	if err != nil {
		return nil, providers.ProviderRedactError(err, secret)
	}
	switch req.ActionID {
	case "stormboard.get_profile":
		return stormboardObjectField(payload, "profile", secret)
	case "stormboard.list_storms":
		storms, ok := payload["storms"].([]any)
		if !ok {
			return nil, providers.ProviderRedactError(contract.Errorf(contract.ErrProviderRequest, "Stormboard response is missing storms."), secret)
		}
		hasMore, _ := payload["hasmore"].(bool)
		return map[string]any{"hasMore": hasMore, "storms": storms}, nil
	case "stormboard.get_storm":
		return stormboardObjectField(payload, "storm", secret)
	case "stormboard.get_storm_access":
		accessType, ok := payload["type"].(string)
		if !ok {
			return nil, providers.ProviderRedactError(contract.Errorf(contract.ErrProviderRequest, "Stormboard response is missing type."), secret)
		}
		administrator, _ := payload["administrator"].(bool)
		return map[string]any{"access": map[string]any{"administrator": administrator, "type": accessType}}, nil
	case "stormboard.list_templates":
		return stormboardObjectField(payload, "templates", secret)
	default:
		key := stormboardListKey(req.ActionID)
		items, ok := payload[key].([]any)
		if !ok {
			return nil, providers.ProviderRedactError(contract.Errorf(contract.ErrProviderRequest, "Stormboard response is missing %s.", key), secret)
		}
		return map[string]any{key: items}, nil
	}
}

func stormboardListKey(action string) string {
	switch action {
	case "stormboard.list_storm_ideas":
		return "ideas"
	case "stormboard.list_storm_users":
		return "users"
	case "stormboard.list_storm_connectors":
		return "connectors"
	case "stormboard.list_storm_tags":
		return "tags"
	default:
		return "categories"
	}
}

func stormboardObjectField(payload map[string]any, key, secret string) (any, error) {
	value, ok := payload[key].(map[string]any)
	if !ok {
		return nil, providers.ProviderRedactError(contract.Errorf(contract.ErrProviderRequest, "Stormboard response is missing %s.", key), secret)
	}
	return map[string]any{key: value}, nil
}
