package comms

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"net/http"
	"net/url"
	"strings"
	"time"

	"app/services/contract"
	"app/services/providers"
)

const (
	wecomBotAPIURL     = "https://qyapi.weixin.qq.com"
	wecomBotConfigPath = "/cgi-bin/aibot/cli/get_mcp_config"
	wecomBotWebhook    = "/cgi-bin/webhook/send"
)

var wecomBotCategories = []string{"contact", "doc", "meeting", "msg", "schedule", "todo"}

var wecomBotWebhookActions = map[string]bool{
	"wecom_bot.send_text_message":        true,
	"wecom_bot.send_markdown_message":    true,
	"wecom_bot.send_markdown_v2_message": true,
	"wecom_bot.send_image_message":       true,
	"wecom_bot.send_news_message":        true,
}

var wecomBotSmartActions = map[string]bool{
	"wecom_bot.add_schedule_attendees":     true,
	"wecom_bot.call_tool":                  true,
	"wecom_bot.cancel_meeting":             true,
	"wecom_bot.cancel_schedule":            true,
	"wecom_bot.change_todo_user_status":    true,
	"wecom_bot.check_availability":         true,
	"wecom_bot.create_doc":                 true,
	"wecom_bot.create_meeting":             true,
	"wecom_bot.create_schedule":            true,
	"wecom_bot.create_todo":                true,
	"wecom_bot.del_schedule_attendees":     true,
	"wecom_bot.delete_todo":                true,
	"wecom_bot.download_message_media":     true,
	"wecom_bot.edit_doc_content":           true,
	"wecom_bot.get_doc_content":            true,
	"wecom_bot.get_meeting_info":           true,
	"wecom_bot.get_message":                true,
	"wecom_bot.get_msg_chat_list":          true,
	"wecom_bot.get_schedule_detail":        true,
	"wecom_bot.get_schedule_list_by_range": true,
	"wecom_bot.get_todo_detail":            true,
	"wecom_bot.get_todo_list":              true,
	"wecom_bot.get_userlist":               true,
	"wecom_bot.list_tools":                 true,
	"wecom_bot.list_user_meetings":         true,
	"wecom_bot.search_todo_userid":         true,
	"wecom_bot.send_message":               true,
	"wecom_bot.set_invite_meeting_members": true,
	"wecom_bot.sheet_add_sub":              true,
	"wecom_bot.sheet_append_data":          true,
	"wecom_bot.sheet_delete_sub":           true,
	"wecom_bot.sheet_get_info":             true,
	"wecom_bot.sheet_update_range_data":    true,
	"wecom_bot.smartpage_create":           true,
	"wecom_bot.smartpage_export":           true,
	"wecom_bot.smartsheet_add_fields":      true,
	"wecom_bot.smartsheet_add_records":     true,
	"wecom_bot.smartsheet_add_sheet":       true,
	"wecom_bot.smartsheet_delete_fields":   true,
	"wecom_bot.smartsheet_delete_records":  true,
	"wecom_bot.smartsheet_delete_sheet":    true,
	"wecom_bot.smartsheet_get_fields":      true,
	"wecom_bot.smartsheet_get_records":     true,
	"wecom_bot.smartsheet_get_sheet":       true,
	"wecom_bot.smartsheet_update_fields":   true,
	"wecom_bot.smartsheet_update_records":  true,
	"wecom_bot.smartsheet_update_sheet":    true,
	"wecom_bot.update_schedule":            true,
	"wecom_bot.update_todo":                true,
}

type wecomBotCredential struct {
	BotID  string `json:"botId"`
	Secret string `json:"secret"`
}

type wecomToolCall struct {
	Category  string
	ToolName  string
	Arguments map[string]any
}

