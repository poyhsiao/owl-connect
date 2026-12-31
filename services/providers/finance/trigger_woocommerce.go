package finance

import (
	"context"
	"encoding/json"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"time"

	"app/services/contract"
	"app/services/providers"
)

// WooCommerceTriggerExecutor handles woocommerce.on_store_event operations.
type WooCommerceTriggerExecutor struct {
	client  *http.Client
	baseURL string
	trigger *providers.TriggerExecutor
}

func NewWooCommerceTriggerExecutor() *WooCommerceTriggerExecutor {
	executor := &WooCommerceTriggerExecutor{client: http.DefaultClient}
	executor.trigger = &providers.TriggerExecutor{
		Service:   "woocommerce",
		TriggerID: "woocommerce.on_store_event",
		Reconcile: executor.reconcile,
		Receive:   executor.receive,
	}
	return executor
}

func (e *WooCommerceTriggerExecutor) Execute(ctx context.Context, req contract.TriggerExecuteRequest) (any, error) {
	return e.trigger.Execute(ctx, req)
}

type woocommerceTriggerConfig struct {
	events      []string
	webhookName string
}

func woocommerceResolveTriggerConfig(config map[string]any) woocommerceTriggerConfig {
	events, _ := providers.TriggerStringList(config["events"])
	seen := make(map[string]bool, len(events))
	unique := make([]string, 0, len(events))
	for _, event := range events {
		if !seen[event] {
			seen[event] = true
			unique = append(unique, event)
		}
	}
	name := providers.TriggerConfigString(config, "webhookName")
	if name == "" {
		name = "OOMOL Trigger"
	}
	return woocommerceTriggerConfig{events: unique, webhookName: name}
}

func (e *WooCommerceTriggerExecutor) reconcile(ctx context.Context, req contract.TriggerExecuteRequest, state *contract.TriggerState) (any, error) {
	if state == nil {
		return nil, contract.Errorf(contract.ErrInvalidInput, "WooCommerce Integration state is missing.")
	}
	config := woocommerceResolveTriggerConfig(providers.TriggerInputConfig(req))
	endpointURL, _ := req.Input["endpointUrl"].(string)
	callbackSecret, _ := req.Input["callbackSecret"].(string)
	listed, err := e.list(ctx, req, endpointURL)
	if err != nil {
		return nil, err
	}
	if !providers.TriggerReconcileActive(req) {
		for _, hook := range listed {
			if err := e.remove(ctx, req, hook.id); err != nil {
				return nil, err
			}
		}
		if err := e.saveSubscription(state, req, map[string]any{}); err != nil {
			return nil, err
		}
		return map[string]any{"outcome": "ready"}, nil
	}
	adopted := make(map[string]string)
	for _, hook := range listed {
		if providers.TriggerContainsString(config.events, hook.topic) {
			if _, exists := adopted[hook.topic]; !exists {
				adopted[hook.topic] = hook.id
			}
		}
	}
	kept := make(map[string]bool, len(adopted))
	for _, id := range adopted {
		kept[id] = true
	}
	for _, hook := range listed {
		if !kept[hook.id] {
			if err := e.remove(ctx, req, hook.id); err != nil {
				return nil, err
			}
		}
	}
	ids := make([]any, 0, len(config.events))
	for _, topic := range config.events {
		var id string
		if existing, ok := adopted[topic]; ok {
			id, err = e.align(ctx, req, config, existing, endpointURL, callbackSecret, topic)
		} else {
			id, err = e.create(ctx, req, config, endpointURL, callbackSecret, topic)
		}
		if err != nil {
			return nil, err
		}
		ids = append(ids, id)
	}
	if err := e.saveSubscription(state, req, map[string]any{"webhookIds": ids}); err != nil {
		return nil, err
	}
	return map[string]any{"outcome": "ready"}, nil
}

func (e *WooCommerceTriggerExecutor) saveSubscription(state *contract.TriggerState, req contract.TriggerExecuteRequest, value map[string]any) error {
	if state.SaveSubscription == nil {
		return nil
	}
	return state.SaveSubscription(value, providers.TriggerNow(req).Add(30*24*time.Hour))
}

