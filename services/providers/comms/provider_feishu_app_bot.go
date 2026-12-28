package comms

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/url"
	"strings"

	"app/services/contract"
	"app/services/providers"
)

const (
	feishuAppBotOrigin = "https://open.feishu.cn/open-apis"
	feishuAppBotLabel  = "Feishu App Bot"
)

type feishuAppBotExecutor struct {
	client *http.Client
	origin string
}

func NewFeishuAppBotExecutor() *feishuAppBotExecutor {
	return &feishuAppBotExecutor{client: http.DefaultClient, origin: feishuAppBotOrigin}
}

type feishuAppBotCredential struct {
	appID     string
	appSecret string
}

func readFeishuAppBotCredential(credentials string) (feishuAppBotCredential, error) {
	values := map[string]string{}
	if strings.TrimSpace(credentials) != "" {
		var raw map[string]any
		if err := json.Unmarshal([]byte(credentials), &raw); err != nil {
			return feishuAppBotCredential{}, contract.Errorf(contract.ErrCredentialInvalid, "Feishu App Bot Connection credential must be a JSON object.")
		}
		for key, value := range raw {
			if text, ok := value.(string); ok {
				values[key] = strings.TrimSpace(text)
			}
		}
	}
	cred := feishuAppBotCredential{appID: values["appId"], appSecret: values["appSecret"]}
	if cred.appID == "" || cred.appSecret == "" {
		return feishuAppBotCredential{}, contract.Errorf(contract.ErrCredentialInvalid, "Feishu App Bot Connection credential needs appId and appSecret.")
	}
	return cred, nil
}

func (e *feishuAppBotExecutor) Execute(ctx context.Context, req contract.ExecuteRequest) (any, error) {
	cred, err := readFeishuAppBotCredential(req.Credentials)
	if err != nil {
		return nil, err
	}
	input := req.Input
	if input == nil {
		input = map[string]any{}
	}
	method, path, query, body, err := feishuAppBotRoute(req.ActionID, input)
	if err != nil {
		return nil, err
	}
	if req.ActionID == "feishu_app_bot.get_app_info" {
		path = "/application/v6/applications/" + url.PathEscape(cred.appID)
		query = url.Values{"lang": {"zh_cn"}}
	}
	secrets := []string{cred.appSecret}

	raw, status, err := providers.DoProviderCall(ctx, e.client, providers.ProviderCall{
		Method:  http.MethodPost,
		URL:     e.origin + "/auth/v3/tenant_access_token/internal",
		Headers: map[string]string{"accept": "application/json", "content-type": "application/json; charset=utf-8", "user-agent": providers.ProviderUserAgent},
		Body:    map[string]any{"app_id": cred.appID, "app_secret": cred.appSecret},
	})
	if err != nil {
		return nil, providers.ProviderRedactAll(err, secrets...)
	}
	var token struct {
		Code              int    `json:"code"`
		Msg               string `json:"msg"`
		TenantAccessToken string `json:"tenant_access_token"`
	}
	if err := json.Unmarshal(raw, &token); err != nil || token.TenantAccessToken == "" {
		detail := providers.ProviderJSONErrorMessage(raw, "msg", "message")
		if detail == "" {
			detail = fmt.Sprintf("%s token request failed with HTTP %d", feishuAppBotLabel, status)
		}
		return nil, providers.ProviderRedactAll(providers.ProviderStatusError(status, detail), secrets...)
	}
	secrets = append(secrets, token.TenantAccessToken)

	headers := map[string]string{
		"accept":        "application/json",
		"authorization": "Bearer " + token.TenantAccessToken,
		"content-type":  "application/json; charset=utf-8",
		"user-agent":    providers.ProviderUserAgent,
	}
	target := e.origin + path
	if len(query) > 0 {
		target += "?" + query.Encode()
	}
	raw, status, err = providers.DoProviderCall(ctx, e.client, providers.ProviderCall{
		Method: method, URL: target, Headers: headers, Body: body,
	})
	if err != nil {
		return nil, providers.ProviderRedactAll(err, secrets...)
	}
	var envelope map[string]any
	if err := json.Unmarshal(raw, &envelope); err != nil {
		return nil, providers.ProviderRedactAll(contract.Errorf(contract.ErrProviderRequest, "Feishu App Bot returned an invalid JSON response."), secrets...)
	}
	if code, ok := providers.ProviderInteger(envelope["code"]); ok && code != 0 {
		detail := providers.ProviderJSONErrorMessage(raw, "msg", "message")
		if detail == "" {
			detail = fmt.Sprintf("%s request failed with code %d", feishuAppBotLabel, code)
		}
		return nil, providers.ProviderRedactAll(providers.ProviderStatusError(status, detail), secrets...)
	}
	if status < 200 || status >= 300 {
		detail := providers.ProviderJSONErrorMessage(raw, "msg", "message")
		if detail == "" {
			detail = fmt.Sprintf("%s request failed with HTTP %d", feishuAppBotLabel, status)
		}
		return nil, providers.ProviderRedactAll(providers.ProviderStatusError(status, detail), secrets...)
	}
	return map[string]any{"data": envelope["data"]}, nil
}