var wecomBotDirectCalls = map[string]wecomToolCall{
	"wecom_bot.get_userlist":            {Category: "contact", ToolName: "get_userlist"},
	"wecom_bot.get_msg_chat_list":       {Category: "msg", ToolName: "get_msg_chat_list", Arguments: map[string]any{"begin_time": "beginTime", "end_time": "endTime", "cursor": "cursor"}},
	"wecom_bot.get_message":             {Category: "msg", ToolName: "get_message", Arguments: map[string]any{"chat_type": "chatType", "chatid": "chatId", "begin_time": "beginTime", "end_time": "endTime", "cursor": "cursor"}},
	"wecom_bot.search_todo_userid":      {Category: "todo", ToolName: "search_todo_userid", Arguments: map[string]any{"keyword": "keyword"}},
	"wecom_bot.change_todo_user_status": {Category: "todo", ToolName: "change_todo_user_status", Arguments: map[string]any{"todo_id": "todoId", "follower_id": "userId", "user_status": "userStatus"}},
	"wecom_bot.get_todo_list": {Category: "todo", ToolName: "get_todo_list", Arguments: map[string]any{
		"follower_id": "userId", "create_begin_time": "createBeginTime", "create_end_time": "createEndTime",
		"remind_begin_time": "remindBeginTime", "remind_end_time": "remindEndTime",
		"deadline_begin_time": "deadlineBeginTime", "deadline_end_time": "deadlineEndTime",
		"todo_status": "todoStatus", "limit": "limit", "cursor": "cursor",
	}},
	"wecom_bot.get_todo_detail":            {Category: "todo", ToolName: "get_todo_detail", Arguments: map[string]any{"todo_id_list": "todoIds"}},
	"wecom_bot.delete_todo":                {Category: "todo", ToolName: "delete_todo", Arguments: map[string]any{"todo_id": "todoId"}},
	"wecom_bot.list_user_meetings":         {Category: "meeting", ToolName: "list_user_meetings", Arguments: map[string]any{"begin_datetime": "beginTime", "end_datetime": "endTime", "cursor": "cursor", "limit": "limit"}},
	"wecom_bot.get_meeting_info":           {Category: "meeting", ToolName: "get_meeting_info", Arguments: map[string]any{"meetingid": "meetingId", "meeting_code": "meetingCode", "sub_meetingid": "subMeetingId"}},
	"wecom_bot.cancel_meeting":             {Category: "meeting", ToolName: "cancel_meeting", Arguments: map[string]any{"meetingid": "meetingId"}},
	"wecom_bot.get_schedule_list_by_range": {Category: "schedule", ToolName: "get_schedule_list_by_range", Arguments: map[string]any{"start_time": "startTime", "end_time": "endTime"}},
	"wecom_bot.get_schedule_detail":        {Category: "schedule", ToolName: "get_schedule_detail", Arguments: map[string]any{"schedule_id_list": "scheduleIds"}},
	"wecom_bot.cancel_schedule":            {Category: "schedule", ToolName: "cancel_schedule", Arguments: map[string]any{"schedule_id": "scheduleId"}},
	"wecom_bot.check_availability":         {Category: "schedule", ToolName: "check_availability", Arguments: map[string]any{"check_user_list": "userIds", "start_time": "startTime", "end_time": "endTime"}},
}

type wecomBotExecutor struct {
	client             *http.Client
	baseURL            string
	endpoints          map[string]string
	endpointsSet       bool
	allowTestEndpoints bool
}

func NewWeComBotExecutor() *wecomBotExecutor {
	return &wecomBotExecutor{client: http.DefaultClient}
}

func (e *wecomBotExecutor) Execute(ctx context.Context, req contract.ExecuteRequest) (any, error) {
	client := e.client
	if client == nil {
		client = http.DefaultClient
	}
	base := e.baseURL
	if base == "" {
		base = wecomBotAPIURL
	}
	if wecomBotWebhookActions[req.ActionID] {
		return e.executeWebhook(ctx, client, base, req)
	}
	if !wecomBotSmartActions[req.ActionID] {
		return nil, contract.Errorf(contract.ErrActionNotFound, "Action %s is not supported.", req.ActionID)
	}
	return e.executeSmartBot(ctx, client, base, req)
}

func (e *wecomBotExecutor) executeWebhook(ctx context.Context, client *http.Client, base string, req contract.ExecuteRequest) (any, error) {
	key := strings.TrimSpace(req.Credentials)
	var jsonCredential struct {
		APIKey string `json:"apiKey"`
	}
	if json.Unmarshal([]byte(key), &jsonCredential) == nil && jsonCredential.APIKey != "" {
		key = strings.TrimSpace(jsonCredential.APIKey)
	}
	if key == "" {
		return nil, contract.Errorf(contract.ErrCredentialInvalid, "The WeCom Bot webhook key is required.")
	}
	if parsed, parseErr := url.Parse(key); parseErr == nil && parsed.Scheme != "" && parsed.Host != "" {
		key = parsed.Query().Get("key")
	}
	if key == "" {
		return nil, contract.Errorf(contract.ErrCredentialInvalid, "The WeCom Bot webhook key is required.")
	}
	payload, err := wecomBotWebhookPayload(req.ActionID, req.Input)
	if err != nil {
		return nil, err
	}
	raw, status, err := providers.DoProviderCall(ctx, client, providers.ProviderCall{
		Method: http.MethodPost, URL: base + wecomBotWebhook + "?key=" + providers.JSEncode(key), Body: payload,
	})
	if err != nil {
		return nil, providers.ProviderRedactError(err, key)
	}
	return wecomBotResolveEnvelope(raw, status, key)
}

