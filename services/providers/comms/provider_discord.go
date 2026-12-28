package comms

import (
	"context"
	"encoding/json"
	"net/http"
	"net/url"
	"strings"

	"app/services/contract"
	"app/services/providers"
)

const discordAuthAPIBaseURL = "https://discord.com/api"

type DiscordRoute struct {
	Method        string
	Path          string
	PathKeys      []string
	PathMap       map[string]string
	Query         []string
	QueryMap      map[string]string
	FixedQuery    map[string]string
	Body          []string
	BodyMap       map[string]string
	FixedBody     map[string]any
	BodyObject    string
	ExtraRequired []string
	OutputKey     string
	QueryJSON     []string
	QueryCSV      []string
	BodyCSV       []string
}

var discordAuthRequiredFields = map[string][]string{
	"discord.delete_my_application_role_connection":     []string{"application_id"},
	"discord.get_current_user_application_entitlements": []string{"application_id"},
	"discord.get_gateway":                               nil,
	"discord.get_guild_template":                        []string{"code"},
	"discord.get_guild_widget":                          []string{"guild_id"},
	"discord.get_guild_widget_png":                      []string{"guild_id"},
	"discord.get_invite":                                []string{"invite_code"},
	"discord.get_my_application_role_connection":        []string{"application_id"},
	"discord.get_my_guild_member":                       []string{"guild_id"},
	"discord.get_my_oauth2_authorization":               nil,
	"discord.get_my_user":                               nil,
	"discord.get_openid_connect_userinfo":               nil,
	"discord.get_public_keys":                           nil,
	"discord.get_user":                                  []string{"user_id"},
	"discord.list_my_connections":                       nil,
	"discord.list_my_guilds":                            nil,
	"discord.list_sticker_packs":                        nil,
	"discord.resolve_invite":                            []string{"code"},
	"discord.update_my_application_role_connection":     []string{"application_id"},
}

var discordAuthRoutes = map[string]DiscordRoute{
	"discord.delete_my_application_role_connection": {
		Method: "DELETE",
		Path:   "/v10/users/@me/applications/{application_id}/role-connection",
		PathMap: map[string]string{
			"{application_id}": "application_id",
		},
	},
	"discord.get_current_user_application_entitlements": {
		Method: "GET",
		Path:   "/v10/users/@me/applications/{application_id}/entitlements",
		PathMap: map[string]string{
			"{application_id}": "application_id",
		},
		Query: []string{"sku_ids", "exclude_consumed"},
	},
	"discord.get_gateway": {
		Method: "GET",
		Path:   "/v10/gateway",
	},
	"discord.get_guild_template": {
		Method: "GET",
		Path:   "/v10/guilds/templates/{code}",
		PathMap: map[string]string{
			"{code}": "code",
		},
	},
	"discord.get_guild_widget": {
		Method: "GET",
		Path:   "/v10/guilds/{guild_id}/widget.json",
		PathMap: map[string]string{
			"{guild_id}": "guild_id",
		},
	},
	"discord.get_guild_widget_png": {
		Method: "GET",
		Path:   "/v10/guilds/{guild_id}/widget.png",
		PathMap: map[string]string{
			"{guild_id}": "guild_id",
		},
		Query: []string{"style"},
	},
	"discord.get_invite": {
		Method: "GET",
		Path:   "/v10/invites/{invite_code}",
		PathMap: map[string]string{
			"{invite_code}": "invite_code",
		},
		Query: []string{"with_counts", "guild_scheduled_event_id", "target_channel_id", "target_message_id"},
	},
	"discord.get_my_application_role_connection": {
		Method: "GET",
		Path:   "/v10/users/@me/applications/{application_id}/role-connection",
		PathMap: map[string]string{
			"{application_id}": "application_id",
		},
	},
	"discord.get_my_guild_member": {
		Method: "GET",
		Path:   "/v10/users/@me/guilds/{guild_id}/member",
		PathMap: map[string]string{
			"{guild_id}": "guild_id",
		},
	},
	"discord.get_my_oauth2_authorization": {
		Method: "GET",
		Path:   "/oauth2/@me",
	},
	"discord.get_my_user": {
		Method: "GET",
		Path:   "/v10/users/@me",
	},
	"discord.get_openid_connect_userinfo": {
		Method: "GET",
		Path:   "/oauth2/userinfo",
	},
	"discord.get_public_keys": {
		Method: "GET",
		Path:   "/oauth2/keys",
	},
	"discord.get_user": {
		Method:        "GET",
		Path:          "/v10/users/@me",
		ExtraRequired: []string{"user_id"},
	},
	"discord.list_my_connections": {
		Method: "GET",
		Path:   "/v10/users/@me/connections",
	},
	"discord.list_my_guilds": {
		Method: "GET",
		Path:   "/v10/users/@me/guilds",
		Query:  []string{"before", "after", "limit", "with_counts"},
	},
	"discord.list_sticker_packs": {
		Method: "GET",
		Path:   "/v10/sticker-packs",
	},
	"discord.resolve_invite": {
		Method: "GET",
		Path:   "/v10/invites/{code}",
		PathMap: map[string]string{
			"{code}": "code",
		},
		Query: []string{"with_counts", "guild_scheduled_event_id", "target_channel_id", "target_message_id"},
	},
	"discord.update_my_application_role_connection": {
		Method: "PUT",
		Path:   "/v10/users/@me/applications/{application_id}/role-connection",
		PathMap: map[string]string{
			"{application_id}": "application_id",
		},
		Body: []string{"platform_name", "platform_username", "metadata"},
	},
}

