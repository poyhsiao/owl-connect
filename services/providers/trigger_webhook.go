package providers

import (
	"context"
	"errors"
	"fmt"
	"sort"
	"strings"
	"time"

	"go.laravel.com/crypt"

	"app/services/contract"
)

// TriggerManagedWebhook is one remote webhook identity and its signing secret.
// Secret is encrypted before it is saved in the subscription state; leave it
// empty when the provider already stores the secret elsewhere.
type TriggerManagedWebhook struct {
	ID     string
	Secret string
}

// TriggerWebhookOperations are the provider-specific webhook calls wrapped by
// ReconcileTriggerWebhook. The provider owns transport and response
// validation; this helper owns the idempotent lifecycle.
type TriggerWebhookOperations struct {
	Find   func() ([]TriggerManagedWebhook, error)
	Create func() (TriggerManagedWebhook, error)
	Remove func(id string) error
	Align  func(id string) error
	// Extras are persisted beside hookId and secret on the active path.
	Extras map[string]any
}

// TriggerReconcileActive reads the active flag of a reconcile request; absent
// means active, matching the reference reconcile context.
func TriggerReconcileActive(req contract.TriggerExecuteRequest) bool {
	if value, ok := req.Input["active"].(bool); ok {
		return value
	}
	return true
}

// TriggerWebhookRequestError classifies a failed webhook API response like the
// reference managed-webhook helper: 4xx other than 429 is a definite provider
// rejection (permanent); 5xx, 429 and transport failures are uncertain.
func TriggerWebhookRequestError(method string, status int) error {
	message := fmt.Sprintf("Webhook %s request failed (HTTP %d). Check resource access and webhook permissions.", method, status)
	if status >= 400 && status < 500 && status != 429 {
		return contract.Errorf(contract.ErrInvalidInput, "%s", message)
	}
	return contract.Errorf(contract.ErrProviderRequest, "%s", message)
}

// TriggerPermanentError reports whether err is a definite provider rejection
// (contract.ErrInvalidInput) rather than an uncertain failure.
func TriggerPermanentError(err error) bool {
	var runtimeErr *contract.RuntimeError
	return errors.As(err, &runtimeErr) && runtimeErr.Code == contract.ErrInvalidInput.Code
}

// ReconcileTriggerWebhook implements the reference reconcileManagedWebhook:
// find one remote webhook or create it, refuse duplicates and an uncertain
// creation, optionally align it, stamp the subscription, and remove it on
// deactivation.
func ReconcileTriggerWebhook(ctx context.Context, req contract.TriggerExecuteRequest, ops TriggerWebhookOperations) (any, error) {
	state := req.State
	if state == nil {
		return nil, contract.Errorf(contract.ErrInvalidInput, "Webhook subscription state is missing.")
	}
	now := TriggerNow(req)
	saved := map[string]any{}
	if state.Subscription != nil {
		saved = TriggerCloneMap(state.Subscription)
	}
	save := func(value map[string]any, at time.Time) error {
		if state.SaveSubscription != nil {
			return state.SaveSubscription(value, at)
		}
		return nil
	}
	matches, err := ops.Find()
	if err != nil {
		return nil, err
	}
	// A provider's Find may recover an orphan and persist cleared state;
	// reload the snapshot so uncertainty checks see the recovered state.
	saved = map[string]any{}
	if state.Subscription != nil {
		saved = TriggerCloneMap(state.Subscription)
	}
	if len(matches) > 1 {
		return nil, contract.Errorf(contract.ErrInvalidInput, "Multiple webhooks match this subscription. Remove duplicates before retrying.")
	}
	var hook *TriggerManagedWebhook
	if len(matches) == 1 {
		hook = &matches[0]
	}
	if !TriggerReconcileActive(req) {
		if hook != nil {
			if err := ops.Remove(hook.ID); err != nil {
				return nil, err
			}
		} else if saved["creating"] == true {
			return nil, contract.Errorf(contract.ErrTriggerSubscriptionUncertain, "Webhook creation has an uncertain outcome. Verify the remote subscription before cleanup.")
		}
		if err := save(map[string]any{}, now.Add(24*time.Hour)); err != nil {
			return nil, err
		}
		return map[string]any{"outcome": "ready"}, nil
	}
	if hook == nil {
		if saved["creating"] == true {
			return nil, contract.Errorf(contract.ErrTriggerSubscriptionUncertain, "Webhook creation has an uncertain outcome. Verify the remote subscription before retrying.")
		}
		if err := save(map[string]any{"creating": true}, now); err != nil {
			return nil, err
		}
		created, err := ops.Create()
		if err != nil {
			// A definite rejection did not create a resource; transport and
			// malformed-response errors remain uncertain.
			if TriggerPermanentError(err) {
				_ = save(map[string]any{}, now)
			}
			return nil, err
		}
		hook = &created
	}
	subscription := map[string]any{"hookId": hook.ID}
	if hook.Secret != "" {
		// Webhook signing secrets are credentials and must be ciphertext at rest.
		encrypted, err := crypt.EncryptString(ctx, hook.Secret)
		if err != nil {
			return nil, err
		}
		subscription["secret"] = encrypted
	}
	for key, value := range ops.Extras {
		subscription[key] = value
	}
	if err := save(subscription, now); err != nil {
		return nil, err
	}
	if ops.Align != nil {
		if err := ops.Align(hook.ID); err != nil {
			return nil, err
		}
	}
	if err := save(subscription, now.Add(24*time.Hour)); err != nil {
		return nil, err
	}
	return map[string]any{"outcome": "ready"}, nil
}

