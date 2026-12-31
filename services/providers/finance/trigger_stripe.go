package finance

import (
	"context"
	"crypto/hmac"
	"crypto/sha256"
	"crypto/subtle"
	"encoding/hex"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"time"

	"go.laravel.com/crypt"

	"app/services/contract"
	"app/services/providers"
)

const stripeTriggerSignatureTolerance = 5 * 60

// StripeTriggerExecutor handles stripe.on_event operations.
type StripeTriggerExecutor struct {
	client  *http.Client
	baseURL string
	trigger *providers.TriggerExecutor
}

func NewStripeTriggerExecutor() *StripeTriggerExecutor {
	executor := &StripeTriggerExecutor{client: http.DefaultClient, baseURL: stripeAPIBaseURL}
	executor.trigger = &providers.TriggerExecutor{
		Service:   "stripe",
		TriggerID: "stripe.on_event",
		Reconcile: executor.reconcile,
		Receive:   executor.receive,
	}
	return executor
}

func (e *StripeTriggerExecutor) Execute(ctx context.Context, req contract.TriggerExecuteRequest) (any, error) {
	return e.trigger.Execute(ctx, req)
}

type stripeTriggerConfig struct {
	apiVersion               string
	events                   []string
	includeConnectedAccounts bool
}

func stripeResolveConfig(config map[string]any) stripeTriggerConfig {
	events, _ := providers.TriggerStringList(config["events"])
	seen := make(map[string]bool, len(events))
	unique := make([]string, 0, len(events))
	for _, event := range events {
		if !seen[event] {
			seen[event] = true
			unique = append(unique, event)
		}
	}
	includeConnectedAccounts, _ := config["includeConnectedAccounts"].(bool)
	return stripeTriggerConfig{
		apiVersion:               providers.TriggerConfigString(config, "apiVersion"),
		events:                   unique,
		includeConnectedAccounts: includeConnectedAccounts,
	}
}

func stripeCreateForm(endpointURL string, config stripeTriggerConfig) string {
	values := url.Values{}
	values.Set("url", endpointURL)
	values.Set("description", "Managed by Open Flow.")
	for index, event := range config.events {
		values.Set("enabled_events["+strconv.Itoa(index)+"]", event)
	}
	if config.includeConnectedAccounts {
		values.Set("connect", "true")
	}
	if config.apiVersion != "" {
		values.Set("api_version", config.apiVersion)
	}
	return values.Encode()
}

func stripeAlignForm(config stripeTriggerConfig) string {
	values := url.Values{}
	values.Set("disabled", "false")
	values.Set("description", "Managed by Open Flow.")
	for index, event := range config.events {
		values.Set("enabled_events["+strconv.Itoa(index)+"]", event)
	}
	return values.Encode()
}

