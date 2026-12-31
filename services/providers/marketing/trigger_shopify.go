package marketing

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

// ShopifyTriggerExecutor handles shopify.on_shop_event operations.
type ShopifyTriggerExecutor struct {
	client  *http.Client
	baseURL string
	trigger *providers.TriggerExecutor
}

func NewShopifyTriggerExecutor() *ShopifyTriggerExecutor {
	executor := &ShopifyTriggerExecutor{client: http.DefaultClient}
	executor.trigger = &providers.TriggerExecutor{
		Service:   "shopify",
		TriggerID: "shopify.on_shop_event",
		Reconcile: executor.reconcile,
		Receive:   executor.receive,
	}
	return executor
}

func (e *ShopifyTriggerExecutor) Execute(ctx context.Context, req contract.TriggerExecuteRequest) (any, error) {
	return e.trigger.Execute(ctx, req)
}

func shopifyConfiguredTopics(config map[string]any) []string {
	topics, _ := providers.TriggerStringList(config["topics"])
	seen := make(map[string]bool, len(topics))
	out := make([]string, 0, len(topics))
	for _, topic := range topics {
		if !seen[topic] {
			seen[topic] = true
			out = append(out, topic)
		}
	}
	return out
}

func shopifyCallbackURL(endpointURL, callbackSecret string) string {
	parsed, err := url.Parse(endpointURL)
	if err != nil {
		return endpointURL
	}
	query := parsed.Query()
	query.Set("open_flow_callback", callbackSecret)
	parsed.RawQuery = query.Encode()
	return parsed.String()
}

func (e *ShopifyTriggerExecutor) reconcile(ctx context.Context, req contract.TriggerExecuteRequest, state *contract.TriggerState) (any, error) {
	if state == nil {
		return nil, contract.Errorf(contract.ErrInvalidInput, "Shopify Integration state is missing.")
	}
	endpointURL, _ := req.Input["endpointUrl"].(string)
	callbackSecret, _ := req.Input["callbackSecret"].(string)
	wanted := shopifyConfiguredTopics(providers.TriggerInputConfig(req))
	if providers.TriggerReconcileActive(req) && len(wanted) == 0 {
		return nil, contract.Errorf(contract.ErrInvalidInput, "Choose at least one Shopify topic.")
	}
	address := shopifyCallbackURL(endpointURL, callbackSecret)
	subscriptions, err := e.list(ctx, req, address)
	if err != nil {
		return nil, err
	}
	now := providers.TriggerNow(req)
	save := func(value map[string]any) error {
		if state.SaveSubscription != nil {
			return state.SaveSubscription(value, now.Add(30*24*time.Hour))
		}
		return nil
	}
	if !providers.TriggerReconcileActive(req) {
		if subscriptions == nil {
			return map[string]any{"outcome": "ready"}, nil
		}
		for _, id := range subscriptions {
			if err := e.remove(ctx, req, id); err != nil {
				return nil, err
			}
		}
		if err := save(map[string]any{}); err != nil {
			return nil, err
		}
		return map[string]any{"outcome": "ready"}, nil
	}
	if subscriptions == nil {
		return nil, contract.Errorf(contract.ErrInvalidInput, "The Shopify store or webhook resource is unavailable.")
	}
	ids := make([]string, 0, len(wanted))
	created := make([]string, 0)
	rollback := func() {
		for _, id := range created {
			_ = e.remove(ctx, req, id)
		}
	}
	for _, topic := range wanted {
		if existing, ok := subscriptions[topic]; ok {
			ids = append(ids, existing)
			continue
		}
		id, isNew, err := e.create(ctx, req, address, topic)
		if err != nil {
			rollback()
			return nil, err
		}
		ids = append(ids, id)
		if isNew {
			created = append(created, id)
		}
	}
	for topic, id := range subscriptions {
		if !providers.TriggerContainsString(wanted, topic) {
			if err := e.remove(ctx, req, id); err != nil {
				rollback()
				return nil, err
			}
		}
	}
	storedIDs := make([]any, len(ids))
	for index, id := range ids {
		storedIDs[index] = id
	}
	if err := save(map[string]any{"webhookIds": storedIDs}); err != nil {
		return nil, err
	}
	return map[string]any{"outcome": "ready"}, nil
}

