package comms

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"net/http"
	"net/url"
	"strings"
	"time"

	"go.laravel.com/crypt"

	"app/services/contract"
	"app/services/providers"
)

const zendeskWebhooksEndpoint = "/api/v2/webhooks"

const zendeskSignatureTolerance = 5 * time.Minute

// ZendeskTriggerExecutor handles zendesk.on_event operations.
type ZendeskTriggerExecutor struct {
	client  *http.Client
	baseURL string
	trigger *providers.TriggerExecutor
}

func NewZendeskTriggerExecutor() *ZendeskTriggerExecutor {
	executor := &ZendeskTriggerExecutor{client: http.DefaultClient, baseURL: zendeskAPIBaseURL}
	executor.trigger = &providers.TriggerExecutor{
		Service:   "zendesk",
		TriggerID: "zendesk.on_event",
		Reconcile: executor.reconcile,
		Receive:   executor.receive,
	}
	return executor
}

func (e *ZendeskTriggerExecutor) Execute(ctx context.Context, req contract.TriggerExecuteRequest) (any, error) {
	return e.trigger.Execute(ctx, req)
}

type zendeskTriggerConnection struct {
	authorization string
	baseURL       string
	secrets       []string
}

// zendeskTriggerCredentialValues flattens the string fields of a raw
// credential payload (top level plus nested values/metadata) the way the
// OAuth credential Extra map is read below.
func zendeskTriggerCredentialValues(raw map[string]any) map[string]string {
	values := map[string]string{}
	for key, value := range raw {
		if text, ok := value.(string); ok {
			values[key] = text
		}
	}
	for _, key := range []string{"values", "metadata"} {
		if nested, ok := raw[key].(map[string]any); ok {
			for nestedKey, text := range nested {
				if value, ok := text.(string); ok {
					values[nestedKey] = value
				}
			}
		}
	}
	return values
}

func (e *ZendeskTriggerExecutor) connection(ctx context.Context, req contract.TriggerExecuteRequest) (zendeskTriggerConnection, error) {
	// API-token connections carry apiKey (+email/subdomain) instead of OAuth
	// credentials; Zendesk authenticates them with Basic <email>/token.
	var raw map[string]any
	if err := json.Unmarshal([]byte(req.Credentials), &raw); err == nil && raw != nil {
		if apiKey, _ := raw["apiKey"].(string); strings.TrimSpace(apiKey) != "" {
			if accessToken, _ := raw["accessToken"].(string); strings.TrimSpace(accessToken) == "" {
				values := zendeskTriggerCredentialValues(raw)
				email := strings.TrimSpace(values["email"])
				if email == "" {
					return zendeskTriggerConnection{}, contract.Errorf(contract.ErrCredentialInvalid, "The Zendesk Connection credential needs an email for API token authentication.")
				}
				encoded := base64.StdEncoding.EncodeToString([]byte(email + "/token:" + strings.TrimSpace(apiKey)))
				return zendeskTriggerConnection{authorization: "Basic " + encoded, baseURL: zendeskBaseURL(values, e.baseURL), secrets: []string{strings.TrimSpace(apiKey)}}, nil
			}
		}
	}
	credential, err := providers.ReadOAuth2Credential(req.Credentials, "Zendesk")
	if err != nil {
		return zendeskTriggerConnection{}, err
	}
	tokenEndpoint := ""
	if credential.TokenURL != "" {
		tokenEndpoint = credential.TokenURL
	}
	token, err := providers.OAuth2AccessToken(ctx, e.client, "Zendesk", providers.OAuth2TokenExchange{
		URL:        tokenEndpoint,
		AuthMethod: "form",
		GrantType:  "client_credentials",
	}, credential)
	if err != nil {
		return zendeskTriggerConnection{}, err
	}
	values := map[string]string{}
	for key, value := range credential.Extra {
		if text, ok := value.(string); ok {
			values[key] = text
		}
	}
	for _, key := range []string{"values", "metadata"} {
		if nested, ok := credential.Extra[key].(map[string]any); ok {
			for nestedKey, text := range nested {
				if value, ok := text.(string); ok {
					values[nestedKey] = value
				}
			}
		}
	}
	secrets := append(append([]string(nil), credential.Secrets()...), token)
	return zendeskTriggerConnection{authorization: "Bearer " + token, baseURL: zendeskBaseURL(values, e.baseURL), secrets: secrets}, nil
}