type DiscordExecutor struct {
	client  *http.Client
	baseURL string
}

func NewDiscordExecutor() *DiscordExecutor {
	return &DiscordExecutor{client: http.DefaultClient, baseURL: discordAuthAPIBaseURL}
}

func (e *DiscordExecutor) Execute(ctx context.Context, req contract.ExecuteRequest) (any, error) {
	route, ok := discordAuthRoutes[req.ActionID]
	if !ok {
		return nil, contract.Errorf(contract.ErrActionNotFound, "Action %s is not supported.", req.ActionID)
	}
	secret, tokenType, _, err := providers.ProviderOAuthCredential(req.Credentials, "Discord")
	if err != nil {
		return nil, err
	}

	input := req.Input
	if input == nil {
		input = map[string]any{}
	}
	for _, field := range discordAuthRequiredFields[req.ActionID] {
		if err := discordAuthRequireField(input, field); err != nil {
			return nil, err
		}
	}
	for _, field := range route.ExtraRequired {
		if err := discordAuthRequireField(input, field); err != nil {
			return nil, err
		}
	}

	path := route.Path

	for _, key := range route.PathKeys {
		value, err := discordAuthPathValue(input, key)
		if err != nil {
			return nil, err
		}
		path = strings.ReplaceAll(path, "{"+key+"}", value)
	}
	for segment, key := range route.PathMap {
		value, err := discordAuthPathValue(input, key)
		if err != nil {
			return nil, err
		}
		path = strings.ReplaceAll(path, "{"+segment+"}", value)
	}
	query := url.Values{}
	for key, value := range route.FixedQuery {
		query.Set(key, value)
	}
	for _, key := range route.Query {
		if value, ok := input[key]; ok && value != nil {
			query.Set(key, providers.ProviderStringValue(value))
		}
	}
	for key, field := range route.QueryMap {
		if value, ok := input[field]; ok && value != nil {
			query.Set(key, providers.ProviderStringValue(value))
		}
	}
	for _, key := range route.QueryJSON {
		if value, ok := input[key]; ok && value != nil {
			encoded, err := json.Marshal(value)
			if err != nil {
				return nil, contract.Errorf(contract.ErrInvalidInput, "%s must be JSON-serializable.", key)
			}
			query.Set(key, string(encoded))
		}
	}

	for _, key := range route.QueryCSV {
		if value, ok := input[key]; ok && value != nil {
			if items, ok := value.([]any); ok {
				parts := make([]string, 0, len(items))
				for _, item := range items {
					parts = append(parts, providers.ProviderStringValue(item))
				}
				query.Set(key, strings.Join(parts, ","))
			} else {
				query.Set(key, providers.ProviderStringValue(value))
			}
		}
	}

	target := strings.TrimRight(e.baseURL, "/") + path
	if len(query) > 0 {
		target += "?" + query.Encode()
	}
	method := route.Method
	if method == "" {
		method = http.MethodGet
	}
	headers := map[string]string{"accept": "application/json", "authorization": tokenType + " " + secret}

	body, err := discordAuthBuildBody(input, route, secret)
	if err != nil {
		return nil, providers.ProviderRedactError(err, secret)
	}

	if body != nil {
		headers["content-type"] = "application/json"
	}
	raw, status, err := providers.DoProviderCall(ctx, e.client, providers.ProviderCall{
		Method: method, URL: target, Headers: headers, Body: body,
	})
	if err != nil {
		return nil, providers.ProviderRedactError(err, secret)
	}
	payload, parseErr := providers.ProviderJSONValue(raw)
	if status < 200 || status >= 300 {
		return nil, providers.ProviderRedactError(discordAuthStatusError(status, providers.ProviderJSONErrorMessage(raw, "message", "error", "detail", "error_description", "title")), secret)
	}
	if parseErr != nil {
		if len(strings.TrimSpace(string(raw))) == 0 {
			return map[string]any{}, nil
		}
		return nil, providers.ProviderRedactError(contract.Errorf(contract.ErrProviderRequest, "Discord"+" returned invalid JSON."), secret)
	}
	if route.OutputKey != "" {
		record, ok := payload.(map[string]any)
		if !ok {
			return nil, providers.ProviderRedactError(providers.ProviderStatusError(http.StatusBadGateway, "Discord"+" returned invalid JSON."), secret)
		}
		payload = record[route.OutputKey]
	}

	return payload, nil
}

