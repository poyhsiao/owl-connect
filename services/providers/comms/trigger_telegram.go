package comms

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"time"

	"go.laravel.com/cache"

	"app/services/contract"
	"app/services/providers"
)

var telegramDefaultUpdates = []string{
	"message", "edited_message", "channel_post", "edited_channel_post",
	"business_connection", "business_message", "edited_business_message", "deleted_business_messages",
	"guest_message", "inline_query", "chosen_inline_result", "callback_query",
	"shipping_query", "pre_checkout_query", "purchased_paid_media", "poll",
	"poll_answer", "my_chat_member", "chat_join_request", "chat_boost",
	"removed_chat_boost", "managed_bot", "subscription",
}

var telegramUpdateTypes = append(append([]string(nil), telegramDefaultUpdates...),
	"chat_member", "message_reaction", "message_reaction_count")

// TelegramTriggerExecutor handles telegram.on_update operations.
type TelegramTriggerExecutor struct {
	client  *http.Client
	baseURL string
	trigger *providers.TriggerExecutor
}

func NewTelegramTriggerExecutor() *TelegramTriggerExecutor {
	executor := &TelegramTriggerExecutor{client: http.DefaultClient, baseURL: telegramBaseURL}
	executor.trigger = &providers.TriggerExecutor{
		Service:   "telegram",
		TriggerID: "telegram.on_update",
		Reconcile: executor.reconcile,
		Receive:   executor.receive,
	}
	return executor
}

func (e *TelegramTriggerExecutor) Execute(ctx context.Context, req contract.TriggerExecuteRequest) (any, error) {
	return e.trigger.Execute(ctx, req)
}

type telegramTriggerConfig struct {
	chatIds            []string
	dropPendingUpdates bool
	updates            []string
	userIds            []string
}

func telegramResolveConfig(config map[string]any) telegramTriggerConfig {
	chatIDs, _ := providers.TriggerStringList(config["chatIds"])
	updates, _ := providers.TriggerStringList(config["updates"])
	userIDs, _ := providers.TriggerStringList(config["userIds"])
	dropPending := true
	if value, ok := config["dropPendingUpdates"].(bool); ok {
		dropPending = value
	}
	return telegramTriggerConfig{chatIds: chatIDs, dropPendingUpdates: dropPending, updates: updates, userIds: userIDs}
}

func (c telegramTriggerConfig) subscribedUpdates() []string {
	if !providers.TriggerContainsString(c.updates, "*") {
		return c.updates
	}
	named := make([]string, 0, len(c.updates))
	for _, update := range c.updates {
		if update != "*" && !providers.TriggerContainsString(named, update) {
			named = append(named, update)
		}
	}
	if len(named) == 0 {
		return nil
	}
	out := append([]string(nil), telegramDefaultUpdates...)
	for _, update := range named {
		if !providers.TriggerContainsString(out, update) {
			out = append(out, update)
		}
	}
	return out
}