func (e *StripeTriggerExecutor) reconcile(ctx context.Context, req contract.TriggerExecuteRequest, state *contract.TriggerState) (any, error) {
	if state == nil {
		return nil, contract.Errorf(contract.ErrInvalidInput, "Stripe Integration state is missing.")
	}
	config := stripeResolveConfig(providers.TriggerInputConfig(req))
	endpointURL, _ := req.Input["endpointUrl"].(string)
	requestKey, _ := req.Input["requestKey"].(string)
	idempotencyKey, _ := req.Input["idempotencyKey"].(string)
	now := providers.TriggerNow(req)
	saved := map[string]any{}
	if state.Subscription != nil {
		saved = providers.TriggerCloneMap(state.Subscription)
	}
	save := func(value map[string]any, at time.Time) error {
		if state.SaveSubscription != nil {
			return state.SaveSubscription(value, at)
		}
		return nil
	}
	endpointID, _ := saved["endpointId"].(string)
	signingSecret, err := providers.TriggerSubscriptionSecret(ctx, req)
	if err != nil {
		return nil, err
	}
	createKey, _ := saved["createKey"].(string)

	if !providers.TriggerReconcileActive(req) {
		if endpointID == "" {
			found, err := e.findByURL(ctx, req, endpointURL)
			if err != nil {
				return nil, err
			}
			endpointID = found
		}
		if endpointID != "" {
			_, status, err := e.call(ctx, req, http.MethodDelete, "/v1/webhook_endpoints/"+url.PathEscape(endpointID), nil, "", nil)
			if err != nil && status != http.StatusNotFound {
				return nil, err
			}
		}
		if err := save(map[string]any{}, now.Add(30*24*time.Hour)); err != nil {
			return nil, err
		}
		return map[string]any{"outcome": "ready"}, nil
	}

	if endpointID == "" {
		found, err := e.findByURL(ctx, req, endpointURL)
		if err != nil {
			return nil, err
		}
		endpointID = found
	}
	if endpointID != "" && signingSecret == "" {
		createKey = providers.RandomUUID()
		if err := save(map[string]any{"endpointId": endpointID, "createKey": createKey}, now); err != nil {
			return nil, err
		}
		_, status, err := e.call(ctx, req, http.MethodDelete, "/v1/webhook_endpoints/"+url.PathEscape(endpointID), nil, "", nil)
		if err != nil && status != http.StatusNotFound {
			return nil, err
		}
		endpointID = ""
	}
	if endpointID == "" {
		if createKey == "" {
			// The callback nonce changes whenever a deleted subscription is
			// reactivated, so its idempotency key never collides with the
			// parameters of a previous activation.
			createKey = idempotencyKey
			if createKey == "" {
				createKey = requestKey
			}
		}
		if err := save(map[string]any{"createKey": createKey}, now); err != nil {
			return nil, err
		}
		data, _, err := e.call(ctx, req, http.MethodPost, "/v1/webhook_endpoints", nil, stripeCreateForm(endpointURL, config), map[string]string{
			"Idempotency-Key": createKey,
		})
		if err != nil {
			return nil, err
		}
		record, ok := providers.TriggerMap(data)
		id, idOK := record["id"].(string)
		secret, secretOK := record["secret"].(string)
		if !ok || !idOK || id == "" || !secretOK || secret == "" {
			return nil, contract.Errorf(contract.ErrProviderRequest, "Stripe endpoint response is missing its ID or signing secret.")
		}
		endpointID, signingSecret = id, secret
	}

	encrypted, err := crypt.EncryptString(ctx, signingSecret)
	if err != nil {
		return nil, err
	}
	subscription := map[string]any{"endpointId": endpointID, "secret": encrypted}
	if err := save(subscription, now); err != nil {
		return nil, err
	}
	_, status, err := e.call(ctx, req, http.MethodPost, "/v1/webhook_endpoints/"+url.PathEscape(endpointID), nil, stripeAlignForm(config), nil)
	if status == http.StatusNotFound {
		if err := save(map[string]any{"createKey": providers.RandomUUID()}, now.Add(time.Minute)); err != nil {
			return nil, err
		}
		return map[string]any{"outcome": "pending"}, nil
	}
	if err != nil {
		return nil, err
	}
	if err := save(subscription, now.Add(30*24*time.Hour)); err != nil {
		return nil, err
	}
	return map[string]any{"outcome": "ready"}, nil
}

func (e *StripeTriggerExecutor) findByURL(ctx context.Context, req contract.TriggerExecuteRequest, endpointURL string) (string, error) {
	after := ""
	for range 10 {
		query := url.Values{}
		query.Set("limit", "100")
		if after != "" {
			query.Set("starting_after", after)
		}
		data, _, err := e.call(ctx, req, http.MethodGet, "/v1/webhook_endpoints", query, "", nil)
		if err != nil {
			return "", err
		}
		page, ok := providers.TriggerMap(data)
		items, itemsOK := page["data"].([]any)
		if !ok || !itemsOK {
			return "", contract.Errorf(contract.ErrProviderRequest, "Stripe returned an invalid webhook endpoint page.")
		}
		for _, item := range items {
			record, ok := providers.TriggerMap(item)
			id, _ := record["id"].(string)
			if ok && record["url"] == endpointURL && id != "" {
				return id, nil
			}
		}
		if page["has_more"] != true || len(items) == 0 {
			return "", nil
		}
		last, _ := providers.TriggerMap(items[len(items)-1])
		lastID, _ := last["id"].(string)
		if lastID == "" {
			return "", contract.Errorf(contract.ErrProviderRequest, "Stripe webhook endpoint pagination did not advance.")
		}
		after = lastID
	}
	return "", nil
}

