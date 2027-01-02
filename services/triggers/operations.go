package triggers

import (
	"bytes"
	"context"
	"crypto/rand"
	"encoding/base64"
	"encoding/json"
	"net/url"
	"strings"
	"time"

	"go.laravel.com/db"
	"go.laravel.com/model"

	"app/models"
	"app/services/contract"
	"app/services/runs"
	"app/services/runtime"
)

// OperationRequest is one /v1/providers/{service}/triggers/{triggerId}/execute
// call. It mirrors the reference trigger operation request shape.
type OperationRequest struct {
	Operation      string
	Config         map[string]any
	Field          string
	Checkpoint     any
	Request        map[string]any
	RequestKey     string
	EndpointURL    string
	Active         *bool
	SubscriptionID string
	Method         string
	Headers        map[string]string
	Query          map[string]string
	RawBody        string
	Admit          bool
	Current        bool
	EventSourceID  string
	Payload        map[string]any
	Connection     string
	ConnectionID   int64
}

var errLeaseExpired = &contract.RuntimeError{Code: "invalid_input", Status: 409, Message: "Trigger subscription lease expired"}

// Trigger lifecycle errors (ADR-0006 wire vocabulary).
var (
	ErrTriggerAbandoned       = contract.ErrTriggerAbandoned
	ErrTriggerConnectionError = contract.ErrTriggerConnectionError
)

// ExecuteOperation runs one provider trigger operation under a Runtime Token.
// Stateful operations persist their subscription in the triggers table.
func (s *Service) ExecuteOperation(ctx context.Context, token *models.RuntimeToken, service, triggerID string, req OperationRequest) (any, error) {
	ctx = contract.EnsureNetworkPolicy(ctx)
	if token == nil {
		return nil, contract.Errorf(contract.ErrPolicyDenied, "A runtime token is required to execute a trigger.")
	}
	def, provider, ok := s.Catalog.Trigger(triggerID)
	if !ok || provider.Service != service {
		return nil, contract.Errorf(ErrTriggerNotFound, "Trigger %s does not exist.", triggerID)
	}
	scope, err := runtime.ScopeFor(ctx, token)
	if err != nil {
		return nil, err
	}
	if err := scope.CheckTrigger(def.ID); err != nil {
		return nil, err
	}
	if provider.TriggerExecutor == nil {
		return nil, &contract.RuntimeError{Code: "executor_unavailable", Status: 502, Message: "Provider " + provider.Service + " has no trigger executor."}
	}
	op := models.TriggerOperation(req.Operation)
	switch op {
	case models.TriggerSource, models.TriggerOptions, models.TriggerRead, models.TriggerReconcile, models.TriggerReceive, models.TriggerResource:
	default:
		return nil, &contract.RuntimeError{Code: "invalid_input", Status: 422, Message: "Invalid Trigger operation input."}
	}
	if err := validateOperationRequest(req); err != nil {
		return nil, err
	}
	conn, credentials, err := s.resolveOperationConnection(ctx, token, scope, provider, req)
	if err != nil {
		return nil, err
	}
	if op != models.TriggerReceive {
		if raw, err := json.Marshal(req.Request); err == nil && len(raw) > maxJSONBodyBytes {
			return nil, contract.Errorf(ErrPayloadTooLarge, "Trigger input exceeds 160 KiB.")
		}
		if raw, err := json.Marshal(req.Config); err == nil && len(raw) > maxJSONBodyBytes {
			return nil, contract.Errorf(ErrPayloadTooLarge, "Trigger input exceeds 160 KiB.")
		}
	}

	base := contract.TriggerExecuteRequest{
		TriggerID:          def.ID,
		Operation:          op,
		Credentials:        credentials,
		ConnectionName:     conn.Name,
		ProviderAccountID:  derefString(conn.ProviderAccountID),
		AuthType:           conn.AuthType,
		ConnectionID:       conn.ID,
		ConnectionRevision: conn.Revision,
		WorkspaceID:        token.WorkspaceID,
		RuntimeTokenID:     token.ID,
		Now:                time.Now(),
	}
	started := time.Now()
	var out any
	var runErr error
	switch op {
	case models.TriggerSource:
		if len(req.Request) == 0 {
			runErr = contract.Errorf(contract.ErrInvalidInput, "Invalid event source operation.")
			break
		}
		base.Input = req.Request
		out, runErr = provider.TriggerExecutor.Execute(ctx, base)
	case models.TriggerOptions:
		resolved, resolveErr := resolveTriggerConfig(def.ConfigInputs, nonNilMap(req.Config), true)
		if resolveErr != nil {
			runErr = resolveErr
			break
		}
		base.Input = map[string]any{"config": resolved, "field": req.Field}
		out, runErr = provider.TriggerExecutor.Execute(ctx, base)
	case models.TriggerRead:
		resolved, resolveErr := resolveTriggerConfig(def.ConfigInputs, nonNilMap(req.Config), false)
		if resolveErr != nil {
			runErr = resolveErr
			break
		}
		base.Input = map[string]any{"config": resolved, "checkpoint": req.Checkpoint}
		out, runErr = provider.TriggerExecutor.Execute(ctx, base)
		if runErr == nil {
			page, pageErr := normalizePollPage(out)
			runErr = pageErr
			out = page.Output
		}
	case models.TriggerReconcile:
		out, runErr = s.executeReconcile(ctx, token, def, provider, conn, base, req)
	case models.TriggerReceive:
		out, runErr = s.executeReceive(ctx, token, provider, conn, base, req)
	case models.TriggerResource:
		out, runErr = s.executeResource(ctx, token, provider, conn, base, req)
	}
	var connForAudit *models.Connection
	if conn != nil {
		connForAudit = conn
	}
	s.recordAudit(ctx, runs.Outcome{
		WorkspaceID:    token.WorkspaceID,
		RuntimeTokenID: &token.ID,
		Caller:         models.CallerHTTP,
		Provider:       provider.Service,
		Kind:           models.RunKindTrigger,
		Action:         def.ID,
		Connection:     connForAudit,
		Input:          operationAuditInput(op, req),
		Output:         out,
		Err:            runErr,
		DurationMs:     int(time.Since(started).Milliseconds()),
	})
	if runErr != nil {
		return nil, runErr
	}
	return out, nil
}

