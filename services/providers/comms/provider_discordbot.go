package comms

import (
	"context"
	"encoding/base64"
	"net/http"
	"net/url"
	"strconv"
	"strings"

	"app/services/contract"
	"app/services/providers"
)

const discordbotBaseURL = "https://discord.com/api/v10"

type discordbotExecutor struct {
	client  *http.Client
	baseURL string
}

func NewDiscordbotExecutor() *discordbotExecutor {
	return &discordbotExecutor{}
}

type discordRoute struct {
	method   string
	path     string
	query    []string
	body     []string
	nullable []string
	wrap     string
	success  bool
	public   bool
	audit    bool
	special  string
}

func (e *discordbotExecutor) Execute(ctx context.Context, req contract.ExecuteRequest) (any, error) {
	action := strings.TrimPrefix(req.ActionID, "discordbot.")
	route, ok := discordRouteFor(action)
	if !ok {
		return nil, contract.Errorf(contract.ErrActionNotFound, "Action %s is not supported.", req.ActionID)
	}
	apiKey, err := providers.ParseAPIKeyCredential(req.Credentials, "Discord Bot")
	if err != nil || strings.TrimSpace(apiKey) == "" {
		return nil, contract.Errorf(contract.ErrCredentialInvalid, "The Discord Bot Connection credential needs an apiKey.")
	}
	input := req.Input

	if route.special == "test_auth" {
		return e.testAuth(ctx, apiKey)
	}
	if route.special == "list_messages" {
		cursors := 0
		for _, key := range []string{"around", "before", "after"} {
			if providers.ProviderOptionalString(input, key) != "" {
				cursors++
			}
		}
		if cursors > 1 {
			return nil, contract.Errorf(contract.ErrInvalidInput, "list_messages accepts only one of around, before, or after.")
		}
	}
	if action == "search_guild_members" {
		if _, err := providers.ProviderInputString(input, "query"); err != nil {
			return nil, err
		}
	}
	if action == "create_guild_channel" {
		if _, err := providers.ProviderInputString(input, "name"); err != nil {
			return nil, err
		}
	}
	if action == "add_guild_member" {
		if _, err := providers.ProviderInputString(input, "access_token"); err != nil {
			return nil, err
		}
	}
	path, err := discordBuildPath(route.path, input)
	if err != nil {
		return nil, err
	}
	body, err := discordBuildBody(route, input)
	if err != nil {
		return nil, err
	}
	query, err := discordBuildQuery(route, input)
	if err != nil {
		return nil, err
	}
	headers := map[string]string{}
	if !route.public {
		headers["Authorization"] = "Bot " + apiKey
	}
	if route.audit {
		if reason := providers.ProviderOptionalString(input, "audit_log_reason"); reason != "" {
			headers["X-Audit-Log-Reason"] = providers.JSEncode(reason)
		}
	}
	if body != nil {
		headers["content-type"] = "application/json"
	}

	client := e.client
	if client == nil {
		client = http.DefaultClient
	}
	base := e.baseURL
	if base == "" {
		base = discordbotBaseURL
	}
	var responseHeader http.Header
	raw, status, err := providers.DoProviderCall(ctx, client, providers.ProviderCall{
		Method:         route.method,
		URL:            providers.ProviderURL(base, path, query),
		Body:           body,
		Headers:        headers,
		ResponseHeader: &responseHeader,
	})
	if err != nil {
		return nil, providers.ProviderRedactError(err, apiKey)
	}
	if status == http.StatusNoContent {
		switch route.special {
		case "add_guild_member":
			return map[string]any{"already_member": true, "member": nil}, nil
		case "modify_guild_member":
			return map[string]any{"member": nil}, nil
		}
		if route.wrap != "" {
			return map[string]any{route.wrap: nil}, nil
		}
		if route.success || route.method == http.MethodDelete || route.method == http.MethodPut || route.method == http.MethodPatch {
			return map[string]any{"success": true}, nil
		}
		return map[string]any{}, nil
	}
	if status < 200 || status >= 300 {
		return nil, providers.ProviderRedactError(discordStatusError(status, raw), apiKey)
	}
	if route.special == "widget_png" {
		guildID := providers.ProviderOptionalString(input, "guild_id")
		style := providers.ProviderOptionalString(input, "style")
		if style == "" {
			style = "shield"
		}
		return map[string]any{
			"filename":   "discord-guild-" + guildID + "-widget-" + style + ".png",
			"mimeType":   responseHeader.Get("content-type"),
			"sizeBytes":  len(raw),
			"dataBase64": base64.StdEncoding.EncodeToString(raw),
		}, nil
	}
	payload, err := providers.ProviderJSONValue(raw)
	if err != nil {
		return nil, providers.ProviderRedactError(err, apiKey)
	}
	switch route.special {
	case "list_active_guild_threads":
		record, _ := payload.(map[string]any)
		return map[string]any{
			"threads": discordArrayOrEmpty(record["threads"]),
			"members": discordArrayOrEmpty(record["members"]),
		}, nil
	case "bulk_guild_ban":
		record, _ := payload.(map[string]any)
		return map[string]any{
			"banned_users": discordArrayOrEmpty(record["banned_users"]),
			"failed_users": discordArrayOrEmpty(record["failed_users"]),
		}, nil
	case "get_guild_role_member_counts":
		record, _ := payload.(map[string]any)
		return map[string]any{"member_counts": record}, nil
	}
	if route.wrap != "" {
		return map[string]any{route.wrap: payload}, nil
	}
	if payload == nil {
		return map[string]any{}, nil
	}

	return payload, nil
}

