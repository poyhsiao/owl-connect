package productivity

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"net/http"
	"net/url"
	"strings"

	"app/services/contract"
	"app/services/providers"
)

const pandadocWebhookEndpoint = "/public/v1/webhook-subscriptions"

// PandadocTriggerExecutor handles pandadoc.on_document_event operations.
type PandadocTriggerExecutor struct {
	client  *http.Client
	baseURL string
	trigger *providers.TriggerExecutor
}

func NewPandadocTriggerExecutor() *PandadocTriggerExecutor {
	executor := &PandadocTriggerExecutor{client: http.DefaultClient, baseURL: pandadocAPIBaseURL}
	executor.trigger = &providers.TriggerExecutor{
		Service:   "pandadoc",
		TriggerID: "pandadoc.on_document_event",
		Reconcile: executor.reconcile,
		Receive:   executor.receive,
	}
	return executor
}

func (e *PandadocTriggerExecutor) Execute(ctx context.Context, req contract.TriggerExecuteRequest) (any, error) {
	return e.trigger.Execute(ctx, req)
}

func (e *PandadocTriggerExecutor) reconcile(ctx context.Context, req contract.TriggerExecuteRequest, _ *contract.TriggerState) (any, error) {
	endpointURL, _ := req.Input["endpointUrl"].(string)
	return providers.ReconcileTriggerWebhook(ctx, req, providers.TriggerWebhookOperations{
		Find: func() ([]providers.TriggerManagedWebhook, error) {
			data, err := e.call(ctx, req, http.MethodGet, pandadocWebhookEndpoint, nil)
			if err != nil {
				return nil, err
			}
			page, ok := providers.TriggerMap(data)
			items, itemsOK := page["items"].([]any)
			if !ok || !itemsOK {
				return nil, pandadocTransient("PandaDoc returned an invalid webhook list.")
			}
			found := make([]providers.TriggerManagedWebhook, 0, len(items))
			for _, item := range items {
				record, ok := providers.TriggerMap(item)
				itemURL, urlOK := record["url"].(string)
				if !ok || !urlOK {
					return nil, pandadocTransient("PandaDoc returned an invalid webhook.")
				}
				if itemURL != endpointURL {
					continue
				}
				hook, err := pandadocWebhook(record)
				if err != nil {
					return nil, err
				}
				found = append(found, hook)
			}
			return found, nil
		},
		Create: func() (providers.TriggerManagedWebhook, error) {
			data, err := e.call(ctx, req, http.MethodPost, pandadocWebhookEndpoint, map[string]any{
				"name":     "OOMOL document status",
				"url":      endpointURL,
				"active":   true,
				"triggers": []string{"document_state_changed"},
				"payload":  []string{"metadata"},
			})
			if err != nil {
				return providers.TriggerManagedWebhook{}, err
			}
			return pandadocWebhook(data)
		},
		Align: func(id string) error {
			_, err := e.call(ctx, req, http.MethodPatch, pandadocWebhookEndpoint+"/"+url.PathEscape(id), map[string]any{
				"url":      endpointURL,
				"active":   true,
				"triggers": []string{"document_state_changed"},
				"payload":  []string{"metadata"},
			})
			return err
		},
		Remove: func(id string) error {
			_, err := e.call(ctx, req, http.MethodDelete, pandadocWebhookEndpoint+"/"+url.PathEscape(id), nil)
			return err
		},
	})
}