func (e *WooCommerceTriggerExecutor) create(
	ctx context.Context, req contract.TriggerExecuteRequest, config woocommerceTriggerConfig, endpointURL, callbackSecret, topic string,
) (string, error) {
	data, _, err := e.call(ctx, req, http.MethodPost, "/webhooks", nil, map[string]any{
		"delivery_url": endpointURL,
		"name":         config.webhookName + " - " + topic,
		"secret":       callbackSecret,
		"topic":        topic,
	})
	if err != nil {
		return "", err
	}
	record, ok := providers.TriggerMap(data)
	id, idOK := woocommerceTriggerID(record["id"])
	if !ok || !idOK {
		return "", contract.Errorf(contract.ErrProviderRequest, "WooCommerce webhook response is missing its ID.")
	}
	return id, nil
}

func (e *WooCommerceTriggerExecutor) align(
	ctx context.Context, req contract.TriggerExecuteRequest, config woocommerceTriggerConfig, webhookID, endpointURL, callbackSecret, topic string,
) (string, error) {
	data, status, err := e.call(ctx, req, http.MethodPut, "/webhooks/"+url.PathEscape(webhookID), nil, map[string]any{
		"delivery_url": endpointURL,
		"name":         config.webhookName + " - " + topic,
		"secret":       callbackSecret,
		"status":       "active",
		"topic":        topic,
	})
	if status == http.StatusBadRequest && woocommerceTriggerInvalidID(data) {
		return e.create(ctx, req, config, endpointURL, callbackSecret, topic)
	}
	if err != nil {
		return "", err
	}
	return webhookID, nil
}

type woocommerceTriggerHook struct {
	id    string
	topic string
}

func (e *WooCommerceTriggerExecutor) list(ctx context.Context, req contract.TriggerExecuteRequest, endpointURL string) ([]woocommerceTriggerHook, error) {
	var matches []woocommerceTriggerHook
	for page := 1; page <= 10; page++ {
		query := url.Values{
			"context":  {"view"},
			"page":     {strconv.Itoa(page)},
			"per_page": {"100"},
			"status":   {"all"},
		}
		data, _, err := e.call(ctx, req, http.MethodGet, "/webhooks", query, nil)
		if err != nil {
			return nil, err
		}
		hooks, ok := data.([]any)
		if !ok {
			return nil, contract.Errorf(contract.ErrProviderRequest, "WooCommerce returned an invalid webhook list.")
		}
		for _, item := range hooks {
			hook, ok := providers.TriggerMap(item)
			id, idOK := woocommerceTriggerID(hook["id"])
			topic, topicOK := hook["topic"].(string)
			if ok && hook["delivery_url"] == endpointURL && topicOK && idOK {
				matches = append(matches, woocommerceTriggerHook{id: id, topic: topic})
			}
		}
		if len(hooks) < 100 {
			return matches, nil
		}
	}
	return nil, contract.Errorf(contract.ErrProviderRequest, "WooCommerce webhook list did not finish within ten pages.")
}

func (e *WooCommerceTriggerExecutor) remove(ctx context.Context, req contract.TriggerExecuteRequest, id string) error {
	_, _, err := e.call(ctx, req, http.MethodDelete, "/webhooks/"+url.PathEscape(id), url.Values{"force": {"true"}}, nil)
	return err
}

func (e *WooCommerceTriggerExecutor) call(ctx context.Context, req contract.TriggerExecuteRequest, method, path string, query url.Values, body any) (any, int, error) {
	credential, _, err := woocommerceResolveCredential(req.Credentials)
	if err != nil {
		return nil, 0, err
	}
	apiBase := e.baseURL
	if apiBase == "" {
		apiBase = credential.StoreURL
	}
	call := providers.ProviderCall{
		Method: method,
		URL:    strings.TrimRight(apiBase, "/") + "/wp-json/wc/v3" + path,
		Headers: map[string]string{
			"accept":        "application/json",
			"authorization": woocommerceAuthHeader(credential.ConsumerKey, credential.ConsumerSecret),
		},
	}
	if len(query) > 0 {
		call.URL += "?" + query.Encode()
	}
	if body != nil {
		call.Headers["content-type"] = "application/json"
		call.Body = body
	}
	secrets := []string{credential.ConsumerSecret, credential.WordPressApplicationPassword}
	raw, status, err := providers.DoProviderCall(ctx, e.client, call)
	if err != nil {
		return nil, status, providers.ProviderRedactAll(err, secrets...)
	}
	var data any
	if len(strings.TrimSpace(string(raw))) > 0 {
		parsed, parseErr := providers.ProviderJSONValue(raw)
		if parseErr != nil {
			if status >= 200 && status < 300 {
				return nil, status, providers.ProviderRedactAll(parseErr, secrets...)
			}
		} else {
			data = parsed
		}
	}
	if status >= 200 && status < 300 || method == http.MethodDelete && status == http.StatusNotFound {
		return data, status, nil
	}
	return data, status, providers.ProviderRedactAll(woocommerceTriggerStatusError(data, status, method), secrets...)
}