func validateOperationRequest(req OperationRequest) error {
	if len(req.RequestKey) > 512 || len(req.EndpointURL) > 4096 {
		return contract.Errorf(contract.ErrInvalidInput, "Invalid Trigger operation input.")
	}
	if len(req.SubscriptionID) > 128 || len(req.RawBody) > 90000 {
		return contract.Errorf(contract.ErrInvalidInput, "Invalid Trigger operation input.")
	}
	for _, value := range req.Headers {
		if len(value) > 8192 {
			return contract.Errorf(contract.ErrInvalidInput, "Invalid Trigger operation input.")
		}
	}
	return nil
}

func supportsOperation(provider *contract.Provider, op models.TriggerOperation) bool {
	capable, ok := provider.TriggerExecutor.(contract.TriggerOperationSupport)
	return !ok || capable.SupportsTriggerOperation(op)
}

func operationAuditInput(op models.TriggerOperation, req OperationRequest) map[string]any {
	input := map[string]any{"operation": string(op)}
	switch op {
	case models.TriggerRead:
		if req.Config != nil {
			input["config"] = req.Config
		}
	case models.TriggerReconcile, models.TriggerResource:
		if req.Config != nil {
			input["config"] = req.Config
		}
		input["requestKey"] = req.RequestKey
		if req.EndpointURL != "" {
			input["endpointUrl"] = req.EndpointURL
		}
	case models.TriggerSource:
		if action, ok := req.Request["action"].(string); ok {
			input["action"] = action
		}
	}
	return input
}