func (e *ShopifyTriggerExecutor) create(ctx context.Context, req contract.TriggerExecuteRequest, address, topic string) (string, bool, error) {
	data, status, err := e.call(ctx, req, http.MethodPost, "/webhooks.json", nil, map[string]any{
		"webhook": map[string]any{"address": address, "format": "json", "topic": topic},
	})
	if status == http.StatusUnprocessableEntity {
		subscriptions, listErr := e.list(ctx, req, address)
		if listErr != nil {
			return "", false, listErr
		}
		if winner, ok := subscriptions[topic]; ok {
			return winner, false, nil
		}
	}
	if err != nil {
		return "", false, err
	}
	record, ok := providers.TriggerMap(data)
	webhook, webhookOK := providers.TriggerMap(record["webhook"])
	id, idOK := shopifyTriggerID(webhook["id"])
	if !ok || !webhookOK || !idOK {
		return "", false, contract.Errorf(contract.ErrProviderRequest, "Shopify subscription response is missing its ID.")
	}
	return id, true, nil
}

func (e *ShopifyTriggerExecutor) list(ctx context.Context, req contract.TriggerExecuteRequest, address string) (map[string]string, error) {
	data, status, err := e.call(ctx, req, http.MethodGet, "/webhooks.json", url.Values{"address": {address}, "limit": {"250"}}, nil)
	if status == http.StatusNotFound {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	record, ok := providers.TriggerMap(data)
	raw, itemsOK := record["webhooks"].([]any)
	if !ok || !itemsOK {
		return nil, contract.Errorf(contract.ErrProviderRequest, "Shopify returned an invalid webhook list.")
	}
	subscriptions := make(map[string]string)
	for _, item := range raw {
		hook, ok := providers.TriggerMap(item)
		id, idOK := shopifyTriggerID(hook["id"])
		topic, topicOK := hook["topic"].(string)
		if ok && hook["address"] == address && topicOK && idOK {
			subscriptions[topic] = id
		}
	}
	return subscriptions, nil
}

func (e *ShopifyTriggerExecutor) remove(ctx context.Context, req contract.TriggerExecuteRequest, id string) error {
	_, _, err := e.call(ctx, req, http.MethodDelete, "/webhooks/"+url.PathEscape(id)+".json", nil, nil)
	return err
}

type shopifyTriggerCredential struct {
	token      string
	shopDomain string
	secrets    []string
}

func shopifyTriggerResolveCredential(ctx context.Context, client *http.Client, raw, callbackSecret string) (shopifyTriggerCredential, error) {
	text := strings.TrimSpace(raw)
	if text == "" {
		return shopifyTriggerCredential{}, contract.Errorf(contract.ErrCredentialInvalid, "The Shopify Connection credential is required.")
	}
	var payload map[string]any
	if err := json.Unmarshal([]byte(text), &payload); err != nil || payload == nil {
		return shopifyTriggerCredential{}, contract.Errorf(contract.ErrCredentialInvalid, "The Shopify Connection credential must be a JSON object.")
	}
	secrets := make([]string, 0, 4)
	if callbackSecret != "" {
		secrets = append(secrets, callbackSecret)
	}
	if apiKey, _ := payload["apiKey"].(string); strings.TrimSpace(apiKey) != "" {
		apiKey = strings.TrimSpace(apiKey)
		domainRaw, _ := payload["shopDomain"].(string)
		domain, err := shopifyStorefrontDomain(domainRaw)
		if err != nil {
			return shopifyTriggerCredential{}, contract.Errorf(contract.ErrCredentialInvalid, "The Shopify Connection credential needs a valid shopDomain.")
		}
		secrets = append(secrets, apiKey)
		return shopifyTriggerCredential{token: apiKey, shopDomain: domain, secrets: secrets}, nil
	}
	credential, err := providers.ReadOAuth2Credential(text, "Shopify")
	if err != nil {
		return shopifyTriggerCredential{}, err
	}
	secrets = append(secrets, credential.Secrets()...)
	token, err := providers.OAuth2AccessToken(ctx, client, "Shopify", providers.OAuth2TokenExchange{}, credential)
	if err != nil {
		return shopifyTriggerCredential{}, err
	}
	domainRaw, _ := payload["shopDomain"].(string)
	if strings.TrimSpace(domainRaw) == "" {
		if subdomain, _ := payload["shopSubdomain"].(string); strings.TrimSpace(subdomain) != "" {
			domainRaw = strings.TrimSpace(subdomain) + ".myshopify.com"
		} else {
			domainRaw = credential.TokenURL
		}
	}
	domain, err := shopifyStorefrontDomain(domainRaw)
	if err != nil {
		return shopifyTriggerCredential{}, contract.Errorf(contract.ErrCredentialInvalid, "The Shopify Connection credential needs a valid shopDomain.")
	}
	secrets = append(secrets, token)
	return shopifyTriggerCredential{token: token, shopDomain: domain, secrets: secrets}, nil
}

func (e *ShopifyTriggerExecutor) call(ctx context.Context, req contract.TriggerExecuteRequest, method, path string, query url.Values, body any) (any, int, error) {
	callbackSecret, _ := req.Input["callbackSecret"].(string)
	credential, err := shopifyTriggerResolveCredential(ctx, e.client, req.Credentials, callbackSecret)
	if err != nil {
		return nil, 0, err
	}
	secrets := credential.secrets
	baseURL := e.baseURL
	if baseURL == "" {
		baseURL = "https://" + credential.shopDomain + "/admin/api/2025-01"
	}
	call := providers.ProviderCall{
		Method:  method,
		URL:     strings.TrimRight(baseURL, "/") + path,
		Headers: map[string]string{"accept": "application/json", "x-shopify-access-token": credential.token},
	}
	if len(query) > 0 {
		call.URL += "?" + query.Encode()
	}
	if body != nil {
		call.Headers["content-type"] = "application/json"
		call.Body = body
	}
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
	return nil, status, providers.ProviderRedactAll(shopifyTriggerStatusError(status, method), secrets...)
}

func shopifyTriggerStatusError(status int, method string) error {
	if status == http.StatusUnauthorized || status == http.StatusForbidden {
		return contract.Errorf(contract.ErrTriggerConnectionError, "Shopify %s rejected the Connection.", method)
	}
	switch status {
	case http.StatusPaymentRequired, http.StatusNotFound, http.StatusUnprocessableEntity,
		http.StatusLocked, http.StatusNotImplemented:
		return contract.Errorf(contract.ErrInvalidInput, "Shopify %s rejected the subscription.", method)
	}
	return contract.Errorf(contract.ErrProviderRequest, "Shopify %s failed with status %d.", method, status)
}

func shopifyTriggerID(value any) (string, bool) {
	switch id := value.(type) {
	case string:
		return id, strings.TrimSpace(id) != ""
	case float64:
		return strconv.FormatFloat(id, 'f', -1, 64), true
	case json.Number:
		return id.String(), true
	case int64:
		return strconv.FormatInt(id, 10), true
	}
	return "", false
}

func (e *ShopifyTriggerExecutor) receive(_ context.Context, req contract.TriggerExecuteRequest, _ *contract.TriggerState) (any, error) {
	callbackSecret, _ := req.Input["callbackSecret"].(string)
	if callbackSecret == "" || !providers.TriggerSameSecret(providers.TriggerInputQuery(req, "open_flow_callback"), callbackSecret) {
		return providers.TriggerReceiveRespond(http.StatusNotFound), nil
	}
	topic := strings.TrimSpace(providers.TriggerInputHeader(req, "x-shopify-topic"))
	if topic == "" {
		return providers.TriggerReceiveIgnored("Shopify topic header is missing."), nil
	}
	wanted := shopifyConfiguredTopics(providers.TriggerInputConfig(req))
	if !providers.TriggerContainsString(wanted, topic) {
		return providers.TriggerReceiveIgnored("Shopify topic is not subscribed."), nil
	}
	eventID := providers.TriggerInputHeader(req, "x-shopify-event-id")
	if eventID == "" {
		return providers.TriggerReceiveRespond(http.StatusBadRequest), nil
	}
	webhookID := providers.TriggerInputHeader(req, "x-shopify-webhook-id")
	payload, _ := providers.TriggerMap(req.Input["payload"])
	outputs := map[string]any{
		"apiVersion":  providers.TriggerInputHeader(req, "x-shopify-api-version"),
		"body":        payload,
		"eventId":     eventID,
		"shopDomain":  providers.TriggerInputHeader(req, "x-shopify-shop-domain"),
		"topic":       topic,
		"triggeredAt": providers.TriggerInputHeader(req, "x-shopify-triggered-at"),
		"webhookId":   webhookID,
	}
	return providers.TriggerReceiveEvent(eventID, outputs), nil
}