type feishuAppBotRouteSpec struct {
	method string
	path   string
	body   bool
	query  map[string]string
}

var feishuAppBotRoutes = map[string]feishuAppBotRouteSpec{
	"get_app_info":           {http.MethodGet, "/application/v6/apps/self", false, nil},
	"get_app_permissions":    {http.MethodGet, "/application/v6/apps/self/scopes", false, nil},
	"create_chat":            {http.MethodPost, "/im/v1/chats", true, nil},
	"get_chat":               {http.MethodGet, "/im/v1/chats/{chatId}", false, nil},
	"list_chats":             {http.MethodGet, "/im/v1/chats", false, map[string]string{"page_size": "pageSize", "page_token": "pageToken", "user_id_type": "userIdType", "sort_type": "sortType"}},
	"add_chat_members":       {http.MethodPost, "/im/v1/chats/{chatId}/members", true, map[string]string{"member_id_type": "memberIdType"}},
	"remove_chat_members":    {http.MethodDelete, "/im/v1/chats/{chatId}/members", true, map[string]string{"member_id_type": "memberIdType"}},
	"list_chat_members":      {http.MethodGet, "/im/v1/chats/{chatId}/members", false, map[string]string{"page_size": "pageSize", "page_token": "pageToken", "member_id_type": "memberIdType"}},
	"batch_get_messages":     {http.MethodPost, "/im/v1/messages/mget", true, nil},
	"get_message":            {http.MethodGet, "/im/v1/messages/{messageId}", false, map[string]string{"user_id_type": "userIdType"}},
	"get_message_read_users": {http.MethodGet, "/im/v1/messages/{messageId}/read_users", false, nil},
	"add_message_reaction":   {http.MethodPost, "/im/v1/messages/{messageId}/reactions", true, nil},
	"create_document":        {http.MethodPost, "/docx/v1/documents", true, nil},
	"fetch_document":         {http.MethodGet, "/docx/v1/documents/{documentId}/raw_content", false, map[string]string{"format": "format", "lang": "lang", "revision_id": "revisionId"}},
	"create_drive_folder":    {http.MethodPost, "/drive/v1/files/create_folder", true, nil},
	"add_drive_permission":   {http.MethodPost, "/drive/v1/permissions/{token}/members", true, map[string]string{"type": "resourceType"}},
	"create_base":            {http.MethodPost, "/bitable/v1/apps", true, nil},
	"create_task":            {http.MethodPost, "/task/v2/tasks", true, nil},
	"get_task":               {http.MethodGet, "/task/v2/tasks/{taskGuid}", false, nil},
	"complete_task":          {http.MethodPatch, "/task/v2/tasks/{taskGuid}/complete", true, nil},
	"add_task_comment":       {http.MethodPost, "/task/v2/comments", true, nil},
	"create_tasklist":        {http.MethodPost, "/task/v2/tasklists", true, nil},
	"create_calendar_event":  {http.MethodPost, "/calendar/v4/calendars/{calendarId}/events", true, nil},
	"get_calendar_event":     {http.MethodGet, "/calendar/v4/calendars/{calendarId}/events/{eventId}", false, nil},
	"get_wiki_space":         {http.MethodGet, "/wiki/v2/spaces/{spaceId}", false, nil},
	"create_wiki_node":       {http.MethodPost, "/wiki/v2/spaces/nodes", true, nil},
	"upload_image":           {http.MethodPost, "/im/v1/images", true, nil},
}

func feishuAppBotRoute(actionID string, input map[string]any) (string, string, url.Values, any, error) {
	name := strings.TrimPrefix(actionID, "feishu_app_bot.")
	spec, ok := feishuAppBotRoutes[name]
	if !ok {
		return "", "", nil, nil, contract.Errorf(contract.ErrActionNotFound, "Action %s is not supported.", actionID)
	}
	path := spec.path
	for _, field := range []string{"chatId", "messageId", "documentId", "token", "taskGuid", "calendarId", "eventId", "spaceId"} {
		placeholder := "{" + field + "}"
		if strings.Contains(path, placeholder) {
			value, err := providers.ProviderInputString(input, field)
			if err != nil {
				return "", "", nil, nil, err
			}
			path = strings.ReplaceAll(path, placeholder, url.PathEscape(value))
		}
	}
	query := url.Values{}
	for queryKey, inputKey := range spec.query {
		if value := providers.ProviderOptionalString(input, inputKey); value != "" {
			query.Set(queryKey, value)
		} else if value, ok, err := providers.ProviderOptionalInt(input, inputKey); err == nil && ok {
			query.Set(queryKey, fmt.Sprintf("%d", value))
		}
	}
	var body any
	if spec.body {
		payload := make(map[string]any, len(input))
		for key, value := range input {
			if value == nil {
				continue
			}
			if _, isQuery := spec.query[key]; isQuery {
				continue
			}
			payload[key] = value
		}
		body = payload
	}
	return spec.method, path, query, body, nil
}