func (s *Service) resolveOperationConnection(
	ctx context.Context,
	token *models.RuntimeToken,
	scope *runtime.Scope,
	provider *contract.Provider,
	req OperationRequest,
) (*models.Connection, string, error) {
	query := model.Query[models.Connection]().Scope(models.ConnectionForWorkspace(token.WorkspaceID))
	var conn models.Connection
	var err error
	switch {
	case req.ConnectionID != 0:
		query = query.WhereEq("id", req.ConnectionID).WhereEq("provider", provider.Service)
		conn, err = query.First(ctx)
	case strings.TrimSpace(req.Connection) != "":
		query = query.WhereEq("provider", provider.Service).WhereEq("name", strings.TrimSpace(req.Connection))
		conn, err = query.First(ctx)
	default:
		query = query.WhereEq("provider", provider.Service).WhereEq("name", "default")
		conn, err = query.First(ctx)
	}
	if err != nil {
		if isNotFound(err) {
			return nil, "", contract.Errorf(contract.ErrConnectionNotFound, "Connection for provider %s does not exist.", provider.Service)
		}
		return nil, "", err
	}
	if err := scope.CheckConnection(conn.Name); err != nil {
		return nil, "", err
	}
	if conn.Status != models.ConnectionActive {
		return nil, "", contract.ConnectionStatusError(&conn)
	}
	credentials := conn.CredentialJSON()
	if s.Credentials != nil {
		resolved, resolvedCredentials, resolveErr := s.Credentials.ResolveCredential(ctx, &conn, provider)
		if resolveErr != nil {
			return nil, "", resolveErr
		}
		return resolved, resolvedCredentials, nil
	}
	return &conn, credentials, nil
}