func wecomBotWebhookPayload(action string, input map[string]any) (any, error) {
	compact := providers.ProviderCompactMap
	switch action {
	case "wecom_bot.send_text_message":
		content, err := providers.ProviderInputString(input, "content")
		if err != nil {
			return nil, err
		}
		if len([]byte(content)) > 2048 {
			return nil, contract.Errorf(contract.ErrInvalidInput, "content must be at most 2048 UTF-8 bytes.")
		}
		text := compact(map[string]any{"content": content})
		if v := providers.ProviderNullableArray(input["mentionedList"]); v != nil {
			text["mentioned_list"] = v
		}
		if v := providers.ProviderNullableArray(input["mentionedMobileList"]); v != nil {
			text["mentioned_mobile_list"] = v
		}
		return map[string]any{"msgtype": "text", "text": text}, nil
	case "wecom_bot.send_markdown_message", "wecom_bot.send_markdown_v2_message":
		content, err := providers.ProviderInputString(input, "content")
		if err != nil {
			return nil, err
		}
		if len([]byte(content)) > 4096 {
			return nil, contract.Errorf(contract.ErrInvalidInput, "content must be at most 4096 UTF-8 bytes.")
		}
		kind := "markdown"
		if action == "wecom_bot.send_markdown_v2_message" {
			kind = "markdown_v2"
		}
		return map[string]any{"msgtype": kind, kind: map[string]any{"content": content}}, nil
	case "wecom_bot.send_image_message":
		base64Value, err := providers.ProviderInputString(input, "base64")
		if err != nil {
			return nil, err
		}
		md5Value, err := providers.ProviderInputString(input, "md5")
		if err != nil {
			return nil, err
		}
		return map[string]any{"msgtype": "image", "image": map[string]any{"base64": base64Value, "md5": md5Value}}, nil
	case "wecom_bot.send_news_message":
		articles, ok := input["articles"].([]any)
		if !ok {
			return nil, contract.Errorf(contract.ErrInvalidInput, "articles must be an array of objects.")
		}
		return map[string]any{"msgtype": "news", "news": map[string]any{"articles": articles}}, nil
	}
	return nil, contract.Errorf(contract.ErrActionNotFound, "Action %s is not supported.", action)
}

func (e *wecomBotExecutor) executeSmartBot(ctx context.Context, client *http.Client, base string, req contract.ExecuteRequest) (any, error) {
	credential, err := wecomBotReadCredential(req.Credentials)
	if err != nil {
		return nil, err
	}
	if req.ActionID == "wecom_bot.list_tools" {
		return e.listTools(ctx, client, base, credential, providers.ProviderOptionalString(req.Input, "category"))
	}
	call, err := wecomBotBuildToolCall(req.ActionID, req.Input)
	if err != nil {
		return nil, err
	}
	endpoints, err := e.mcpEndpoints(ctx, client, base, credential, false)
	if err != nil {
		return nil, err
	}
	endpoint := endpoints[call.Category]
	if endpoint == "" {
		return nil, contract.Errorf(contract.ErrInvalidInput, "WeCom bot has no MCP endpoint for category %s.", call.Category)
	}
	result, status, err := wecomBotCallTool(ctx, client, endpoint, call, credential)
	if err != nil {
		return nil, err
	}
	if status == http.StatusConflict || status == http.StatusGone {
		endpoints, err = e.mcpEndpoints(ctx, client, base, credential, true)
		if err != nil {
			return nil, err
		}
		endpoint = endpoints[call.Category]
		if endpoint == "" {
			return nil, contract.Errorf(contract.ErrInvalidInput, "WeCom bot has no MCP endpoint for category %s.", call.Category)
		}
		result, status, err = wecomBotCallTool(ctx, client, endpoint, call, credential)
		if err != nil {
			return nil, err
		}
	}
	return result, nil
}

func wecomBotReadCredential(raw string) (wecomBotCredential, error) {
	var credential wecomBotCredential
	if strings.TrimSpace(raw) == "" {
		return credential, contract.Errorf(contract.ErrCredentialInvalid, "The WeCom Bot Connection credential is required.")
	}
	if err := json.Unmarshal([]byte(raw), &credential); err != nil {
		return credential, contract.Errorf(contract.ErrCredentialInvalid, "The WeCom Bot Connection credential must be a JSON object.")
	}
	credential.BotID = strings.TrimSpace(credential.BotID)
	credential.Secret = strings.TrimSpace(credential.Secret)
	if credential.BotID == "" || credential.Secret == "" {
		return credential, contract.Errorf(contract.ErrCredentialInvalid, "botId and secret are required.")
	}
	return credential, nil
}