func (e *discordbotExecutor) testAuth(ctx context.Context, apiKey string) (any, error) {
	client := e.client
	if client == nil {
		client = http.DefaultClient
	}
	base := e.baseURL
	if base == "" {
		base = discordbotBaseURL
	}
	raw, status, err := providers.DoProviderCall(ctx, client, providers.ProviderCall{
		Method:  http.MethodGet,
		URL:     providers.ProviderURL(base, "/applications/@me", nil),
		Headers: map[string]string{"Authorization": "Bot " + apiKey},
	})
	if err != nil {
		return nil, providers.ProviderRedactError(err, apiKey)
	}
	if status >= 200 && status < 300 {
		return map[string]any{"auth_ok": true, "status_code": status}, nil
	}

	return map[string]any{
		"auth_ok":     false,
		"status_code": status,
		"error_body":  providers.ProviderRedactKey(string(raw), apiKey),
	}, nil
}

func discordStatusError(status int, raw []byte) error {
	payload, _ := providers.ProviderJSONObject(raw, "Discord")
	message := providers.ProviderErrorMessage(payload)
	if message == "" {
		message = strings.TrimSpace(string(raw))
	}
	if message == "" {
		message = "Discord request failed with HTTP " + strconv.Itoa(status)
	}
	if status == http.StatusForbidden {
		return contract.Errorf(contract.ErrInvalidInput, "%s", message)
	}

	return providers.ProviderStatusError(status, message)
}

func discordBuildPath(template string, input map[string]any) (string, error) {
	path := template
	for _, key := range []string{"guild_id", "user_id", "channel_id", "message_id", "role_id", "integration_id", "application_id"} {
		placeholder := "{" + key + "}"
		if !strings.Contains(path, placeholder) {
			continue
		}
		value, err := providers.ProviderInputString(input, key)
		if err != nil {
			return "", err
		}
		if !discordSnowflakeValid(value) {
			return "", contract.Errorf(contract.ErrInvalidInput, "%s must be a numeric Discord snowflake id.", key)
		}
		path = strings.ReplaceAll(path, placeholder, value)
	}

	return path, nil
}