func (s *Service) executeReconcile(
	ctx context.Context,
	token *models.RuntimeToken,
	def contract.TriggerDefinition,
	provider *contract.Provider,
	conn *models.Connection,
	base contract.TriggerExecuteRequest,
	req OperationRequest,
) (any, error) {
	config := nonNilMap(req.Config)
	active := true
	if req.Active != nil {
		active = *req.Active
	}
	endpointURL := req.EndpointURL
	if active {
		parsed, err := url.Parse(endpointURL)
		if err != nil || parsed.Scheme != "https" || parsed.User != nil || parsed.Fragment != "" {
			return nil, contract.Errorf(contract.ErrInvalidInput, "A HTTPS callback without credentials or fragment is required.")
		}
		endpointURL = parsed.String()
	}
	if strings.TrimSpace(req.RequestKey) == "" {
		return nil, contract.Errorf(contract.ErrInvalidInput, "requestKey is required.")
	}
	now := base.Now
	if !supportsOperation(provider, models.TriggerReconcile) {
		return nil, contract.Errorf(contract.ErrInvalidInput, "This Trigger has no remote webhook.")
	}
	trigger, err := s.findSubscription(ctx, token, provider.Service, base.TriggerID, conn.ID, req.RequestKey)
	if err != nil && !isNotFound(err) {
		return nil, err
	}
	// Fill catalog defaults before the config is stored, compared, or
	// handed to the executor; otherwise a subscription created without a
	// defaulted field sends empty/null values to the provider and its
	// receive path then ignores every event. Supplied values are kept
	// untouched (no strict validation here), preserving the tolerance
	// existing trigger batches rely on.
	config = applyTriggerConfigDefaults(def.ConfigInputs, config)
	if trigger != nil && !active && len(req.Config) == 0 {
		// Deactivation may omit config (and endpoint); the stored values
		// are authoritative.
		config = applyTriggerConfigDefaults(def.ConfigInputs, trigger.Config.V)
		endpointURL = derefString(trigger.EndpointURL)
	}
	if trigger == nil {
		if !active {
			return map[string]any{
				"outcome":      "ready",
				"checkpoint":   nil,
				"subscription": map[string]any{},
				"reconcileAt":  now.Add(time.Minute).UnixMilli(),
			}, nil
		}
		mode := models.TriggerModeWebhook
		if isResourceMode(provider) {
			mode = models.TriggerModeResource
		}
		requestKey := req.RequestKey
		endpoint := endpointURL
		nonce := randomToken(16)
		secret := randomToken(32)
		trigger = &models.Trigger{
			WorkspaceID:        token.WorkspaceID,
			TokenID:            &token.ID,
			ConnectionID:       &conn.ID,
			Provider:           provider.Service,
			TriggerID:          base.TriggerID,
			Operation:          models.TriggerReconcile,
			Mode:               mode,
			RequestKey:         &requestKey,
			EndpointURL:        &endpoint,
			CallbackNonce:      &nonce,
			Config:             db.JSON[map[string]any]{V: config},
			Subscription:       db.JSON[map[string]any]{V: map[string]any{}},
			ProviderAccountID:  conn.ProviderAccountID,
			ConnectionRevision: conn.Revision,
			ReconcileAt:        &now,
			Status:             models.TriggerActive,
		}
		trigger.SetCallbackSecret(secret)
		if err := model.Create(ctx, trigger); err != nil {
			return nil, err
		}
	} else {
		if trigger.Status == models.TriggerAbandoned {
			return nil, contract.Errorf(ErrTriggerAbandoned, "Create a new request key after abandoning cleanup.")
		}
		if trigger.Status == models.TriggerDeleted && !active {
			return map[string]any{
				"outcome":      "ready",
				"checkpoint":   parseCheckpoint(trigger),
				"subscription": map[string]any{"id": trigger.ID},
				"reconcileAt":  reconcileMillis(trigger),
			}, nil
		}
		// TriggerDeleted is only set after remote cleanup returns "ready", so
		// reactivation with a fresh nonce/secret cannot orphan a remote webhook.
		if trigger.Status == models.TriggerDeleted && active {
			nonce := randomToken(16)
			secret := randomToken(32)
			trigger.Status = models.TriggerActive
			trigger.Config = db.JSON[map[string]any]{V: config}
			trigger.EndpointURL = &endpointURL
			trigger.CallbackNonce = &nonce
			trigger.SetCallbackSecret(secret)
			trigger.Subscription = db.JSON[map[string]any]{V: map[string]any{}}
			trigger.Checkpoint = nil
			trigger.ReconcileAt = &now
			_, err := model.Query[models.Trigger]().WhereEq("id", trigger.ID).Update(ctx, db.Values{
				"status": trigger.Status, "config": trigger.Config, "endpoint_url": trigger.EndpointURL,
				"callback_nonce": trigger.CallbackNonce, "callback_secret": trigger.CallbackSecret,
				"subscription": trigger.Subscription, "checkpoint": nil, "reconcile_at": now,
			})
			if err != nil {
				return nil, err
			}
		} else {
			// Compare default-filled forms so a row stored with the raw
			// caller config still binds to the same subscription on an
			// identical reconcile; the filled form is then persisted by
			// the executor's subscription saves.
			storedConfig := applyTriggerConfigDefaults(def.ConfigInputs, trigger.Config.V)
			incomingConfig := applyTriggerConfigDefaults(def.ConfigInputs, config)
			if !sameJSON(storedConfig, incomingConfig) || derefString(trigger.EndpointURL) != endpointURL {
				return nil, contract.Errorf(contract.ErrInvalidInput, "Subscription request key is already bound to another configuration")
			}
			trigger.Config = db.JSON[map[string]any]{V: incomingConfig}
		}
		if active && trigger.Status == models.TriggerDeleting {
			return nil, contract.Errorf(contract.ErrInvalidInput, "Subscription is being deleted")
		}
	}
	owner, release, err := s.claimLease(ctx, trigger.ID, now)
	if err != nil {
		return nil, err
	}
	defer release()
	if !active && trigger.Status != models.TriggerDeleting && trigger.Status != models.TriggerDeleted {
		trigger.Status = models.TriggerDeleting
		if err := s.saveSubscription(ctx, trigger, owner, now); err != nil {
			return nil, err
		}
	}
	state := s.triggerState(ctx, trigger, owner, now)
	base.Operation = models.TriggerReconcile
	base.State = state
	callbackURL := endpointURL
	if trigger.CallbackNonce != nil {
		if parsed, parseErr := url.Parse(endpointURL); parseErr == nil {
			query := parsed.Query()
			query.Set("connector_subscription", *trigger.CallbackNonce)
			parsed.RawQuery = query.Encode()
			callbackURL = parsed.String()
		}
	}
	base.Input = map[string]any{
		"config":         config,
		"requestKey":     req.RequestKey,
		"endpointUrl":    callbackURL,
		"callbackSecret": trigger.DecryptedCallbackSecret(),
		"idempotencyKey": derefString(trigger.CallbackNonce),
		"active":         active,
	}
	out, err := provider.TriggerExecutor.Execute(ctx, base)
	if err != nil {
		return nil, err
	}
	outcome := "ready"
	if record, ok := out.(map[string]any); ok {
		if value, ok := record["outcome"].(string); ok {
			outcome = value
		}
	}
	// Reconcile executors return "ready" or an error; cleanup failures leave
	// TriggerDeleting in place for maintenance to retry.
	if !active && outcome == "ready" {
		trigger.Status = models.TriggerDeleted
		if err := s.saveSubscription(ctx, trigger, owner, now); err != nil {
			return nil, err
		}
	}
	return map[string]any{
		"outcome":      outcome,
		"checkpoint":   parseCheckpoint(trigger),
		"subscription": map[string]any{"id": trigger.ID},
		"reconcileAt":  reconcileMillis(trigger),
	}, nil
}