func (e *wecomBotExecutor) mcpEndpoints(ctx context.Context, client *http.Client, base string, credential wecomBotCredential, forceRefresh bool) (map[string]string, error) {
	if e.endpointsSet && !forceRefresh {
		return e.endpoints, nil
	}
	now := time.Now().Unix()
	var nonceBytes [16]byte
	_, _ = rand.Read(nonceBytes[:])
	nonce := "mcp_" + hex.EncodeToString(nonceBytes[:])
	sum := sha256.Sum256([]byte(credential.Secret + credential.BotID + fmt.Sprint(now) + nonce))
	body := map[string]any{
		"bot_id": credential.BotID, "time": now, "nonce": nonce,
		"signature": hex.EncodeToString(sum[:]), "bind_source": 1, "cli_version": providers.ProviderUserAgent,
	}
	raw, status, err := providers.DoProviderCall(ctx, client, providers.ProviderCall{
		Method: http.MethodPost, URL: base + wecomBotConfigPath, Body: body,
	})
	if err != nil {
		return nil, providers.ProviderRedactError(err, credential.Secret)
	}
	payload, err := wecomBotResolveEnvelope(raw, status, credential.Secret)
	if err != nil {
		return nil, err
	}
	object, _ := payload.(map[string]any)
	endpoints := map[string]string{}
	items, _ := object["list"].([]any)
	for _, item := range items {
		record, ok := item.(map[string]any)
		if !ok {
			continue
		}
		category, _ := record["biz_type"].(string)
		endpoint, _ := record["url"].(string)
		parsed, parseErr := url.Parse(endpoint)
		validScheme := parsed.Scheme == "https" || (e.allowTestEndpoints && parsed.Scheme == "http")
		if parseErr != nil || !validScheme || !wecomBotHasCategory(category) {
			continue
		}
		endpoints[category] = parsed.String()
	}
	if len(endpoints) == 0 {
		return nil, contract.Errorf(contract.ErrProviderRequest, "WeCom returned no MCP business categories for this bot.")
	}
	e.endpoints = endpoints
	e.endpointsSet = true
	return endpoints, nil
}

func wecomBotHasCategory(category string) bool {
	for _, item := range wecomBotCategories {
		if item == category {
			return true
		}
	}
	return false
}

func (e *wecomBotExecutor) listTools(ctx context.Context, client *http.Client, base string, credential wecomBotCredential, requested string) (any, error) {
	endpoints, err := e.mcpEndpoints(ctx, client, base, credential, false)
	if err != nil {
		return nil, err
	}
	categories := wecomBotCategories
	if requested != "" {
		if !wecomBotHasCategory(requested) {
			return nil, contract.Errorf(contract.ErrInvalidInput, "category must be one of %s.", strings.Join(wecomBotCategories, ", "))
		}
		categories = []string{requested}
	}
	result := make([]any, 0, len(categories))
	for _, category := range categories {
		endpoint := endpoints[category]
		if endpoint == "" {
			if requested != "" {
				return nil, contract.Errorf(contract.ErrInvalidInput, "WeCom bot has no MCP endpoint for category %s.", category)
			}
			continue
		}
		payload, status, err := wecomBotMCPRequest(ctx, client, endpoint, "tools/list", nil, credential)
		if err != nil {
			return nil, err
		}
		if status >= 400 {
			return nil, providers.ProviderStatusError(status, providers.ProviderExtractErrorMessage(payload))
		}
		object, _ := providers.ProviderJSONValue(payload)
		record, _ := object.(map[string]any)
		rpcResult, _ := record["result"].(map[string]any)
		tools, _ := rpcResult["tools"].([]any)
		summaries := make([]any, 0, len(tools))
		for _, tool := range tools {
			item, ok := tool.(map[string]any)
			if !ok {
				continue
			}
			name, _ := item["name"].(string)
			if name == "" {
				continue
			}
			description, _ := item["description"].(string)
			schema, _ := item["inputSchema"].(map[string]any)
			if schema == nil {
				schema = map[string]any{}
			}
			summaries = append(summaries, map[string]any{"name": name, "description": description, "inputSchema": schema})
		}
		result = append(result, map[string]any{"category": category, "tools": summaries})
	}
	return map[string]any{"categories": result}, nil
}