func zendeskTriggerSuccess(status int, operation string) error {
	if status >= 200 && status < 300 {
		return nil
	}
	if status == http.StatusUnauthorized || status == http.StatusForbidden {
		return contract.Errorf(contract.ErrTriggerConnectionError, "Zendesk %s rejected the Connection.", operation)
	}
	if status == http.StatusBadRequest || status == http.StatusNotFound || status == http.StatusUnprocessableEntity {
		return contract.Errorf(contract.ErrInvalidInput, "Zendesk %s rejected the subscription.", operation)
	}
	return contract.Errorf(contract.ErrProviderRequest, "Zendesk %s failed with status %d.", operation, status)
}

func (e *ZendeskTriggerExecutor) call(ctx context.Context, req contract.TriggerExecuteRequest, operation, method, path string, query url.Values, body any) (any, int, error) {
	conn, err := e.connection(ctx, req)
	if err != nil {
		return nil, 0, err
	}
	headers := map[string]string{"accept": "application/json", "authorization": conn.authorization}
	call := providers.ProviderCall{
		Method:  method,
		URL:     providers.ProviderURL(strings.TrimRight(conn.baseURL, "/"), path, query),
		Headers: headers,
	}
	if body != nil {
		headers["content-type"] = "application/json"
		call.Body = body
	}
	raw, status, err := providers.DoProviderCall(ctx, e.client, call)
	if err != nil {
		return nil, status, providers.ProviderRedactAll(contract.Errorf(contract.ErrProviderRequest, "Zendesk %s request failed.", operation), conn.secrets...)
	}
	var data any
	if len(strings.TrimSpace(string(raw))) > 0 {
		parsed, parseErr := providers.ProviderJSONValue(raw)
		if parseErr != nil {
			if status >= 200 && status < 300 {
				return nil, status, providers.ProviderRedactAll(parseErr, conn.secrets...)
			}
		} else {
			data = parsed
		}
	}
	return data, status, nil
}

func zendeskWebhookName(endpointURL string) string {
	return "open-flow-" + endpointURL[strings.LastIndex(endpointURL, "/")+1:]
}

func zendeskDesired(endpointURL string, events []string) map[string]any {
	seen := map[string]bool{}
	subscriptions := []string{}
	for _, event := range events {
		if !seen[event] {
			seen[event] = true
			subscriptions = append(subscriptions, event)
		}
	}
	return map[string]any{
		"webhook": map[string]any{
			"description":    "Managed by Open Flow. Do not edit.",
			"endpoint":       endpointURL,
			"http_method":    "POST",
			"name":           zendeskWebhookName(endpointURL),
			"request_format": "json",
			"status":         "active",
			"subscriptions":  subscriptions,
		},
	}
}

func (e *ZendeskTriggerExecutor) findByEndpoint(ctx context.Context, req contract.TriggerExecuteRequest, endpointURL string) ([]string, error) {
	matches := []string{}
	after := ""
	for page := 0; page < 10; page++ {
		query := url.Values{}
		query.Set("filter[name_contains]", zendeskWebhookName(endpointURL))
		query.Set("page[size]", "100")
		if after != "" {
			query.Set("page[after]", after)
		}
		data, status, err := e.call(ctx, req, "webhook list", http.MethodGet, zendeskWebhooksEndpoint, query, nil)
		if err != nil {
			return nil, err
		}
		if err := zendeskTriggerSuccess(status, "webhook list"); err != nil {
			return nil, err
		}
		listing, _ := providers.TriggerMap(data)
		// Matches the reference: a missing or malformed list reads as no matches.
		if items, ok := listing["webhooks"].([]any); ok {
			for _, item := range items {
				record, recordOK := providers.TriggerMap(item)
				id, idOK := record["id"].(string)
				if recordOK && record["endpoint"] == endpointURL && idOK {
					matches = append(matches, id)
				}
			}
		}
		meta, _ := providers.TriggerMap(listing["meta"])
		cursor, cursorOK := meta["after_cursor"].(string)
		if meta["has_more"] != true || !cursorOK {
			return matches, nil
		}
		after = cursor
	}
	return matches, nil
}