func (e *StripeTriggerExecutor) call(
	ctx context.Context, req contract.TriggerExecuteRequest, method, path string, query url.Values, form string, extra map[string]string,
) (any, int, error) {
	auth, secret, err := providers.ResolveAPIKeySecret(req.Credentials, "Stripe", providers.APIKeyHeader("Authorization", "Bearer "))
	if err != nil {
		return nil, 0, err
	}
	headers := map[string]string{auth.HeaderName: auth.HeaderValue, "accept": "application/json"}
	if form != "" {
		headers["content-type"] = "application/x-www-form-urlencoded"
	}
	for key, value := range extra {
		headers[key] = value
	}
	call := providers.ProviderCall{
		Method:  method,
		URL:     providers.ProviderURL(strings.TrimRight(e.baseURL, "/"), path, query),
		RawBody: form,
		Headers: headers,
	}
	raw, status, err := providers.DoProviderCall(ctx, e.client, call)
	if err != nil {
		return nil, status, providers.ProviderRedactAll(err, secret)
	}
	var data any
	if len(strings.TrimSpace(string(raw))) > 0 {
		parsed, parseErr := providers.ProviderJSONValue(raw)
		if parseErr != nil {
			if status >= 200 && status < 300 {
				return nil, status, providers.ProviderRedactAll(parseErr, secret)
			}
		} else {
			data = parsed
		}
	}
	if status >= 200 && status < 300 {
		return data, status, nil
	}
	return nil, status, providers.ProviderRedactAll(stripeTriggerStatusError(data, status, method), secret)
}

func stripeTriggerStatusError(data any, status int, method string) error {
	if status == http.StatusUnauthorized || status == http.StatusForbidden {
		return contract.Errorf(contract.ErrTriggerConnectionError, "Stripe %s rejected the Connection.", method)
	}
	if status == http.StatusBadRequest || status == http.StatusNotFound {
		message := ""
		if record, ok := providers.TriggerMap(data); ok {
			if errRecord, ok := providers.TriggerMap(record["error"]); ok {
				message, _ = errRecord["message"].(string)
			}
		}
		if message != "" {
			return contract.Errorf(contract.ErrInvalidInput, "Stripe %s rejected the subscription: %s", method, message)
		}
		return contract.Errorf(contract.ErrInvalidInput, "Stripe %s rejected the subscription.", method)
	}
	return contract.Errorf(contract.ErrProviderRequest, "Stripe %s failed with status %d.", method, status)
}

func (e *StripeTriggerExecutor) receive(ctx context.Context, req contract.TriggerExecuteRequest, _ *contract.TriggerState) (any, error) {
	secret, err := providers.TriggerSubscriptionSecret(ctx, req)
	if err != nil || secret == "" || !stripeValidSignature(
		providers.TriggerInputHeader(req, "stripe-signature"), secret, providers.TriggerInputRawBody(req), providers.TriggerNow(req),
	) {
		return providers.TriggerReceiveRespond(http.StatusNotFound), nil
	}
	payload, ok := providers.TriggerMap(req.Input["payload"])
	if !ok {
		return providers.TriggerReceiveIgnored("Stripe event body is missing."), nil
	}
	event, eventOK := payload["type"].(string)
	eventID, idOK := payload["id"].(string)
	if !eventOK || event == "" || !idOK || eventID == "" {
		return providers.TriggerReceiveIgnored("Stripe event identity is missing."), nil
	}
	events, _ := providers.TriggerStringList(providers.TriggerInputConfig(req)["events"])
	if !providers.TriggerContainsString(events, "*") && !providers.TriggerContainsString(events, event) {
		return providers.TriggerReceiveIgnored("Stripe event is not subscribed."), nil
	}
	return providers.TriggerReceiveEvent(eventID, map[string]any{
		"body":     payload,
		"event":    event,
		"eventId":  eventID,
		"livemode": payload["livemode"] == true,
	}), nil
}

func stripeValidSignature(header, secret string, body []byte, now time.Time) bool {
	if header == "" || secret == "" {
		return false
	}
	var timestamp string
	var signatures []string
	for _, part := range strings.Split(header, ",") {
		pair := strings.SplitN(strings.TrimSpace(part), "=", 2)
		if len(pair) != 2 {
			continue
		}
		switch pair[0] {
		case "t":
			timestamp = pair[1]
		case "v1":
			signatures = append(signatures, pair[1])
		}
	}
	if timestamp == "" {
		return false
	}
	for _, char := range timestamp {
		if char < '0' || char > '9' {
			return false
		}
	}
	seconds, err := strconv.ParseInt(timestamp, 10, 64)
	if err != nil {
		return false
	}
	delta := now.Unix() - seconds
	if delta < 0 {
		delta = -delta
	}
	if delta > stripeTriggerSignatureTolerance {
		return false
	}
	mac := hmac.New(sha256.New, []byte(secret))
	mac.Write([]byte(timestamp + "."))
	mac.Write(body)
	expected := mac.Sum(nil)
	for _, candidate := range signatures {
		decoded, err := hex.DecodeString(candidate)
		if err == nil && subtle.ConstantTimeCompare(decoded, expected) == 1 {
			return true
		}
	}
	return false
}