func (e *TelegramTriggerExecutor) reconcile(ctx context.Context, req contract.TriggerExecuteRequest, _ *contract.TriggerState) (any, error) {
	endpointURL, _ := req.Input["endpointUrl"].(string)
	callbackSecret, _ := req.Input["callbackSecret"].(string)
	token, err := e.botToken(req)
	if err != nil {
		return nil, err
	}
	// Reconciles for different subscriptions that share one bot must not
	// interleave their webhook read and setWebhook write.
	lock := cache.Lock("triggers:telegram:webhook:"+telegramTokenFingerprint(token), time.Minute)
	if err := lock.Block(ctx, 5*time.Second); err != nil {
		return nil, contract.Errorf(contract.ErrProviderRequest, "Telegram webhook reconcile is busy; retry.")
	}
	defer func() {
		releaseCtx, cancel := context.WithTimeout(context.WithoutCancel(ctx), 5*time.Second)
		defer cancel()
		_, _ = lock.Release(releaseCtx)
	}()
	current, err := e.webhookURL(ctx, req)
	if err != nil {
		return nil, err
	}
	if !providers.TriggerReconcileActive(req) {
		if current == endpointURL {
			if _, err := e.request(ctx, req, "deleteWebhook", map[string]any{"drop_pending_updates": false}); err != nil {
				return nil, err
			}
		}
		return map[string]any{"outcome": "ready"}, nil
	}
	if current != "" && current != endpointURL {
		return nil, contract.Errorf(contract.ErrInvalidInput, "The Telegram bot already sends updates to %s.", telegramHost(current))
	}
	config := telegramResolveConfig(providers.TriggerInputConfig(req))
	if len(config.updates) == 0 {
		return nil, contract.Errorf(contract.ErrInvalidInput, "Choose at least one Telegram update type.")
	}
	allowed := config.subscribedUpdates()
	if allowed == nil {
		allowed = []string{}
	}
	_, err = e.request(ctx, req, "setWebhook", map[string]any{
		"allowed_updates":      allowed,
		"drop_pending_updates": current == "" && config.dropPendingUpdates,
		"secret_token":         callbackSecret,
		"url":                  endpointURL,
	})
	if err != nil {
		return nil, err
	}
	return map[string]any{"outcome": "ready"}, nil
}

func (e *TelegramTriggerExecutor) webhookURL(ctx context.Context, req contract.TriggerExecuteRequest) (string, error) {
	envelope, err := e.request(ctx, req, "getWebhookInfo", nil)
	if err != nil {
		return "", err
	}
	result, ok := providers.TriggerMap(envelope["result"])
	webhookURL, urlOK := result["url"].(string)
	if !ok || !urlOK {
		return "", contract.Errorf(contract.ErrProviderRequest, "Telegram getWebhookInfo response is missing result.url.")
	}
	return webhookURL, nil
}

func (e *TelegramTriggerExecutor) botToken(req contract.TriggerExecuteRequest) (string, error) {
	token, err := providers.ProviderAPIKey(req.Credentials, "Telegram Bot", true)
	if err != nil {
		return "", err
	}
	if token == "" || strings.ContainsAny(token, "/?# \t\r\n") {
		return "", contract.Errorf(contract.ErrCredentialInvalid, "The Telegram Bot Connection bot token is malformed.")
	}
	return token, nil
}

func telegramTokenFingerprint(token string) string {
	sum := sha256.Sum256([]byte(token))
	return hex.EncodeToString(sum[:])
}

func (e *TelegramTriggerExecutor) request(ctx context.Context, req contract.TriggerExecuteRequest, method string, body map[string]any) (map[string]any, error) {
	token, err := e.botToken(req)
	if err != nil {
		return nil, err
	}
	call := providers.ProviderCall{
		Method:  http.MethodGet,
		URL:     strings.TrimRight(e.baseURL, "/") + "/bot" + token + "/" + method,
		Headers: map[string]string{"accept": "application/json"},
	}
	if body != nil {
		call.Method = http.MethodPost
		call.Headers["content-type"] = "application/json"
		call.Body = body
	}
	raw, status, err := providers.DoProviderCall(ctx, e.client, call)
	if err != nil {
		return nil, providers.ProviderRedactAll(err, token)
	}
	envelope, _ := providers.ProviderJSONValue(raw)
	record, _ := providers.TriggerMap(envelope)
	message := "HTTP " + strconv.Itoa(status)
	description, _ := record["description"].(string)
	if description != "" {
		message = description
	}
	if status >= 200 && status < 300 && record["ok"] == true {
		return record, nil
	}
	if status == http.StatusUnauthorized || status == http.StatusForbidden {
		return nil, providers.ProviderRedactAll(contract.Errorf(contract.ErrTriggerConnectionError, "Telegram %s rejected the Connection: %s", method, message), token)
	}
	if status >= 400 && status < 500 && status != http.StatusTooManyRequests {
		return nil, providers.ProviderRedactAll(contract.Errorf(contract.ErrInvalidInput, "Telegram %s rejected the subscription: %s", method, message), token)
	}
	return nil, providers.ProviderRedactAll(contract.Errorf(contract.ErrProviderRequest, "Telegram %s failed: %s", method, message), token)
}