func discordAuthBuildBody(input map[string]any, route DiscordRoute, secret string) (any, error) {
	var payload map[string]any
	if route.BodyObject != "" {
		value, ok := input[route.BodyObject].(map[string]any)
		if !ok {
			return nil, contract.Errorf(contract.ErrInvalidInput, "%s must be an object.", route.BodyObject)
		}
		payload = map[string]any{}
		for k, v := range value {
			payload[k] = v
		}
	} else {
		payload = map[string]any{}
	}
	for key, value := range route.FixedBody {
		payload[key] = value
	}
	for _, key := range route.Body {
		if value, ok := input[key]; ok && value != nil {
			payload[key] = value
		}
	}
	for key, field := range route.BodyMap {
		if value, ok := input[field]; ok && value != nil {
			payload[key] = value
		}
	}
	for _, key := range route.BodyCSV {
		if value, ok := payload[key].([]any); ok {
			parts := make([]string, 0, len(value))
			for _, item := range value {
				parts = append(parts, providers.ProviderStringValue(item))
			}
			payload[key] = strings.Join(parts, ",")
		}
	}

	if len(payload) == 0 {
		return nil, nil
	}
	return payload, nil
}

func discordAuthRequireField(input map[string]any, name string) error {
	value, ok := input[name]
	if !ok || value == nil {
		return contract.Errorf(contract.ErrInvalidInput, "%s is required.", name)
	}
	switch typed := value.(type) {
	case string:
		if strings.TrimSpace(typed) == "" {
			return contract.Errorf(contract.ErrInvalidInput, "%s is required.", name)
		}
	case []any:
		if len(typed) == 0 {
			return contract.Errorf(contract.ErrInvalidInput, "%s must not be empty.", name)
		}
	case map[string]any:
		if len(typed) == 0 {
			return contract.Errorf(contract.ErrInvalidInput, "%s must not be empty.", name)
		}
	}
	return nil
}

func discordAuthPathValue(input map[string]any, name string) (string, error) {
	if err := discordAuthRequireField(input, name); err != nil {
		return "", err
	}
	return strings.ReplaceAll(url.QueryEscape(providers.ProviderStringValue(input[name])), "+", "%20"), nil
}

func discordAuthStatusError(status int, message string) error {
	if status == http.StatusTooManyRequests {
		return &contract.RuntimeError{Code: "rate_limited", Status: status, Message: message}
	}
	if status == http.StatusBadRequest || status == http.StatusNotFound || status == http.StatusConflict || status == http.StatusUnprocessableEntity {
		return contract.Errorf(contract.ErrInvalidInput, "%s", message)
	}
	return providers.ProviderStatusError(status, message)
}