func (s *Service) executeResource(
	ctx context.Context,
	token *models.RuntimeToken,
	provider *contract.Provider,
	conn *models.Connection,
	base contract.TriggerExecuteRequest,
	req OperationRequest,
) (any, error) {
	if resourceExecutor, ok := provider.TriggerExecutor.(contract.TriggerResourceExecutor); ok {
		return s.executeSharedResource(ctx, token, provider, conn, base, req, resourceExecutor)
	}
	config := nonNilMap(req.Config)
	if req.RequestKey == "" {
		return nil, contract.Errorf(contract.ErrInvalidInput, "requestKey is required.")
	}
	active := true
	if req.Active != nil {
		active = *req.Active
	}
	now := base.Now
	trigger, err := s.findSubscription(ctx, token, provider.Service, base.TriggerID, conn.ID, req.RequestKey)
	if err != nil && !isNotFound(err) {
		return nil, err
	}
	if trigger == nil {
		if !active {
			return map[string]any{"outcome": "ready", "subscription": map[string]any{}}, nil
		}
		requestKey := req.RequestKey
		trigger = &models.Trigger{
			WorkspaceID:        token.WorkspaceID,
			TokenID:            &token.ID,
			ConnectionID:       &conn.ID,
			Provider:           provider.Service,
			TriggerID:          base.TriggerID,
			Operation:          models.TriggerResource,
			Mode:               models.TriggerModeResource,
			RequestKey:         &requestKey,
			Config:             db.JSON[map[string]any]{V: config},
			Subscription:       db.JSON[map[string]any]{V: map[string]any{}},
			ProviderAccountID:  conn.ProviderAccountID,
			ConnectionRevision: conn.Revision,
			ReconcileAt:        &now,
			Status:             models.TriggerActive,
		}
		if err := model.Create(ctx, trigger); err != nil {
			return nil, err
		}
	} else if trigger.Status == models.TriggerAbandoned {
		return nil, contract.Errorf(ErrTriggerAbandoned, "Create a new request key after abandoning cleanup.")
	}
	owner, release, err := s.claimLease(ctx, trigger.ID, now)
	if err != nil {
		return nil, err
	}
	defer release()
	if !active && trigger.Status != models.TriggerDeleting && trigger.Status != models.TriggerDeleted {
		trigger.Status = models.TriggerDeleting
		if err := s.saveSubscription(ctx, trigger, owner, now); err != nil {
			return nil, err
		}
	}
	state := s.triggerState(ctx, trigger, owner, now)
	base.Operation = models.TriggerResource
	base.State = state
	base.Input = map[string]any{
		"config":      config,
		"requestKey":  req.RequestKey,
		"endpointUrl": req.EndpointURL,
		"active":      active,
	}
	out, err := provider.TriggerExecutor.Execute(ctx, base)
	if err != nil {
		return nil, err
	}
	outcome := "ready"
	if record, ok := out.(map[string]any); ok {
		if value, ok := record["outcome"].(string); ok {
			outcome = value
		}
	}
	if !active && outcome == "ready" {
		trigger.Status = models.TriggerDeleted
		if err := s.saveSubscription(ctx, trigger, owner, now); err != nil {
			return nil, err
		}
	}
	return map[string]any{
		"outcome":      outcome,
		"checkpoint":   parseCheckpoint(trigger),
		"subscription": map[string]any{"id": trigger.ID},
		"reconcileAt":  reconcileMillis(trigger),
	}, nil
}

