package providers

import (
	"context"
	"encoding/json"
	"strings"
	"time"

	"app/models"
	"app/services/contract"
)

// TriggerExecutor implements contract.TriggerExecutor for triggers built on
// the shared source protocol, poll readers, or managed webhooks.
type TriggerExecutor struct {
	Service   string
	TriggerID string
	Source    contract.TriggerSource
	HooksFor  func(context.Context, contract.TriggerExecuteRequest) contract.TriggerSourceHooks
	Options   func(context.Context, contract.TriggerExecuteRequest) (any, error)
	Read      func(context.Context, contract.TriggerExecuteRequest) (any, error)
	Reconcile func(context.Context, contract.TriggerExecuteRequest, *contract.TriggerState) (any, error)
	Receive   func(context.Context, contract.TriggerExecuteRequest, *contract.TriggerState) (any, error)
	Resource  func(context.Context, contract.TriggerExecuteRequest, *contract.TriggerState) (any, error)
}

// TriggerReceiveDecoder is optionally implemented by a shared event source to
// decode and validate its normalized receive payload. The generic receive
// adapter owns only the cross-source protocol around it.
type TriggerReceiveDecoder interface {
	DecodeReceive(payload map[string]any) (string, map[string]any, error)
}

// DecodeSharedSourceReceive checks the fields common to every normalized
// source event and returns the dedupe key. Each source supplies its own
// invalid-payload error message.
func DecodeSharedSourceReceive(payload map[string]any, invalidMessage string) (string, map[string]any, error) {
	deliveryID, _ := payload["deliveryId"].(string)
	_, bodyOK := TriggerMap(payload["body"])
	if deliveryID == "" || !bodyOK {
		return "", nil, contract.Errorf(contract.ErrInvalidInput, "%s", invalidMessage)
	}
	return deliveryID, payload, nil
}

// SupportsTriggerOperation reports whether the executor implements op.
func (e *TriggerExecutor) SupportsTriggerOperation(op models.TriggerOperation) bool {
	switch op {
	case models.TriggerSource:
		return e.Source != nil
	case models.TriggerOptions:
		return e.Options != nil
	case models.TriggerRead:
		return e.Read != nil
	case models.TriggerReconcile:
		return e.Reconcile != nil
	case models.TriggerReceive:
		return e.Receive != nil || e.Source != nil
	case models.TriggerResource:
		return e.Resource != nil
	}
	return false
}

// Execute dispatches one trigger operation to the configured handler.
func (e *TriggerExecutor) Execute(ctx context.Context, req contract.TriggerExecuteRequest) (any, error) {
	if e.TriggerID != "" && req.TriggerID != "" && e.TriggerID != req.TriggerID {
		return nil, contract.Errorf(contract.ErrTriggerOperationNotFound, "Trigger %s is not supported.", req.TriggerID)
	}
	now := req.Now
	if now.IsZero() {
		now = time.Now()
	}
	req.Now = now
	switch req.Operation {
	case models.TriggerSource:
		request := sourceRequestInput(req.Input)
		var hooks contract.TriggerSourceHooks
		if e.HooksFor != nil {
			hooks = e.HooksFor(ctx, req)
		}
		return ExecuteTriggerSourceOperation(ctx, e.Source, request, TriggerAccountID(req), now, hooks)
	case models.TriggerOptions:
		if e.Options != nil {
			return e.Options(ctx, req)
		}
		return nil, contract.Errorf(contract.ErrInvalidInput, "This Trigger has no options for the selected field.")
	case models.TriggerRead:
		if e.Read != nil {
			return e.Read(ctx, req)
		}
		return nil, contract.Errorf(contract.ErrInvalidInput, "This Trigger cannot be read.")
	case models.TriggerReconcile:
		if e.Reconcile != nil {
			return e.Reconcile(ctx, req, req.State)
		}
		if e.Source != nil {
			return nil, contract.Errorf(contract.ErrInvalidInput, "This deployment does not support shared %s event sources.", e.Source.Kind())
		}
		return nil, contract.Errorf(contract.ErrInvalidInput, "This Trigger has no remote webhook.")
	case models.TriggerReceive:
		if e.Receive != nil {
			return e.Receive(ctx, req, req.State)
		}
		if e.Source != nil {
			return e.sharedSourceReceive(req)
		}
		return nil, contract.Errorf(contract.ErrInvalidInput, "This Trigger has no shared event source.")
	case models.TriggerResource:
		if e.Resource != nil {
			return e.Resource(ctx, req, req.State)
		}
		return nil, contract.Errorf(contract.ErrInvalidInput, "This Trigger has no shared resource.")
	default:
		return nil, contract.Errorf(contract.ErrTriggerOperationNotFound, "Trigger operation %q is not supported.", req.Operation)
	}
}

func sourceRequestInput(input map[string]any) map[string]any {
	if input == nil {
		return nil
	}
	if inner, ok := TriggerMap(input["request"]); ok {
		return inner
	}
	return input
}

func (e *TriggerExecutor) sharedSourceReceive(req contract.TriggerExecuteRequest) (any, error) {
	config, _ := TriggerMap(req.Input["config"])
	eventSourceID, _ := req.Input["eventSourceId"].(string)
	configured, _ := config["sourceId"].(string)
	if configured != "" && eventSourceID != configured {
		return map[string]any{"outcome": "respond", "status": 404, "body": "", "contentType": "text/plain"}, nil
	}
	payload, ok := TriggerMap(req.Input["payload"])
	if !ok {
		if raw, isString := req.Input["rawBody"].(string); isString && raw != "" {
			var decoded map[string]any
			if json.Unmarshal([]byte(raw), &decoded) == nil {
				payload, ok = decoded, true
			}
		}
	}
	if !ok {
		payload = nil
	}
	decoder, ok := e.Source.(TriggerReceiveDecoder)
	if !ok {
		return nil, contract.Errorf(contract.ErrInvalidInput, "This Trigger has no shared event source decoder.")
	}
	dedupeKey, outputs, err := decoder.DecodeReceive(payload)
	if err != nil {
		return nil, err
	}
	return map[string]any{"outcome": "event", "dedupeKey": dedupeKey, "outputs": outputs}, nil
}

// TriggerAccountID returns the provider account identity of the resolved
// connection, falling back to common credential fields.
func TriggerAccountID(req contract.TriggerExecuteRequest) string {
	if strings.TrimSpace(req.ProviderAccountID) != "" {
		return strings.TrimSpace(req.ProviderAccountID)
	}
	if strings.TrimSpace(req.Credentials) == "" {
		return ""
	}
	var payload map[string]any
	if err := json.Unmarshal([]byte(req.Credentials), &payload); err != nil {
		return ""
	}
	for _, key := range []string{"providerAccountId", "accountId", "appId", "userId", "teamId", "workspaceId", "workspace_id", "id"} {
		if value, ok := payload[key].(string); ok && strings.TrimSpace(value) != "" {
			return strings.TrimSpace(value)
		}
	}
	if profile, ok := TriggerMap(payload["profile"]); ok {
		for _, key := range []string{"accountId", "id"} {
			if value, ok := profile[key].(string); ok && strings.TrimSpace(value) != "" {
				return strings.TrimSpace(value)
			}
		}
	}
	return ""
}

// TriggerNow returns req.Now or the current time.
func TriggerNow(req contract.TriggerExecuteRequest) time.Time {
	if !req.Now.IsZero() {
		return req.Now
	}
	return time.Now()
}