func telegramHost(raw string) string {
	parsed, err := url.Parse(raw)
	if err != nil || parsed.Host == "" {
		return "an invalid URL"
	}
	return parsed.Host
}

func (e *TelegramTriggerExecutor) receive(_ context.Context, req contract.TriggerExecuteRequest, _ *contract.TriggerState) (any, error) {
	callbackSecret, _ := req.Input["callbackSecret"].(string)
	if callbackSecret == "" || !providers.TriggerSameSecret(providers.TriggerInputHeader(req, "x-telegram-bot-api-secret-token"), callbackSecret) {
		return providers.TriggerReceiveRespond(http.StatusNotFound), nil
	}
	payload, ok := providers.TriggerMap(req.Input["payload"])
	updateID, idOK := providers.TriggerInt64(payload["update_id"])
	if !ok || !idOK {
		return providers.TriggerReceiveIgnored("Telegram update_id is missing."), nil
	}
	event := ""
	for _, candidate := range telegramUpdateTypes {
		if _, ok := payload[candidate]; ok {
			event = candidate
			break
		}
	}
	if event == "" {
		return providers.TriggerReceiveIgnored("Telegram update body is missing."), nil
	}
	config := telegramResolveConfig(providers.TriggerInputConfig(req))
	subscribed := config.subscribedUpdates()
	if subscribed == nil {
		subscribed = telegramDefaultUpdates
	}
	if !providers.TriggerContainsString(subscribed, event) {
		return providers.TriggerReceiveIgnored("Telegram update type is not subscribed."), nil
	}
	update := payload[event]
	if len(config.chatIds) > 0 {
		chatID := telegramResolveChatID(update)
		if chatID == "" || !providers.TriggerContainsString(config.chatIds, chatID) {
			return providers.TriggerReceiveIgnored("Telegram chat does not match."), nil
		}
	}
	if len(config.userIds) > 0 {
		userID := telegramResolveUserID(update)
		if userID == "" || !providers.TriggerContainsString(config.userIds, userID) {
			return providers.TriggerReceiveIgnored("Telegram user does not match."), nil
		}
	}
	deliveryID := strconv.FormatInt(updateID, 10)
	return providers.TriggerReceiveEvent(deliveryID, map[string]any{
		"body":       payload,
		"deliveryId": deliveryID,
		"event":      event,
	}), nil
}

func telegramResolveChatID(update any) string {
	record, ok := providers.TriggerMap(update)
	if !ok {
		return ""
	}
	if chatID := telegramID(record["chat"]); chatID != "" {
		return chatID
	}
	message, ok := providers.TriggerMap(record["message"])
	if !ok {
		return ""
	}
	return telegramID(message["chat"])
}

func telegramResolveUserID(update any) string {
	record, ok := providers.TriggerMap(update)
	if !ok {
		return ""
	}
	if userID := telegramID(record["from"]); userID != "" {
		return userID
	}
	if userID := telegramID(record["user"]); userID != "" {
		return userID
	}
	boost, ok := providers.TriggerMap(record["boost"])
	if !ok {
		return ""
	}
	source, ok := providers.TriggerMap(boost["source"])
	if !ok {
		return ""
	}
	return telegramID(source["user"])
}

func telegramID(value any) string {
	record, ok := providers.TriggerMap(value)
	if !ok {
		return ""
	}
	switch id := record["id"].(type) {
	case string:
		return id
	case float64:
		return strconv.FormatFloat(id, 'f', -1, 64)
	case json.Number:
		return id.String()
	}
	number, ok := providers.TriggerInt64(record["id"])
	if ok {
		return strconv.FormatInt(number, 10)
	}
	return ""
}