func (s *Service) executeReceive(
	ctx context.Context,
	token *models.RuntimeToken,
	provider *contract.Provider,
	conn *models.Connection,
	base contract.TriggerExecuteRequest,
	req OperationRequest,
) (any, error) {
	trigger, err := s.findSubscriptionByID(ctx, token, req.SubscriptionID)
	if err != nil {
		return nil, err
	}
	if trigger == nil {
		return nil, contract.Errorf(ErrTriggerNotFound, "Subscription not found")
	}
	if trigger.TokenID != nil && *trigger.TokenID != token.ID {
		return nil, contract.Errorf(ErrTriggerNotFound, "Subscription not found")
	}
	now := base.Now
	if trigger.Status != models.TriggerActive {
		return receiveResult(trigger, map[string]any{"outcome": "ignored", "reason": "Subscription is not active"}), nil
	}
	if trigger.CallbackNonce != nil && req.Query["connector_subscription"] != *trigger.CallbackNonce {
		return receiveResult(trigger, map[string]any{"outcome": "respond", "status": 404, "body": "", "contentType": "text/plain"}), nil
	}
	// Asana sends a creation handshake carrying X-Hook-Secret to the callback
	// while reconcile still holds the subscription lease and no signing
	// secret is saved yet. The handshake only needs the secret echoed back;
	// it must not enter the admit/lease/executor path (which would 404/409),
	// and the inbound value is never stored as the subscription secret.
	if trigger.TriggerID == "asana.on_task_event" {
		if saved, _ := trigger.Subscription.V["secret"].(string); strings.TrimSpace(saved) == "" {
			if hookSecret := operationHeader(req.Headers, "x-hook-secret"); hookSecret != "" {
				return receiveResult(trigger, map[string]any{
					"outcome": "respond", "status": 200, "body": "", "contentType": "text/plain",
					"headers": map[string]string{"X-Hook-Secret": hookSecret},
				}), nil
			}
		}
	}
	body, err := base64.StdEncoding.DecodeString(req.RawBody)
	if err != nil {
		return nil, contract.Errorf(contract.ErrInvalidInput, "Invalid webhook body.")
	}
	if len(body) > maxWebhookBodyBytes {
		return nil, contract.Errorf(ErrPayloadTooLarge, "Webhook body exceeds 64 KiB.")
	}
	if !req.Admit || !req.Current {
		return receiveResult(trigger, map[string]any{"outcome": "respond", "status": 404, "body": "", "contentType": "text/plain"}), nil
	}
	var payload any
	if len(body) > 0 {
		if err := json.Unmarshal(body, &payload); err != nil {
			return nil, contract.Errorf(contract.ErrInvalidInput, "Invalid webhook JSON payload")
		}
	}
	owner, release, err := s.claimLease(ctx, trigger.ID, now)
	if err != nil {
		return nil, err
	}
	defer release()
	state := s.triggerState(ctx, trigger, owner, now)
	// Provider signatures are verified by the source "receive" action before
	// the Connector forwards the normalized event with a Runtime Token.
	base.Operation = models.TriggerReceive
	base.State = state
	base.Input = map[string]any{
		"config":         nonNilMap(trigger.Config.V),
		"callbackSecret": trigger.DecryptedCallbackSecret(),
		"subscriptionId": trigger.ID,
		"method":         req.Method,
		"headers":        req.Headers,
		"query":          req.Query,
		"rawBody":        string(body),
		"payload":        payload,
		"admit":          req.Admit,
		"current":        req.Current,
		"eventSourceId":  req.EventSourceID,
	}
	if req.Payload != nil {
		base.Input["payload"] = req.Payload
	}
	result, err := provider.TriggerExecutor.Execute(ctx, base)
	if err != nil {
		return nil, err
	}
	return receiveResult(trigger, result), nil
}