func (e *ZendeskTriggerExecutor) remove(ctx context.Context, req contract.TriggerExecuteRequest, webhookID string) error {
	_, status, err := e.call(ctx, req, "webhook delete", http.MethodDelete, zendeskWebhooksEndpoint+"/"+url.PathEscape(webhookID), nil, nil)
	if err != nil {
		return err
	}
	if status != http.StatusNotFound {
		return zendeskTriggerSuccess(status, "webhook delete")
	}
	return nil
}

func (e *ZendeskTriggerExecutor) readSigningSecret(ctx context.Context, req contract.TriggerExecuteRequest, webhookID string) (string, error) {
	data, status, err := e.call(ctx, req, "webhook signing secret", http.MethodGet, zendeskWebhooksEndpoint+"/"+url.PathEscape(webhookID)+"/signing_secret", nil, nil)
	if err != nil {
		return "", err
	}
	if err := zendeskTriggerSuccess(status, "webhook signing secret"); err != nil {
		return "", err
	}
	record, _ := providers.TriggerMap(data)
	secretRecord, _ := providers.TriggerMap(record["signing_secret"])
	secret, _ := secretRecord["secret"].(string)
	if secret == "" {
		return "", contract.Errorf(contract.ErrProviderRequest, "Zendesk webhook signing secret response is invalid.")
	}
	return secret, nil
}

func (e *ZendeskTriggerExecutor) reconcile(ctx context.Context, req contract.TriggerExecuteRequest, state *contract.TriggerState) (any, error) {
	if state == nil {
		return nil, contract.Errorf(contract.ErrInvalidInput, "Zendesk Integration state is missing.")
	}
	endpointURL, _ := req.Input["endpointUrl"].(string)
	events, _ := providers.TriggerStringList(providers.TriggerInputConfig(req)["events"])
	now := providers.TriggerNow(req)
	later := now.Add(30 * 24 * time.Hour)
	save := func(value map[string]any, at time.Time) error {
		if state.SaveSubscription != nil {
			return state.SaveSubscription(value, at)
		}
		return nil
	}
	listed, err := e.findByEndpoint(ctx, req, endpointURL)
	if err != nil {
		return nil, err
	}
	known := ""
	if state.Subscription != nil {
		known, _ = state.Subscription["webhookId"].(string)
	}
	if !providers.TriggerReconcileActive(req) {
		ids := listed
		if known != "" {
			ids = []string{}
			seen := map[string]bool{}
			for _, id := range append([]string{known}, listed...) {
				if !seen[id] {
					seen[id] = true
					ids = append(ids, id)
				}
			}
		}
		for _, id := range ids {
			if err := e.remove(ctx, req, id); err != nil {
				return nil, err
			}
		}
		if err := save(map[string]any{}, later); err != nil {
			return nil, err
		}
		return map[string]any{"outcome": "ready"}, nil
	}
	webhookID := known
	if webhookID == "" && len(listed) > 0 {
		webhookID = listed[0]
	}
	desired := zendeskDesired(endpointURL, events)
	if webhookID == "" {
		data, status, err := e.call(ctx, req, "webhook create", http.MethodPost, zendeskWebhooksEndpoint, nil, desired)
		if err != nil {
			return nil, err
		}
		if err := zendeskTriggerSuccess(status, "webhook create"); err != nil {
			return nil, err
		}
		record, _ := providers.TriggerMap(data)
		webhook, _ := providers.TriggerMap(record["webhook"])
		id, idOK := webhook["id"].(string)
		if !idOK {
			return nil, contract.Errorf(contract.ErrProviderRequest, "Zendesk webhook response is missing its ID.")
		}
		webhookID = id
	} else {
		_, status, err := e.call(ctx, req, "webhook update", http.MethodPut, zendeskWebhooksEndpoint+"/"+url.PathEscape(webhookID), nil, desired)
		if err != nil {
			return nil, err
		}
		if status == http.StatusNotFound {
			if err := save(map[string]any{}, now); err != nil {
				return nil, err
			}
			return map[string]any{"outcome": "pending"}, nil
		}
		if err := zendeskTriggerSuccess(status, "webhook update"); err != nil {
			return nil, err
		}
	}
	merged := map[string]any{}
	if state.Subscription != nil {
		merged = providers.TriggerCloneMap(state.Subscription)
	}
	merged["webhookId"] = webhookID
	if err := save(merged, now); err != nil {
		return nil, err
	}
	for _, duplicate := range listed {
		if duplicate != webhookID {
			if err := e.remove(ctx, req, duplicate); err != nil {
				return nil, err
			}
		}
	}
	secret, err := e.readSigningSecret(ctx, req, webhookID)
	if err != nil {
		return nil, err
	}
	encrypted, err := crypt.EncryptString(ctx, secret)
	if err != nil {
		return nil, err
	}
	if err := save(map[string]any{"secret": encrypted, "webhookId": webhookID}, later); err != nil {
		return nil, err
	}
	return map[string]any{"outcome": "ready"}, nil
}