func wecomBotCallTool(ctx context.Context, client *http.Client, endpoint string, call wecomToolCall, credential wecomBotCredential) (any, int, error) {
	params := map[string]any{"name": call.ToolName, "arguments": providers.ProviderCompactMap(call.Arguments)}
	raw, status, err := wecomBotMCPRequest(ctx, client, endpoint, "tools/call", params, credential)
	if err != nil {
		return nil, status, err
	}
	if status >= 400 {
		message := providers.ProviderExtractErrorMessage(raw)
		if message == "" {
			message = http.StatusText(status)
		}
		if status == http.StatusUnauthorized || status == http.StatusForbidden {
			return nil, status, contract.Errorf(contract.ErrInvalidInput, "%s", message)
		}
		return nil, status, providers.ProviderRedactError(providers.ProviderStatusError(status, message), credential.Secret)
	}
	object, _ := providers.ProviderJSONValue(raw)
	record, _ := object.(map[string]any)
	if rpcError, ok := record["error"].(map[string]any); ok {
		code, _ := providers.ProviderInteger(rpcError["code"])
		if code != 0 {
			message, _ := rpcError["message"].(string)
			if message == "" {
				message = fmt.Sprintf("WeCom MCP JSON-RPC error %d", code)
			}
			if code == -32001 {
				return nil, status, contract.Errorf(contract.ErrInvalidInput, "%s", message)
			}
			return nil, status, providers.ProviderRedactError(contract.Errorf(contract.ErrProviderRequest, "%s", message), credential.Secret)
		}
	}
	rpcResult, _ := record["result"].(map[string]any)
	if isError, ok := rpcResult["isError"].(bool); ok && isError {
		message := wecomBotContentMessage(rpcResult["content"])
		if message == "" {
			message = fmt.Sprintf("WeCom %s failed", call.ToolName)
		}
		return nil, status, providers.ProviderRedactError(contract.Errorf(contract.ErrProviderRequest, "%s", message), credential.Secret)
	}
	if structured, ok := rpcResult["structuredContent"]; ok {
		out, err := wecomBotResolveEnvelope(mustJSON(structured), 200, credential.Secret)
		return out, status, err
	}
	text := wecomBotContentMessage(rpcResult["content"])
	if text == "" {
		return nil, status, providers.ProviderRedactError(contract.Errorf(contract.ErrProviderRequest, "WeCom %s returned no JSON text content.", call.ToolName), credential.Secret)
	}
	out, err := wecomBotResolveEnvelope([]byte(text), 200, credential.Secret)
	return out, status, err
}

func wecomBotMCPRequest(ctx context.Context, client *http.Client, endpoint, method string, params any, credential wecomBotCredential) ([]byte, int, error) {
	var idBytes [16]byte
	_, _ = rand.Read(idBytes[:])
	body := map[string]any{"jsonrpc": "2.0", "id": "mcp_rpc_" + hex.EncodeToString(idBytes[:]), "method": method, "params": params}
	encoded, _ := json.Marshal(body)
	raw, status, err := providers.DoProviderCall(ctx, client, providers.ProviderCall{
		Method: http.MethodPost, URL: endpoint, RawBody: string(encoded),
		Headers: map[string]string{"accept": "application/json"},
	})
	if err != nil {
		return nil, 0, providers.ProviderRedactError(err, credential.Secret)
	}
	return raw, status, nil
}

func wecomBotResolveEnvelope(raw []byte, status int, secret string) (any, error) {
	value, _ := providers.ProviderJSONValue(raw)
	object, _ := value.(map[string]any)
	if object == nil {
		return nil, providers.ProviderRedactError(contract.Errorf(contract.ErrProviderRequest, "WeCom returned an invalid JSON response."), secret)
	}
	code, hasCode := providers.ProviderInteger(object["errcode"])
	if status >= 400 || (hasCode && code != 0) {
		errmsg, _ := object["errmsg"].(string)
		message := errmsg
		if message == "" {
			message = providers.ProviderExtractErrorMessage(raw)
		}
		if message == "" {
			message = http.StatusText(status)
		}
		if hasCode {
			message = fmt.Sprintf("WeCom API error %d: %s", code, message)
		}
		return nil, providers.ProviderRedactError(contract.Errorf(contract.ErrInvalidInput, "%s", message), secret)
	}
	return object, nil
}

func wecomBotContentMessage(content any) string {
	items, ok := content.([]any)
	if !ok {
		return ""
	}
	for _, item := range items {
		record, ok := item.(map[string]any)
		if !ok {
			continue
		}
		if typ, _ := record["type"].(string); typ == "text" {
			if text, ok := record["text"].(string); ok {
				return text
			}
		}
	}
	return ""
}

func mustJSON(value any) []byte {
	encoded, _ := json.Marshal(value)
	return encoded
}

func wecomBotCompact(values map[string]any) map[string]any {
	return providers.ProviderCompactMap(values)
}

func wecomBotPick(input map[string]any, fields map[string]string) map[string]any {
	out := map[string]any{}
	for outKey, inKey := range fields {
		if value := input[inKey]; value != nil {
			out[outKey] = value
		}
	}
	return out
}

func wecomBotUserIDs(value any) any {
	items, ok := value.([]any)
	if !ok {
		return nil
	}
	out := make([]any, 0, len(items))
	for _, item := range items {
		if text, ok := item.(string); ok {
			out = append(out, map[string]any{"userid": text})
		}
	}
	return out
}