func receiveResult(trigger *models.Trigger, result any) map[string]any {
	return map[string]any{
		"result":       result,
		"checkpoint":   parseCheckpoint(trigger),
		"subscription": map[string]any{"id": trigger.ID},
		"reconcileAt":  reconcileMillis(trigger),
	}
}

func (s *Service) findSubscription(ctx context.Context, token *models.RuntimeToken, provider, triggerID string, connectionID int64, requestKey string) (*models.Trigger, error) {
	query := model.Query[models.Trigger]().
		Scope(models.TriggerForWorkspace(token.WorkspaceID)).
		WhereEq("provider", provider).
		WhereEq("trigger_id", triggerID).
		WhereEq("token_id", token.ID).
		WhereEq("connection_id", connectionID).
		WhereEq("request_key", requestKey)
	trigger, err := query.First(ctx)
	if err != nil {
		if isNotFound(err) {
			return nil, err
		}
		return nil, err
	}
	return &trigger, nil
}

func (s *Service) findSubscriptionByID(ctx context.Context, token *models.RuntimeToken, idText string) (*models.Trigger, error) {
	if strings.TrimSpace(idText) == "" {
		return nil, nil
	}
	var id int64
	for _, r := range strings.TrimSpace(idText) {
		if r < '0' || r > '9' {
			return nil, nil
		}
		id = id*10 + int64(r-'0')
	}
	if id == 0 {
		return nil, nil
	}
	trigger, err := model.Query[models.Trigger]().
		Scope(models.TriggerForWorkspace(token.WorkspaceID)).
		WhereEq("id", id).First(ctx)
	if err != nil {
		if isNotFound(err) {
			return nil, nil
		}
		return nil, err
	}
	return &trigger, nil
}

func isResourceMode(provider *contract.Provider) bool {
	if _, ok := provider.TriggerExecutor.(contract.TriggerResourceExecutor); ok {
		return true
	}
	if reconciler, ok := provider.TriggerExecutor.(contract.TriggerResourceReconciler); ok {
		return reconciler.ReconcilesResources()
	}
	return false
}

func (s *Service) saveSubscription(ctx context.Context, trigger *models.Trigger, owner string, now time.Time) error {
	maintenance := now.Add(time.Minute)
	values := db.Values{
		"status":         trigger.Status,
		"checkpoint":     trigger.Checkpoint,
		"subscription":   trigger.Subscription,
		"reconcile_at":   trigger.ReconcileAt,
		"maintenance_at": &maintenance,
	}
	updated, err := model.Query[models.Trigger]().
		WhereEq("id", trigger.ID).
		WhereEq("lease_owner", owner).
		WhereGt("lease_until", now).
		Update(ctx, values)
	if err != nil {
		return err
	}
	if updated == 0 {
		return errLeaseExpired
	}
	return nil
}

// triggerState builds the checkpoint and subscription state for one leased
// Trigger operation. All four operations share the same persistence closures.
func (s *Service) triggerState(ctx context.Context, trigger *models.Trigger, owner string, now time.Time) *contract.TriggerState {
	var state *contract.TriggerState
	state = &contract.TriggerState{
		Checkpoint:   parseCheckpoint(trigger),
		Subscription: cloneMap(trigger.Subscription.V),
		SaveCheckpoint: func(value any) error {
			encoded, err := json.Marshal(value)
			if err != nil {
				return err
			}
			text := string(encoded)
			trigger.Checkpoint = &text
			state.Checkpoint = value

			return s.saveSubscription(ctx, trigger, owner, now)
		},
		SaveSubscription: func(subscription map[string]any, reconcileAt time.Time) error {
			trigger.Subscription = db.JSON[map[string]any]{V: cloneMap(subscription)}
			trigger.ReconcileAt = &reconcileAt
			state.Subscription = cloneMap(subscription)

			return s.saveSubscription(ctx, trigger, owner, now)
		},
	}
	return state
}