func discordSnowflakeValid(value string) bool {
	if value == "" {
		return false
	}
	for i := range value {
		if value[i] < '0' || value[i] > '9' {
			return false
		}
	}

	return true
}

func discordBuildQuery(route discordRoute, input map[string]any) (url.Values, error) {
	query := url.Values{}
	special := map[string]bool{
		"around": true, "before": true, "after": true, "with_counts": true, "include_roles": true,
	}
	for _, key := range route.query {
		value, exists := input[key]
		if !exists || value == nil {
			continue
		}
		if !special[key] && value == "" {
			continue
		}
		switch typed := value.(type) {
		case bool:
			query.Set(key, strconv.FormatBool(typed))
		case float64:
			query.Set(key, providers.ProviderStringValue(typed))
		case int:
			query.Set(key, strconv.Itoa(typed))
		case []any:
			parts := make([]string, 0, len(typed))
			for _, item := range typed {
				if text, ok := item.(string); ok && text != "" {
					parts = append(parts, text)
				}
			}
			if len(parts) > 0 {
				query.Set(key, strings.Join(parts, ","))
			}
		case string:
			if typed != "" {
				query.Set(key, typed)
			}
		}
	}

	return query, nil
}

func discordBuildBody(route discordRoute, input map[string]any) (any, error) {
	switch route.special {
	case "channel_positions", "role_positions":
		return discordPositionsBody(input)
	}
	if len(route.body) == 0 {
		return nil, nil
	}
	nullable := map[string]bool{}
	for _, key := range route.nullable {
		nullable[key] = true
	}
	body := map[string]any{}
	for _, key := range route.body {
		value, exists := input[key]
		if !exists {
			continue
		}
		if value == nil {
			if nullable[key] {
				body[key] = nil
			}
			continue
		}
		if text, ok := value.(string); ok && text == "" && !nullable[key] {
			continue
		}
		body[key] = value
	}
	if route.special == "create_message" && len(body) == 0 {
		return nil, contract.Errorf(contract.ErrInvalidInput, "create_message requires content, embeds, components, or message_reference.")
	}
	if route.special == "create_guild_channel" {
		topic, _ := body["topic"].(string)
		channelType, ok, err := providers.ProviderOptionalInt(input, "type")
		if err != nil {
			return nil, err
		}
		if ok && topic != "" && channelType != 15 && channelType != 16 && len([]rune(topic)) > 1024 {
			return nil, contract.Errorf(contract.ErrInvalidInput, "topic must be at most 1024 characters unless type is 15 (forum) or 16 (media).")
		}
	}
	if route.special == "bulk_guild_ban" {
		ids, ok, err := providers.ProviderOptionalStrings(input, "user_ids")
		if err != nil || !ok || len(ids) == 0 {
			return nil, contract.Errorf(contract.ErrInvalidInput, "user_ids must be a non-empty array of user ids.")
		}
		body["user_ids"] = ids
	}
	if len(body) == 0 {
		return nil, nil
	}

	return body, nil
}

func discordPositionsBody(input map[string]any) (any, error) {
	items, ok, err := providers.ProviderOptionalList(input, "positions")
	if err != nil || !ok || len(items) == 0 {
		return nil, contract.Errorf(contract.ErrInvalidInput, "positions must be a non-empty array.")
	}
	result := make([]any, 0, len(items))
	for _, item := range items {
		position, ok := item.(map[string]any)
		if !ok {
			return nil, contract.Errorf(contract.ErrInvalidInput, "positions must contain objects.")
		}
		id, err := providers.ProviderInputString(position, "id")
		if err != nil {
			return nil, err
		}
		entry := map[string]any{"id": id}
		for _, key := range []string{"position", "lock_permissions", "parent_id", "flags"} {
			if value, exists := position[key]; exists && value != nil {
				entry[key] = value
			}
		}
		result = append(result, entry)
	}

	return result, nil
}