// TriggerInputStringMap reads a string map from one receive/reconcile input
// entry (map[string]string or decoded JSON map[string]any), lower-casing keys.
func TriggerInputStringMap(req contract.TriggerExecuteRequest, key string) map[string]string {
	switch typed := req.Input[key].(type) {
	case map[string]string:
		out := make(map[string]string, len(typed))
		for name, value := range typed {
			out[strings.ToLower(name)] = value
		}
		return out
	case map[string]any:
		out := make(map[string]string, len(typed))
		for name, raw := range typed {
			if value, ok := raw.(string); ok {
				out[strings.ToLower(name)] = value
			}
		}
		return out
	}
	return nil
}

// TriggerInputHeader reads one header from the receive input; names are
// case-insensitive.
func TriggerInputHeader(req contract.TriggerExecuteRequest, name string) string {
	return TriggerInputStringMap(req, "headers")[strings.ToLower(name)]
}

// TriggerInputQuery reads one query parameter from the receive input.
func TriggerInputQuery(req contract.TriggerExecuteRequest, name string) string {
	return TriggerInputStringMap(req, "query")[strings.ToLower(name)]
}

// TriggerInputRawBody returns the raw webhook body of a receive request.
func TriggerInputRawBody(req contract.TriggerExecuteRequest) []byte {
	raw, _ := req.Input["rawBody"].(string)
	return []byte(raw)
}

// TriggerInputConfig reads the trigger configuration map of a request.
func TriggerInputConfig(req contract.TriggerExecuteRequest) map[string]any {
	config, _ := TriggerMap(req.Input["config"])
	if config == nil {
		return map[string]any{}
	}
	return config
}

// TriggerSubscriptionSecret decrypts the saved webhook signing secret from the
// subscription state; it returns "" when no secret was stored yet. Secrets
// persisted before encryption was introduced are plaintext, so a value that is
// not an encrypted payload is returned as-is; reconciliation rewrites it as
// ciphertext.
func TriggerSubscriptionSecret(ctx context.Context, req contract.TriggerExecuteRequest) (string, error) {
	if req.State == nil || req.State.Subscription == nil {
		return "", nil
	}
	stored, _ := req.State.Subscription["secret"].(string)
	if stored == "" {
		return "", nil
	}
	secret, err := crypt.DecryptString(ctx, stored)
	if err != nil {
		if errors.Is(err, crypt.ErrInvalidPayload) {
			return stored, nil
		}
		return "", err
	}
	return secret, nil
}

// TriggerSubscriptionString reads one string from the saved subscription
// state.
func TriggerSubscriptionString(req contract.TriggerExecuteRequest, key string) string {
	if req.State == nil || req.State.Subscription == nil {
		return ""
	}
	value, _ := req.State.Subscription[key].(string)
	return value
}

// TriggerReceiveRespond builds a receive outcome asking the caller to return a
// plain-text HTTP response.
func TriggerReceiveRespond(status int) map[string]any {
	return map[string]any{"outcome": "respond", "status": status, "body": "", "contentType": "text/plain"}
}

// TriggerReceiveIgnored builds a receive outcome ignoring the delivery.
func TriggerReceiveIgnored(reason string) map[string]any {
	return map[string]any{"outcome": "ignored", "reason": reason}
}

// TriggerReceiveEvent builds a receive event outcome; an empty dedupeKey is
// omitted.
func TriggerReceiveEvent(dedupeKey string, outputs map[string]any) map[string]any {
	outcome := map[string]any{"outcome": "event", "outputs": outputs}
	if dedupeKey != "" {
		outcome["dedupeKey"] = dedupeKey
	}
	return outcome
}

// TriggerSortedStrings returns a sorted copy of values.
func TriggerSortedStrings(values []string) []string {
	out := append([]string(nil), values...)
	sort.Strings(out)
	return out
}