// claimLease acquires the one-minute subscription lease for a mutation and
// returns its owner plus a release function. A held lease returns the busy
// wire error; callers never construct lease owners or durations themselves.
func (s *Service) claimLease(ctx context.Context, id int64, now time.Time) (string, func(), error) {
	owner := randomToken(16)
	claimed, err := s.claimSubscription(ctx, id, owner, now, now.Add(time.Minute))
	if err != nil {
		return "", nil, err
	}
	if !claimed {
		return "", nil, &contract.RuntimeError{Code: "invalid_input", Status: 409, Message: "Trigger subscription is busy"}
	}

	return owner, func() { _ = s.releaseSubscription(ctx, id, owner) }, nil
}

// claimSubscription tries to acquire a lease on a subscription.
func (s *Service) claimSubscription(ctx context.Context, id int64, owner string, now, until time.Time) (bool, error) {
	updated, err := model.Query[models.Trigger]().
		WhereEq("id", id).
		WhereGroup(func(q *model.Builder[models.Trigger]) *model.Builder[models.Trigger] {
			return q.WhereNull("lease_until").OrWhereLe("lease_until", now)
		}).
		Update(ctx, db.Values{"lease_owner": owner, "lease_until": until})
	if err != nil {
		return false, err
	}
	return updated > 0, nil
}

// releaseSubscription releases a held lease when it still belongs to owner.
func (s *Service) releaseSubscription(ctx context.Context, id int64, owner string) error {
	_, err := model.Query[models.Trigger]().
		WhereEq("id", id).
		WhereEq("lease_owner", owner).
		Update(ctx, db.Values{"lease_owner": nil, "lease_until": nil})
	return err
}

func randomToken(bytes int) string {
	raw := make([]byte, bytes)
	if _, err := rand.Read(raw); err != nil {
		panic("triggers: crypto/rand failed")
	}
	return base64.RawURLEncoding.EncodeToString(raw)
}

func nonNilMap(value map[string]any) map[string]any {
	if value == nil {
		return map[string]any{}
	}
	return value
}

func cloneMap(value map[string]any) map[string]any {
	if value == nil {
		return map[string]any{}
	}
	raw, err := json.Marshal(value)
	if err != nil {
		return map[string]any{}
	}
	var out map[string]any
	if err := json.Unmarshal(raw, &out); err != nil || out == nil {
		return map[string]any{}
	}
	return out
}

// operationHeader reads a header by case-insensitive name.
func operationHeader(headers map[string]string, name string) string {
	for key, value := range headers {
		if strings.EqualFold(key, name) {
			return value
		}
	}
	return ""
}

func sameJSON(left, right map[string]any) bool {
	encodedLeft, errLeft := json.Marshal(left)
	encodedRight, errRight := json.Marshal(right)
	return errLeft == nil && errRight == nil && bytes.Equal(encodedLeft, encodedRight)
}

func parseCheckpoint(trigger *models.Trigger) any {
	if trigger == nil || trigger.Checkpoint == nil || *trigger.Checkpoint == "" {
		return nil
	}
	var value any
	if err := json.Unmarshal([]byte(*trigger.Checkpoint), &value); err != nil {
		return nil
	}
	return value
}

func reconcileMillis(trigger *models.Trigger) int64 {
	if trigger == nil || trigger.ReconcileAt == nil {
		return 0
	}
	return trigger.ReconcileAt.UnixMilli()
}

func derefString(value *string) string {
	if value == nil {
		return ""
	}
	return *value
}
