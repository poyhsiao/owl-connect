package comms

import (
	"context"
	"crypto/hmac"
	"crypto/sha256"
	"crypto/subtle"
	"encoding/base64"
	"net/http"
	"net/url"
	"strconv"
	"strings"

	"app/services/contract"
	"app/services/providers"
)

// ResendTriggerExecutor handles resend.on_email_event operations.
type ResendTriggerExecutor struct {
	client  *http.Client
	baseURL string
	trigger *providers.TriggerExecutor
}

func NewResendTriggerExecutor() *ResendTriggerExecutor {
	executor := &ResendTriggerExecutor{client: http.DefaultClient, baseURL: resendBaseURL}
	executor.trigger = &providers.TriggerExecutor{
		Service:   "resend",
		TriggerID: "resend.on_email_event",
		Reconcile: executor.reconcile,
		Receive:   executor.receive,
	}
	return executor
}

func (e *ResendTriggerExecutor) Execute(ctx context.Context, req contract.TriggerExecuteRequest) (any, error) {
	return e.trigger.Execute(ctx, req)
}

func (e *ResendTriggerExecutor) reconcile(ctx context.Context, req contract.TriggerExecuteRequest, _ *contract.TriggerState) (any, error) {
	config := providers.TriggerInputConfig(req)
	eventTypes, ok := providers.TriggerStringList(config["eventTypes"])
	if !ok || len(eventTypes) == 0 {
		return nil, contract.Errorf(contract.ErrInvalidInput, "eventTypes must be a non-empty array.")
	}
	endpointURL, _ := req.Input["endpointUrl"].(string)
	return providers.ReconcileTriggerWebhook(ctx, req, providers.TriggerWebhookOperations{
		Find: func() ([]providers.TriggerManagedWebhook, error) {
			return e.findWebhooks(ctx, req, endpointURL)
		},
		Create: func() (providers.TriggerManagedWebhook, error) {
			data, err := e.call(ctx, req, http.MethodPost, "/webhooks", nil, map[string]any{
				"endpoint": endpointURL,
				"events":   eventTypes,
			})
			if err != nil {
				return providers.TriggerManagedWebhook{}, err
			}
			return resendWebhook(data)
		},
		Align: func(id string) error {
			_, err := e.call(ctx, req, http.MethodPatch, "/webhooks/"+url.PathEscape(id), nil, map[string]any{
				"endpoint": endpointURL,
				"events":   eventTypes,
				"status":   "enabled",
			})
			return err
		},
		Remove: func(id string) error {
			_, err := e.call(ctx, req, http.MethodDelete, "/webhooks/"+url.PathEscape(id), nil, nil)
			return err
		},
	})
}

func (e *ResendTriggerExecutor) findWebhooks(ctx context.Context, req contract.TriggerExecuteRequest, endpointURL string) ([]providers.TriggerManagedWebhook, error) {
	var found []providers.TriggerManagedWebhook
	after := ""
	for range 100 {
		query := url.Values{}
		query.Set("limit", "100")
		if after != "" {
			query.Set("after", after)
		}
		data, err := e.call(ctx, req, http.MethodGet, "/webhooks", query, nil)
		if err != nil {
			return nil, err
		}
		record, ok := providers.TriggerMap(data)
		if !ok {
			return nil, resendTransient("Resend returned an invalid webhook page.")
		}
		items, itemsOK := record["data"].([]any)
		hasMore, moreOK := record["has_more"].(bool)
		if !itemsOK || !moreOK {
			return nil, resendTransient("Resend returned an invalid webhook page.")
		}
		for _, item := range items {
			hook, ok := providers.TriggerMap(item)
			id, _ := hook["id"].(string)
			endpoint, endpointOK := hook["endpoint"].(string)
			if !ok || id == "" || !endpointOK {
				return nil, resendTransient("Resend returned an invalid webhook.")
			}
			if endpoint != endpointURL {
				continue
			}
			detail, err := e.call(ctx, req, http.MethodGet, "/webhooks/"+url.PathEscape(id), nil, nil)
			if err != nil {
				return nil, err
			}
			managed, err := resendWebhook(detail)
			if err != nil {
				return nil, err
			}
			found = append(found, managed)
		}
		if !hasMore {
			return found, nil
		}
		last, _ := providers.TriggerMap(items[len(items)-1])
		lastID, _ := last["id"].(string)
		if lastID == "" || lastID == after {
			return nil, resendTransient("Resend webhook pagination did not advance.")
		}
		after = lastID
	}
	return nil, contract.Errorf(contract.ErrInvalidInput, "The Resend webhook list exceeds 10000 entries.")
}