func wecomBotDocIdentifier(input map[string]any) map[string]any {
	return wecomBotCompact(map[string]any{"docid": input["docId"], "url": input["url"]})
}

func wecomBotBuildToolCall(action string, input map[string]any) (wecomToolCall, error) {
	name := strings.TrimPrefix(action, "wecom_bot.")
	if direct, ok := wecomBotDirectCalls[action]; ok {
		args := map[string]any{}
		for outKey, inKey := range direct.Arguments {
			field, ok := inKey.(string)
			if !ok {
				continue
			}
			if value := input[field]; value != nil {
				args[outKey] = value
			}
		}
		return wecomToolCall{Category: direct.Category, ToolName: direct.ToolName, Arguments: args}, nil
	}
	switch action {
	case "wecom_bot.send_message":
		content, err := providers.ProviderInputString(input, "content")
		if err != nil {
			return wecomToolCall{}, err
		}
		if len([]byte(content)) > 2048 {
			return wecomToolCall{}, contract.Errorf(contract.ErrInvalidInput, "content must be at most 2048 UTF-8 bytes.")
		}
		return wecomToolCall{Category: "msg", ToolName: "send_message", Arguments: wecomBotCompact(map[string]any{
			"chat_type": input["chatType"], "chatid": input["chatId"], "msgtype": "text",
			"text": map[string]any{"content": content},
		})}, nil
	case "wecom_bot.create_todo", "wecom_bot.update_todo":
		args := wecomBotPick(input, map[string]string{
			"todo_id": "todoId", "content": "content", "todo_status": "todoStatus",
			"end_time": "endTime", "remind_type_list": "reminderTypes",
		})
		if followers, ok := input["followers"].([]any); ok {
			list := make([]any, 0, len(followers))
			for _, item := range followers {
				record, ok := item.(map[string]any)
				if !ok {
					continue
				}
				entry := map[string]any{"follower_id": record["userId"]}
				if action == "wecom_bot.create_todo" {
					entry["follower_status"] = record["status"]
				}
				list = append(list, wecomBotCompact(entry))
			}
			args["follower_list"] = map[string]any{"followers": list}
		}
		if action == "wecom_bot.create_todo" {
			if reminders, ok := input["reminderTypes"].([]any); ok {
				for _, item := range reminders {
					if n, ok := providers.ProviderInteger(item); ok && n != 0 {
						if _, ok := input["endTime"].(string); !ok {
							return wecomToolCall{}, contract.Errorf(contract.ErrInvalidInput, "endTime is required when reminderTypes contains an active reminder.")
						}
					}
				}
			}
		}
		return wecomToolCall{Category: "todo", ToolName: name, Arguments: args}, nil
	case "wecom_bot.create_meeting":
		args := wecomBotPick(input, map[string]string{
			"title": "title", "meeting_start_datetime": "startTime", "meeting_duration": "durationSeconds",
			"description": "description", "location": "location", "settings": "settings",
		})
		if invitees := wecomBotUserIDs(input["inviteeUserIds"]); invitees != nil {
			args["invitees"] = map[string]any{"userid": invitees.([]any)}
		}
		return wecomToolCall{Category: "meeting", ToolName: name, Arguments: args}, nil
	case "wecom_bot.set_invite_meeting_members":
		args := map[string]any{}
		if id, err := providers.ProviderInputString(input, "meetingId"); err == nil {
			args["meetingid"] = id
		}
		if invitees := wecomBotUserIDs(input["inviteeUserIds"]); invitees != nil {
			args["invitees"] = invitees
		}
		return wecomToolCall{Category: "meeting", ToolName: name, Arguments: args}, nil
	case "wecom_bot.create_schedule", "wecom_bot.update_schedule":
		schedule := wecomBotSchedule(input)
		if action == "wecom_bot.update_schedule" {
			if id, err := providers.ProviderInputString(input, "scheduleId"); err == nil {
				schedule["schedule_id"] = id
			}
		}
		return wecomToolCall{Category: "schedule", ToolName: name, Arguments: map[string]any{"schedule": schedule}}, nil
	case "wecom_bot.add_schedule_attendees", "wecom_bot.del_schedule_attendees":
		args := wecomBotCompact(map[string]any{"schedule_id": input["scheduleId"], "attendees": wecomBotUserIDs(input["userIds"])})
		return wecomToolCall{Category: "schedule", ToolName: name, Arguments: args}, nil
	case "wecom_bot.create_doc":
		docType := 3
		switch providers.ProviderOptionalString(input, "documentType") {
		case "sheet":
			docType = 4
		case "smart_sheet":
			docType = 10
		}
		return wecomToolCall{Category: "doc", ToolName: name, Arguments: wecomBotCompact(map[string]any{
			"doc_type": docType, "doc_name": input["name"],
		})}, nil
	case "wecom_bot.edit_doc_content":
		args := wecomBotDocIdentifier(input)
		args["content"] = input["content"]
		args["content_type"] = 1
		return wecomToolCall{Category: "doc", ToolName: name, Arguments: args}, nil
	case "wecom_bot.sheet_get_info", "wecom_bot.smartsheet_get_sheet":
		return wecomToolCall{Category: "doc", ToolName: name, Arguments: wecomBotDocIdentifier(input)}, nil
	case "wecom_bot.sheet_update_range_data":
		rows, _ := input["rows"].([]any)
		mappedRows := make([]any, 0, len(rows))
		for _, row := range rows {
			record, _ := row.(map[string]any)
			cells, _ := record["values"].([]any)
			mappedCells := make([]any, 0, len(cells))
			for _, cell := range cells {
				cellRecord, _ := cell.(map[string]any)
				mappedCells = append(mappedCells, wecomBotCompact(wecomBotPick(cellRecord, map[string]string{
					"cell_value": "cellValue", "cell_format": "cellFormat", "data_type": "dataType",
				})))
			}
			mappedRows = append(mappedRows, map[string]any{"values": mappedCells})
		}
		return wecomToolCall{Category: "doc", ToolName: name, Arguments: map[string]any{
			"docid": input["docId"], "sheet_id": input["sheetId"],
			"grid_data": map[string]any{"start_row": input["startRow"], "start_column": input["startColumn"], "rows": mappedRows},
		}}, nil
	case "wecom_bot.sheet_append_data":
		cells, _ := input["values"].([]any)
		mapped := make([]any, 0, len(cells))
		for _, cell := range cells {
			record, _ := cell.(map[string]any)
			mapped = append(mapped, wecomBotCompact(wecomBotPick(record, map[string]string{
				"cell_value": "cellValue", "cell_format": "cellFormat", "data_type": "dataType",
			})))
		}
		return wecomToolCall{Category: "doc", ToolName: name, Arguments: map[string]any{
			"docid": input["docId"], "sheet_id": input["sheetId"], "row": map[string]any{"values": mapped},
		}}, nil
	case "wecom_bot.sheet_add_sub":
		return wecomToolCall{Category: "doc", ToolName: name, Arguments: wecomBotCompact(map[string]any{
			"docid": input["docId"], "index": input["index"],
			"sheet": wecomBotCompact(wecomBotPick(input, map[string]string{
				"title": "title", "row_count": "rowCount", "column_count": "columnCount",
			})),
		})}, nil
	case "wecom_bot.sheet_delete_sub":
		return wecomToolCall{Category: "doc", ToolName: name, Arguments: wecomBotPick(input, map[string]string{"docid": "docId", "sheet_id": "sheetId"})}, nil
	case "wecom_bot.smartsheet_add_sheet":
		args := wecomBotDocIdentifier(input)
		args["properties"] = map[string]any{"title": input["title"]}
		return wecomToolCall{Category: "doc", ToolName: name, Arguments: args}, nil
	case "wecom_bot.smartsheet_update_sheet":
		args := wecomBotDocIdentifier(input)
		args["properties"] = wecomBotCompact(map[string]any{"sheet_id": input["sheetId"], "title": input["title"]})
		return wecomToolCall{Category: "doc", ToolName: name, Arguments: args}, nil
	case "wecom_bot.smartsheet_delete_sheet", "wecom_bot.smartsheet_get_fields",
		"wecom_bot.smartsheet_delete_fields", "wecom_bot.smartsheet_get_records",
		"wecom_bot.smartsheet_add_records", "wecom_bot.smartsheet_update_records",
		"wecom_bot.smartsheet_delete_records":
		args := wecomBotDocIdentifier(input)
		if v := input["sheetId"]; v != nil {
			args["sheet_id"] = v
		}
		for outKey, inKey := range map[string]string{
			"field_ids": "fieldIds", "cursor": "cursor", "limit": "limit", "record_ids": "recordIds",
		} {
			if v := input[inKey]; v != nil {
				args[outKey] = v
			}
		}
		if action == "wecom_bot.smartsheet_update_records" {
			keyType := "CELL_VALUE_KEY_TYPE_FIELD_TITLE"
			if providers.ProviderOptionalString(input, "keyType") == "field_id" {
				keyType = "CELL_VALUE_KEY_TYPE_FIELD_ID"
			}
			args["key_type"] = keyType
		}
		if action == "wecom_bot.smartsheet_add_records" || action == "wecom_bot.smartsheet_update_records" {
			args["records"] = wecomBotMapRecords(input["records"], "recordId", "record_id")
		}
		return wecomToolCall{Category: "doc", ToolName: name, Arguments: args}, nil
	case "wecom_bot.smartsheet_add_fields", "wecom_bot.smartsheet_update_fields":
		args := wecomBotDocIdentifier(input)
		if v := input["sheetId"]; v != nil {
			args["sheet_id"] = v
		}
		items, _ := input["fields"].([]any)
		fields := make([]any, 0, len(items))
		for _, item := range items {
			record, ok := item.(map[string]any)
			if !ok {
				continue
			}
			out := wecomBotCompact(map[string]any{"field_id": record["fieldId"], "field_title": record["fieldTitle"], "field_type": record["fieldType"]})
			for k, v := range record {
				if k != "fieldId" && k != "fieldTitle" && k != "fieldType" {
					out[k] = v
				}
			}
			fields = append(fields, out)
		}
		args["fields"] = fields
		return wecomToolCall{Category: "doc", ToolName: name, Arguments: args}, nil
	case "wecom_bot.smartpage_create":
		pages, _ := input["pages"].([]any)
		mapped := make([]any, 0, len(pages))
		for _, page := range pages {
			record, _ := page.(map[string]any)
			contentType := 1
			if providers.ProviderOptionalString(record, "contentType") == "text" {
				contentType = 0
			}
			mapped = append(mapped, wecomBotCompact(map[string]any{
				"page_title": record["pageTitle"], "content_type": contentType, "page_content": record["content"],
			}))
		}
		return wecomToolCall{Category: "doc", ToolName: name, Arguments: wecomBotCompact(map[string]any{
			"title": input["title"], "pages": mapped,
		})}, nil
	case "wecom_bot.call_tool":
		category, err := providers.ProviderInputString(input, "category")
		if err != nil {
			return wecomToolCall{}, err
		}
		toolName, err := providers.ProviderInputString(input, "toolName")
		if err != nil {
			return wecomToolCall{}, err
		}
		if map[string]bool{"get_msg_media": true, "upload_doc_file": true, "upload_doc_image": true}[toolName] {
			return wecomToolCall{}, contract.Errorf(contract.ErrInvalidInput, "%s is not available through call_tool; use the curated wecom_bot action.", toolName)
		}
		arguments := map[string]any{}
		if value := input["arguments"]; value != nil {
			record, ok := value.(map[string]any)
			if !ok {
				return wecomToolCall{}, contract.Errorf(contract.ErrInvalidInput, "arguments must be an object.")
			}
			arguments = record
		}
		return wecomToolCall{Category: category, ToolName: toolName, Arguments: arguments}, nil
	case "wecom_bot.download_message_media":
		mediaID, err := providers.ProviderInputString(input, "mediaId")
		if err != nil {
			return wecomToolCall{}, err
		}
		return wecomToolCall{Category: "msg", ToolName: "get_msg_media", Arguments: map[string]any{"media_id": mediaID}}, nil
	case "wecom_bot.get_doc_content":
		args := wecomBotDocIdentifier(input)
		return wecomToolCall{Category: "doc", ToolName: "get_doc_content", Arguments: args}, nil
	case "wecom_bot.smartpage_export":
		args := map[string]any{}
		for k, v := range input {
			args[k] = v
		}
		return wecomToolCall{Category: "doc", ToolName: "smartpage_export", Arguments: args}, nil
	}
	return wecomToolCall{}, contract.Errorf(contract.ErrActionNotFound, "Action %s is not supported.", action)
}