func zendeskParseTimestamp(value string) (time.Time, bool) {
	for _, layout := range []string{time.RFC3339Nano, time.RFC1123, "2006-01-02T15:04:05.000Z07:00"} {
		if parsed, err := time.Parse(layout, value); err == nil {
			return parsed, true
		}
	}
	return time.Time{}, false
}

func (e *ZendeskTriggerExecutor) receive(ctx context.Context, req contract.TriggerExecuteRequest, _ *contract.TriggerState) (any, error) {
	secret, err := providers.TriggerSubscriptionSecret(ctx, req)
	if err != nil {
		return nil, err
	}
	timestamp := providers.TriggerInputHeader(req, "x-zendesk-webhook-signature-timestamp")
	signedAt, timeOK := zendeskParseTimestamp(timestamp)
	valid := secret != "" && timestamp != "" && timeOK &&
		providers.TriggerNow(req).Sub(signedAt) <= zendeskSignatureTolerance &&
		signedAt.Sub(providers.TriggerNow(req)) <= zendeskSignatureTolerance &&
		providers.TriggerVerifyBase64HMAC(append([]byte(timestamp), providers.TriggerInputRawBody(req)...), providers.TriggerInputHeader(req, "x-zendesk-webhook-signature"), secret)
	if !valid {
		return providers.TriggerReceiveRespond(http.StatusNotFound), nil
	}
	payload, ok := providers.TriggerMap(req.Input["payload"])
	if !ok {
		return providers.TriggerReceiveIgnored("Zendesk event body is missing."), nil
	}
	event, _ := payload["type"].(string)
	if event == "" {
		return providers.TriggerReceiveIgnored("Zendesk event type is missing."), nil
	}
	events, _ := providers.TriggerStringList(providers.TriggerInputConfig(req)["events"])
	if !providers.TriggerContainsString(events, event) {
		return providers.TriggerReceiveIgnored("Zendesk event is not subscribed."), nil
	}
	deliveryID, _ := payload["id"].(string)
	outputs := map[string]any{
		"body":       payload,
		"deliveryId": deliveryID,
		"event":      event,
	}
	if subject, ok := payload["subject"].(string); ok {
		outputs["subject"] = subject
	}
	return providers.TriggerReceiveEvent(deliveryID, outputs), nil
}