func discordArrayOrEmpty(value any) []any {
	items, ok := value.([]any)
	if !ok {
		return []any{}
	}

	return items
}

func discordRouteFor(action string) (discordRoute, bool) {
	switch action {
	case "test_auth":
		return discordRoute{method: http.MethodGet, path: "/applications/@me", special: "test_auth"}, true
	case "get_my_application":
		return discordRoute{method: http.MethodGet, path: "/applications/@me"}, true
	case "get_application":
		return discordRoute{method: http.MethodGet, path: "/applications/{application_id}"}, true
	case "get_public_keys":
		return discordRoute{method: http.MethodGet, path: "/oauth2/keys", public: true}, true
	case "get_gateway":
		return discordRoute{method: http.MethodGet, path: "/gateway", public: true}, true
	case "get_bot_gateway":
		return discordRoute{method: http.MethodGet, path: "/gateway/bot"}, true
	case "get_user":
		return discordRoute{method: http.MethodGet, path: "/users/{user_id}"}, true
	case "get_channel":
		return discordRoute{method: http.MethodGet, path: "/channels/{channel_id}"}, true
	case "list_messages":
		return discordRoute{method: http.MethodGet, path: "/channels/{channel_id}/messages", query: []string{"around", "before", "after", "limit"}, wrap: "messages", special: "list_messages"}, true
	case "create_message":
		return discordRoute{method: http.MethodPost, path: "/channels/{channel_id}/messages", body: []string{"content", "embeds", "components", "allowed_mentions", "message_reference", "tts", "flags"}, wrap: "message", special: "create_message"}, true
	case "delete_message":
		return discordRoute{method: http.MethodDelete, path: "/channels/{channel_id}/messages/{message_id}", success: true}, true

	case "get_guild":
		return discordRoute{method: http.MethodGet, path: "/guilds/{guild_id}", query: []string{"with_counts"}}, true
	case "get_guild_preview":
		return discordRoute{method: http.MethodGet, path: "/guilds/{guild_id}/preview"}, true
	case "modify_guild":
		return discordRoute{
			method: http.MethodPatch, path: "/guilds/{guild_id}", audit: true,
			body:     []string{"name", "verification_level", "default_message_notifications", "explicit_content_filter", "afk_channel_id", "afk_timeout", "icon", "splash", "discovery_splash", "banner", "system_channel_id", "system_channel_flags", "rules_channel_id", "public_updates_channel_id", "safety_alerts_channel_id", "preferred_locale", "features", "description", "premium_progress_bar_enabled"},
			nullable: []string{"verification_level", "default_message_notifications", "explicit_content_filter", "afk_channel_id", "icon", "splash", "discovery_splash", "banner", "system_channel_id", "rules_channel_id", "public_updates_channel_id", "safety_alerts_channel_id", "preferred_locale", "description"},
		}, true
	case "list_guild_channels":
		return discordRoute{method: http.MethodGet, path: "/guilds/{guild_id}/channels", wrap: "channels"}, true
	case "create_guild_channel":
		return discordRoute{
			method: http.MethodPost, path: "/guilds/{guild_id}/channels", audit: true, wrap: "channel", special: "create_guild_channel",
			body:     []string{"name", "type", "topic", "bitrate", "user_limit", "rate_limit_per_user", "position", "permission_overwrites", "parent_id", "nsfw", "rtc_region", "video_quality_mode", "default_auto_archive_duration", "default_reaction_emoji", "available_tags", "default_sort_order", "default_forum_layout", "default_thread_rate_limit_per_user", "flags"},
			nullable: []string{"rtc_region"},
		}, true
	case "modify_guild_channel_positions":
		return discordRoute{method: http.MethodPatch, path: "/guilds/{guild_id}/channels", audit: true, success: true, special: "channel_positions"}, true
	case "list_active_guild_threads":
		return discordRoute{method: http.MethodGet, path: "/guilds/{guild_id}/threads/active", special: "list_active_guild_threads"}, true
	case "get_guild_member":
		return discordRoute{method: http.MethodGet, path: "/guilds/{guild_id}/members/{user_id}"}, true
	case "list_guild_members":
		return discordRoute{method: http.MethodGet, path: "/guilds/{guild_id}/members", query: []string{"limit", "after"}, wrap: "members"}, true
	case "search_guild_members":
		return discordRoute{method: http.MethodGet, path: "/guilds/{guild_id}/members/search", query: []string{"query", "limit"}, wrap: "members"}, true
	case "add_guild_member":
		return discordRoute{
			method: http.MethodPut, path: "/guilds/{guild_id}/members/{user_id}",
			body: []string{"access_token", "nick", "roles", "mute", "deaf"}, special: "add_guild_member",
		}, true
	case "modify_guild_member":
		return discordRoute{
			method: http.MethodPatch, path: "/guilds/{guild_id}/members/{user_id}", audit: true, wrap: "member",
			body:     []string{"nick", "roles", "mute", "deaf", "channel_id", "communication_disabled_until", "flags"},
			nullable: []string{"nick", "roles", "mute", "deaf", "channel_id", "communication_disabled_until", "flags"},
		}, true
	case "modify_current_member":
		return discordRoute{
			method: http.MethodPatch, path: "/guilds/{guild_id}/members/@me", audit: true,
			body: []string{"nick", "avatar", "banner", "bio"}, nullable: []string{"nick", "avatar", "banner", "bio"},
		}, true
	case "add_guild_member_role":
		return discordRoute{method: http.MethodPut, path: "/guilds/{guild_id}/members/{user_id}/roles/{role_id}", audit: true, success: true}, true
	case "remove_guild_member_role":
		return discordRoute{method: http.MethodDelete, path: "/guilds/{guild_id}/members/{user_id}/roles/{role_id}", audit: true, success: true}, true
	case "remove_guild_member":
		return discordRoute{method: http.MethodDelete, path: "/guilds/{guild_id}/members/{user_id}", audit: true, success: true}, true
	case "list_guild_bans":
		return discordRoute{method: http.MethodGet, path: "/guilds/{guild_id}/bans", query: []string{"limit", "before", "after"}, wrap: "bans"}, true
	case "get_guild_ban":
		return discordRoute{method: http.MethodGet, path: "/guilds/{guild_id}/bans/{user_id}"}, true
	case "create_guild_ban":
		return discordRoute{method: http.MethodPut, path: "/guilds/{guild_id}/bans/{user_id}", audit: true, success: true, body: []string{"delete_message_seconds"}}, true
	case "remove_guild_ban":
		return discordRoute{method: http.MethodDelete, path: "/guilds/{guild_id}/bans/{user_id}", audit: true, success: true}, true
	case "bulk_guild_ban":
		return discordRoute{method: http.MethodPost, path: "/guilds/{guild_id}/bulk-ban", audit: true, body: []string{"user_ids", "delete_message_seconds"}, special: "bulk_guild_ban"}, true
	case "list_guild_roles":
		return discordRoute{method: http.MethodGet, path: "/guilds/{guild_id}/roles", wrap: "roles"}, true
	case "get_guild_role":
		return discordRoute{method: http.MethodGet, path: "/guilds/{guild_id}/roles/{role_id}"}, true
	case "get_guild_role_member_counts":
		return discordRoute{method: http.MethodGet, path: "/guilds/{guild_id}/roles/member-counts", special: "get_guild_role_member_counts"}, true
	case "create_guild_role":
		return discordRoute{method: http.MethodPost, path: "/guilds/{guild_id}/roles", audit: true, body: discordRoleFields(), nullable: []string{"icon", "unicode_emoji"}}, true
	case "modify_guild_role_positions":
		return discordRoute{method: http.MethodPatch, path: "/guilds/{guild_id}/roles", audit: true, wrap: "roles", special: "role_positions"}, true
	case "modify_guild_role":
		return discordRoute{method: http.MethodPatch, path: "/guilds/{guild_id}/roles/{role_id}", audit: true, body: discordRoleFields(), nullable: []string{"icon", "unicode_emoji"}}, true
	case "delete_guild_role":
		return discordRoute{method: http.MethodDelete, path: "/guilds/{guild_id}/roles/{role_id}", audit: true, success: true}, true
	case "get_guild_prune_count":
		return discordRoute{method: http.MethodGet, path: "/guilds/{guild_id}/prune", query: []string{"days", "include_roles"}}, true
	case "begin_guild_prune":
		return discordRoute{method: http.MethodPost, path: "/guilds/{guild_id}/prune", audit: true, body: []string{"days", "compute_prune_count", "include_roles"}}, true
	case "list_guild_voice_regions":
		return discordRoute{method: http.MethodGet, path: "/guilds/{guild_id}/regions", wrap: "regions"}, true
	case "list_guild_invites":
		return discordRoute{method: http.MethodGet, path: "/guilds/{guild_id}/invites", wrap: "invites"}, true
	case "list_guild_integrations":
		return discordRoute{method: http.MethodGet, path: "/guilds/{guild_id}/integrations", wrap: "integrations"}, true
	case "delete_guild_integration":
		return discordRoute{method: http.MethodDelete, path: "/guilds/{guild_id}/integrations/{integration_id}", audit: true, success: true}, true
	case "get_guild_widget_settings":
		return discordRoute{method: http.MethodGet, path: "/guilds/{guild_id}/widget"}, true
	case "modify_guild_widget":
		return discordRoute{method: http.MethodPatch, path: "/guilds/{guild_id}/widget", audit: true, body: []string{"enabled", "channel_id"}, nullable: []string{"channel_id"}}, true
	case "get_guild_widget":
		return discordRoute{method: http.MethodGet, path: "/guilds/{guild_id}/widget.json"}, true
	case "get_guild_vanity_url":
		return discordRoute{method: http.MethodGet, path: "/guilds/{guild_id}/vanity-url"}, true
	case "get_guild_widget_png":
		return discordRoute{method: http.MethodGet, path: "/guilds/{guild_id}/widget.png", query: []string{"style"}, public: true, special: "widget_png"}, true
	case "get_guild_welcome_screen":
		return discordRoute{method: http.MethodGet, path: "/guilds/{guild_id}/welcome-screen"}, true
	case "modify_guild_welcome_screen":
		return discordRoute{method: http.MethodPatch, path: "/guilds/{guild_id}/welcome-screen", audit: true, body: []string{"enabled", "welcome_channels", "description"}, nullable: []string{"enabled", "welcome_channels", "description"}}, true
	case "get_guild_onboarding":
		return discordRoute{method: http.MethodGet, path: "/guilds/{guild_id}/onboarding"}, true
	case "modify_guild_onboarding":
		return discordRoute{method: http.MethodPut, path: "/guilds/{guild_id}/onboarding", audit: true, body: []string{"prompts", "default_channel_ids", "enabled", "mode"}}, true
	case "modify_guild_incident_actions":
		return discordRoute{method: http.MethodPut, path: "/guilds/{guild_id}/incident-actions", body: []string{"invites_disabled_until", "dms_disabled_until"}, nullable: []string{"invites_disabled_until", "dms_disabled_until"}}, true
	default:
		return discordRoute{}, false
	}
}

func discordRoleFields() []string {
	return []string{"name", "permissions", "color", "colors", "hoist", "icon", "unicode_emoji", "mentionable"}
}

func NewDiscordbotProxy() *providers.PinnedProxy {
	return providers.NewPinnedProxy("Discord Bot", discordbotBaseURL, func(apiKey string) (string, string) {
		return "Authorization", "Bot " + apiKey
	})
}