func wecomBotMapRecords(value any, from, to string) any {
	items, ok := value.([]any)
	if !ok {
		return value
	}
	out := make([]any, 0, len(items))
	for _, item := range items {
		record, ok := item.(map[string]any)
		if !ok {
			continue
		}
		entry := make(map[string]any, len(record))
		for k, v := range record {
			if k == from {
				entry[to] = v
			} else {
				entry[k] = v
			}
		}
		out = append(out, entry)
	}
	return out
}

func wecomBotSchedule(input map[string]any) map[string]any {
	schedule := wecomBotCompact(wecomBotPick(input, map[string]string{
		"start_time": "startTime", "end_time": "endTime", "summary": "summary",
		"description": "description", "location": "location", "is_whole_day": "isWholeDay",
	}))
	if attendees := wecomBotUserIDs(input["attendeeUserIds"]); attendees != nil {
		schedule["attendees"] = attendees
	}
	if reminders, ok := input["reminders"].(map[string]any); ok {
		schedule["reminders"] = wecomBotCompact(wecomBotPick(reminders, map[string]string{
			"is_remind": "isRemind", "remind_before_event_secs": "remindBeforeEventSeconds",
			"remind_time_diffs": "remindTimeDiffs", "timezone": "timezone",
		}))
	}
	return schedule
}