func (e *PandadocTriggerExecutor) call(ctx context.Context, req contract.TriggerExecuteRequest, method, path string, body any) (any, error) {
	auth, secret, err := providers.ResolveAPIKeySecret(req.Credentials, "PandaDoc", providers.APIKeyHeader("Authorization", "API-Key "))
	if err != nil {
		return nil, err
	}
	headers := map[string]string{auth.HeaderName: auth.HeaderValue, "accept": "application/json"}
	call := providers.ProviderCall{
		Method:  method,
		URL:     strings.TrimRight(e.baseURL, "/") + path,
		Headers: headers,
	}
	if body != nil {
		headers["content-type"] = "application/json"
		call.Body = body
	}
	raw, status, err := providers.DoProviderCall(ctx, e.client, call)
	if err != nil {
		return nil, providers.ProviderRedactAll(err, secret)
	}
	if status >= 200 && status < 300 {
		data, parseErr := providers.ProviderJSONValue(raw)
		if parseErr != nil {
			return nil, providers.ProviderRedactAll(parseErr, secret)
		}
		return data, nil
	}
	if method == http.MethodDelete && status == http.StatusNotFound {
		return nil, nil
	}
	return nil, providers.ProviderRedactAll(providers.TriggerWebhookRequestError(method, status), secret)
}

func pandadocWebhook(value any) (providers.TriggerManagedWebhook, error) {
	record, ok := providers.TriggerMap(value)
	id, _ := record["uuid"].(string)
	secret, _ := record["shared_key"].(string)
	if !ok || id == "" || secret == "" {
		return providers.TriggerManagedWebhook{}, pandadocTransient("PandaDoc returned an invalid webhook identity or shared key.")
	}
	return providers.TriggerManagedWebhook{ID: id, Secret: secret}, nil
}

func pandadocTransient(message string) error {
	return contract.Errorf(contract.ErrProviderRequest, "%s", message)
}

func (e *PandadocTriggerExecutor) receive(ctx context.Context, req contract.TriggerExecuteRequest, _ *contract.TriggerState) (any, error) {
	secret, err := providers.TriggerSubscriptionSecret(ctx, req)
	if err != nil || secret == "" {
		return providers.TriggerReceiveRespond(http.StatusServiceUnavailable), nil
	}
	if !providers.TriggerVerifyHMAC(providers.TriggerInputRawBody(req), providers.TriggerInputQuery(req, "signature"), secret, false) {
		return providers.TriggerReceiveRespond(http.StatusUnauthorized), nil
	}
	items, ok := req.Input["payload"].([]any)
	if !ok {
		return providers.TriggerReceiveRespond(http.StatusBadRequest), nil
	}
	completedOnly, _ := providers.TriggerInputConfig(req)["completedOnly"].(bool)
	events := make([]any, 0, len(items))
	identities := make([]string, 0, len(items))
	for _, raw := range items {
		item, ok := providers.TriggerMap(raw)
		if !ok || item["event"] != "document_state_changed" {
			continue
		}
		data, ok := providers.TriggerMap(item["data"])
		id, _ := data["id"].(string)
		status, statusOK := data["status"].(string)
		modified, _ := data["date_modified"].(string)
		if !ok || id == "" || !statusOK || modified == "" {
			return providers.TriggerReceiveRespond(http.StatusBadRequest), nil
		}
		if completedOnly && status != "document.completed" {
			continue
		}
		events = append(events, item)
		encoded, encodeErr := pandadocJSON([]any{id, status, modified})
		if encodeErr != nil {
			return providers.TriggerReceiveRespond(http.StatusBadRequest), nil
		}
		identities = append(identities, string(encoded))
	}
	if len(events) == 0 {
		return providers.TriggerReceiveIgnored("No matching document status changes."), nil
	}
	// Derive the deduplication identity from the signed body, not an unsigned
	// delivery header.
	digestInput, err := pandadocJSON(providers.TriggerSortedStrings(identities))
	if err != nil {
		return providers.TriggerReceiveRespond(http.StatusBadRequest), nil
	}
	sum := sha256.Sum256(digestInput)
	return providers.TriggerReceiveEvent(hex.EncodeToString(sum[:]), map[string]any{"events": events}), nil
}

// pandadocJSON mirrors JSON.stringify: no HTML escaping and no trailing newline.
func pandadocJSON(value any) ([]byte, error) {
	var buffer bytes.Buffer
	encoder := json.NewEncoder(&buffer)
	encoder.SetEscapeHTML(false)
	if err := encoder.Encode(value); err != nil {
		return nil, err
	}
	return bytes.TrimRight(buffer.Bytes(), "\n"), nil
}