func (e *ResendTriggerExecutor) call(ctx context.Context, req contract.TriggerExecuteRequest, method, path string, query url.Values, body any) (any, error) {
	auth, secret, err := providers.ResolveAPIKeySecret(req.Credentials, "Resend", providers.APIKeyHeader("Authorization", "Bearer "))
	if err != nil {
		return nil, err
	}
	headers := map[string]string{auth.HeaderName: auth.HeaderValue, "accept": "application/json"}
	call := providers.ProviderCall{
		Method:  method,
		URL:     providers.ProviderURL(strings.TrimRight(e.baseURL, "/"), path, query),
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

func resendWebhook(value any) (providers.TriggerManagedWebhook, error) {
	record, ok := providers.TriggerMap(value)
	id, _ := record["id"].(string)
	secret, _ := record["signing_secret"].(string)
	if !ok || id == "" || !strings.HasPrefix(secret, "whsec_") {
		return providers.TriggerManagedWebhook{}, resendTransient("Resend returned an invalid webhook identity or signing secret.")
	}
	decoded, err := base64.StdEncoding.DecodeString(secret[6:])
	if err != nil || len(decoded) == 0 {
		return providers.TriggerManagedWebhook{}, resendTransient("Resend returned an invalid webhook signing secret.")
	}
	return providers.TriggerManagedWebhook{ID: id, Secret: secret}, nil
}

func resendTransient(message string) error {
	return contract.Errorf(contract.ErrProviderRequest, "%s", message)
}

func (e *ResendTriggerExecutor) receive(ctx context.Context, req contract.TriggerExecuteRequest, _ *contract.TriggerState) (any, error) {
	secret, err := providers.TriggerSubscriptionSecret(ctx, req)
	if err != nil || secret == "" {
		return providers.TriggerReceiveRespond(http.StatusServiceUnavailable), nil
	}
	id := providers.TriggerInputHeader(req, "svix-id")
	timestamp := providers.TriggerInputHeader(req, "svix-timestamp")
	signatures := strings.Fields(providers.TriggerInputHeader(req, "svix-signature"))
	valid := false
	if id != "" && timestamp != "" {
		if issued, err := strconv.ParseInt(strings.TrimSpace(timestamp), 10, 64); err == nil {
			delta := providers.TriggerNow(req).Unix() - issued
			if delta < 0 {
				delta = -delta
			}
			if delta <= 300 {
				key, decodeErr := base64.StdEncoding.DecodeString(strings.TrimPrefix(secret, "whsec_"))
				if decodeErr == nil {
					for _, signature := range signatures {
						if resendValidSignature(key, id, timestamp, providers.TriggerInputRawBody(req), signature) {
							valid = true
							break
						}
					}
				}
			}
		}
	}
	if !valid {
		return providers.TriggerReceiveRespond(http.StatusUnauthorized), nil
	}
	payload, ok := providers.TriggerMap(req.Input["payload"])
	eventType, _ := payload["type"].(string)
	eventTypes, _ := providers.TriggerStringList(providers.TriggerInputConfig(req)["eventTypes"])
	if !ok || eventType == "" || !providers.TriggerContainsString(eventTypes, eventType) {
		return providers.TriggerReceiveIgnored("Resend event does not match."), nil
	}
	data, dataOK := providers.TriggerMap(payload["data"])
	emailID, _ := data["email_id"].(string)
	createdAt, createdAtOK := data["created_at"].(string)
	if !dataOK || emailID == "" || !createdAtOK {
		return providers.TriggerReceiveRespond(http.StatusBadRequest), nil
	}
	return providers.TriggerReceiveEvent(id, map[string]any{
		"event":      eventType,
		"deliveryId": id,
		"emailId":    emailID,
		"createdAt":  createdAt,
		"body":       data,
	}), nil
}

func resendValidSignature(key []byte, id, timestamp string, rawBody []byte, signature string) bool {
	if !strings.HasPrefix(signature, "v1,") {
		return false
	}
	candidate, err := base64.StdEncoding.DecodeString(signature[3:])
	if err != nil {
		return false
	}
	mac := hmac.New(sha256.New, key)
	mac.Write([]byte(id + "." + timestamp + "."))
	mac.Write(rawBody)
	return subtle.ConstantTimeCompare(candidate, mac.Sum(nil)) == 1
}