func woocommerceTriggerInvalidID(data any) bool {
	code := woocommerceTriggerErrorCode(data)
	return code == "woocommerce_rest_shop_webhook_invalid_id" || code == "woocommerce_rest_webhook_invalid_id"
}

func woocommerceTriggerStatusError(data any, status int, method string) error {
	code := woocommerceTriggerErrorCode(data)
	if status == http.StatusUnauthorized || status == http.StatusForbidden {
		return contract.Errorf(contract.ErrTriggerConnectionError, "WooCommerce %s rejected the Connection.", method)
	}
	if status == http.StatusNotFound ||
		(status == http.StatusBadRequest && (strings.HasSuffix(code, "_invalid_topic") || strings.HasSuffix(code, "_invalid_delivery_url"))) ||
		(status == http.StatusNotImplemented && code == "woocommerce_rest_trash_not_supported") {
		return contract.Errorf(contract.ErrInvalidInput, "WooCommerce %s rejected the subscription.", method)
	}
	return contract.Errorf(contract.ErrProviderRequest, "WooCommerce %s failed with status %d.", method, status)
}

func woocommerceTriggerErrorCode(data any) string {
	record, ok := providers.TriggerMap(data)
	code, _ := record["code"].(string)
	if !ok {
		return ""
	}
	return code
}

func woocommerceTriggerID(value any) (string, bool) {
	switch id := value.(type) {
	case string:
		return id, id != ""
	case float64:
		return strconv.FormatFloat(id, 'f', -1, 64), true
	case json.Number:
		return id.String(), true
	case int64:
		return strconv.FormatInt(id, 10), true
	}
	return "", false
}

func (e *WooCommerceTriggerExecutor) receive(_ context.Context, req contract.TriggerExecuteRequest, _ *contract.TriggerState) (any, error) {
	callbackSecret, _ := req.Input["callbackSecret"].(string)
	if !providers.TriggerVerifyBase64HMAC(
		providers.TriggerInputRawBody(req), providers.TriggerInputHeader(req, "x-wc-webhook-signature"), callbackSecret,
	) {
		return providers.TriggerReceiveRespond(http.StatusNotFound), nil
	}
	topic := strings.TrimSpace(providers.TriggerInputHeader(req, "x-wc-webhook-topic"))
	if topic == "" {
		return providers.TriggerReceiveIgnored("WooCommerce topic header is missing."), nil
	}
	config := woocommerceResolveTriggerConfig(providers.TriggerInputConfig(req))
	if !providers.TriggerContainsString(config.events, topic) {
		return providers.TriggerReceiveIgnored("WooCommerce topic is not subscribed."), nil
	}
	deliveryID := providers.TriggerInputHeader(req, "x-wc-webhook-delivery-id")
	payload, _ := providers.TriggerMap(req.Input["payload"])
	return providers.TriggerReceiveEvent(deliveryID, map[string]any{
		"body":       payload,
		"deliveryId": deliveryID,
		"event":      providers.TriggerInputHeader(req, "x-wc-webhook-event"),
		"resource":   providers.TriggerInputHeader(req, "x-wc-webhook-resource"),
		"source":     providers.TriggerInputHeader(req, "x-wc-webhook-source"),
		"topic":      topic,
		"webhookId":  providers.TriggerInputHeader(req, "x-wc-webhook-id"),
	}), nil
}
