package services

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"time"

	"go.laravel.com/db"
	"go.laravel.com/model"

	"app/models"
)

// Runtime errors surfaced to the /v1 wire as errorCode values (ADR-0006).
var (
	ErrActionNotFound     = &RuntimeError{Code: "action_not_found", Status: 404}
	ErrServiceNotFound    = &RuntimeError{Code: "service_not_found", Status: 404}
	ErrConnectionNotFound = &RuntimeError{Code: "connection_not_found", Status: 404}
	ErrConnectionInactive = &RuntimeError{Code: "connection_inactive", Status: 403}
	ErrPolicyDenied       = &RuntimeError{Code: "policy_denied", Status: 403}
	ErrInvalidInput       = &RuntimeError{Code: "invalid_input", Status: 422}
	ErrCredentialInvalid  = &RuntimeError{Code: "connection_credential_invalid", Status: 422}
	ErrMailProtocol       = &RuntimeError{Code: "mail_protocol_error", Status: 502}
)

// RuntimeError carries a wire errorCode and HTTP status.
type RuntimeError struct {
	Code    string
	Status  int
	Message string
}

func (e *RuntimeError) Error() string {
	if e.Message != "" {
		return e.Message
	}

	return e.Code
}

func runtimeErr(base *RuntimeError, format string, args ...any) *RuntimeError {
	return &RuntimeError{Code: base.Code, Status: base.Status, Message: fmt.Sprintf(format, args...)}
}

// ExecuteActionInput is one POST /v1/actions/{actionId} call.
type ExecuteActionInput struct {
	ActionID       string
	ConnectionName string
	Input          map[string]any
	IdempotencyKey string
	Caller         models.RunCaller
}

// ExecuteActionResult is the outcome of an action call, replayable verbatim
// under an idempotency key.
type ExecuteActionResult struct {
	Status int
	Body   string
}

type Runtime struct {
	Catalog *Catalog
}

// NewRuntime builds the runtime pipeline over a catalog.
func NewRuntime(c *Catalog) *Runtime {
	return &Runtime{Catalog: c}
}

// DefaultRuntime is the Phase 0 runtime.
func DefaultRuntime() *Runtime {
	return NewRuntime(DefaultCatalog())
}

// ExecuteAction runs one action for a workspace under a runtime token:
// policy check, connection resolution, executor call, Run audit, and
// idempotent replay (24h) when an Idempotency-Key is supplied.
func (rt *Runtime) ExecuteAction(ctx context.Context, token *models.RuntimeToken, in ExecuteActionInput) (ExecuteActionResult, error) {
	wsID := token.WorkspaceID

	reqHash := ""
	if in.IdempotencyKey != "" {
		reqHash = requestHash(in, token.ID)
		if rec, found, err := claimIdempotency(ctx, wsID, "action:"+in.ActionID, in.IdempotencyKey, reqHash); err != nil {
			return ExecuteActionResult{}, err
		} else if found {
			if rec.RequestHash != nil && *rec.RequestHash != reqHash {
				return ExecuteActionResult{}, &RuntimeError{Code: "idempotency_key_conflict", Status: 409, Message: "Idempotency key already used for a different request."}
			}
			if rec.ResponseBody == nil || rec.ResponseStatus == nil {
				return ExecuteActionResult{}, &RuntimeError{Code: "idempotency_request_in_progress", Status: 409, Message: "An identical request is still in progress."}
			}
			return ExecuteActionResult{Status: *rec.ResponseStatus, Body: *rec.ResponseBody}, nil
		}
	}

	started := time.Now()
	result, runErr := rt.dispatchAction(ctx, token, in)
	dur := int(time.Since(started).Milliseconds())

	status := result.Status
	if runErr != nil {
		status = 502
		var re *RuntimeError
		if errors.As(runErr, &re) {
			status = re.Status
		}
	}
	if status == 0 {
		status = 200
	}

	_ = recordRun(ctx, wsID, token, in, result, runErr, dur)

	body, err := json.Marshal(result.Output)
	if err != nil {
		return ExecuteActionResult{}, err
	}

	if in.IdempotencyKey != "" {
		if err := completeIdempotency(ctx, wsID, "action:"+in.ActionID, in.IdempotencyKey, string(body), status); err != nil {
			return ExecuteActionResult{}, err
		}
	}

	if runErr != nil {
		return ExecuteActionResult{}, runErr
	}

	return ExecuteActionResult{Status: status, Body: string(body)}, nil
}

func (rt *Runtime) dispatchAction(ctx context.Context, token *models.RuntimeToken, in ExecuteActionInput) (actionOutcome, error) {
	def, provider, ok := rt.Catalog.Action(in.ActionID)
	if !ok {
		return actionOutcome{}, runtimeErr(ErrActionNotFound, "Action %s does not exist.", in.ActionID)
	}

	policy, err := loadPolicy(ctx, token.WorkspaceID)
	if err != nil {
		return actionOutcome{}, err
	}
	if err := checkPolicy(policy, token, def, ""); err != nil {
		return actionOutcome{}, err
	}

	conn, err := resolveConnection(ctx, token, provider.Service, in.ConnectionName)
	if err != nil {
		return actionOutcome{}, err
	}

	if provider.Executor == nil {
		return actionOutcome{}, &RuntimeError{Code: "executor_unavailable", Status: 502, Message: "Provider " + provider.Service + " has no executor."}
	}

	out, err := provider.Executor.Execute(ctx, ExecuteRequest{
		ActionID:       def.ID,
		Input:          in.Input,
		Credentials:    conn.CredentialJSON(),
		ConnectionName: conn.Name,
	})
	if err != nil {
		return actionOutcome{Provider: provider.Service, Action: def.ID, Connection: conn}, err
	}

	return actionOutcome{Provider: provider.Service, Action: def.ID, Connection: conn, Output: out, Status: 200}, nil
}

type actionOutcome struct {
	Provider   string
	Action     string
	Connection *models.Connection
	Output     any
	Status     int
}

func recordRun(ctx context.Context, wsID int64, token *models.RuntimeToken, in ExecuteActionInput, out actionOutcome, runErr error, dur int) error {
	caller := in.Caller
	if caller == "" {
		caller = models.CallerHTTP
	}
	run := models.Run{
		WorkspaceID: wsID,
		Provider:    out.Provider,
		Service:     out.Provider,
		Action:      in.ActionID,
		Kind:        models.RunKindAction,
		Caller:      caller,
		DurationMs:  &dur,
	}
	tid := token.ID
	run.RuntimeTokenID = &tid
	var connection *models.Connection
	if out.Connection != nil {
		cid := out.Connection.ID
		run.ConnectionID = &cid
		connection = out.Connection
	}
	if runErr != nil {
		run.Status = models.RunFailed
		code, msg := safeRunLogError(runErr)
		msg = runErrorText(code, msg)
		run.ErrorMessage = &msg
	} else {
		run.Status = models.RunSuccess
		if s := summarizeForRunLog(in.Input); s != "" {
			run.InputSummary = &s
		}
		if s := summarizeForRunLog(out.Output); s != "" {
			run.OutputSummary = &s
		}
	}

	if err := model.Create(ctx, &run); err != nil {
		return err
	}
	_, _ = PruneRunsIfDue(ctx, From(ctx).Runs)
	if connection != nil {
		return NewConnectionService().ReferenceRunRevision(ctx, run.ID, connection.ID, connection.Revision)
	}

	return nil
}

func summarize(v any) string {
	if v == nil {
		return ""
	}
	b, err := json.Marshal(v)
	if err != nil {
		return ""
	}
	s := string(b)
	if len(s) > 500 {
		s = s[:500]
	}

	return s
}

func loadPolicy(ctx context.Context, wsID int64) (*models.RuntimePolicy, error) {
	p, err := model.Query[models.RuntimePolicy]().WhereEq("workspace_id", wsID).First(ctx)
	if err != nil {
		if isNotFound(err) {
			return &models.RuntimePolicy{WorkspaceID: wsID}, nil
		}
		return nil, err
	}

	return &p, nil
}

// checkPolicy evaluates the workspace runtime policy layer, then the token
// grant layer. Blocked matches deny first; empty allowed passes; non-empty
// allowed must match. Proxy uses the same shape with the service as subject.
func checkPolicy(policy *models.RuntimePolicy, token *models.RuntimeToken, def ActionDefinition, service string) error {
	if def.ID != "" {
		if matchesRule(policy.BlockedActions.V, def.ID) {
			return runtimeErr(ErrPolicyDenied, "Action %s is blocked by workspace policy.", def.ID)
		}
		if !allowedPass(policy.AllowedActions.V, def.ID) {
			return runtimeErr(ErrPolicyDenied, "Action %s is not allowed by workspace policy.", def.ID)
		}
		if len(token.AllowedActions.V) > 0 && !matchesRule(token.AllowedActions.V, def.ID) {
			return runtimeErr(ErrPolicyDenied, "Action %s is not allowed for this token.", def.ID)
		}
	}

	if service != "" {
		if matchesRule(policy.BlockedProxies.V, service) {
			return runtimeErr(ErrPolicyDenied, "Proxy to %s is blocked by workspace policy.", service)
		}
		if !allowedPass(policy.AllowedProxies.V, service) {
			return runtimeErr(ErrPolicyDenied, "Proxy to %s is not allowed by workspace policy.", service)
		}
	}

	return nil
}

func allowedPass(allowed []string, subject string) bool {
	return len(allowed) == 0 || matchesRule(allowed, subject)
}

// matchesRule implements *, prefix.* and exact matching.
func matchesRule(rules []string, subject string) bool {
	for _, r := range rules {
		r = strings.TrimSpace(r)
		if r == "*" {
			return true
		}
		if strings.HasSuffix(r, ".*") {
			if strings.HasPrefix(subject, strings.TrimSuffix(r, "*")) {
				return true
			}
			continue
		}
		if r == subject {
			return true
		}
	}

	return false
}

func resolveConnection(ctx context.Context, token *models.RuntimeToken, service, name string) (*models.Connection, error) {
	if name == "" {
		name = "default"
	}
	c, err := model.Query[models.Connection]().
		Scope(models.ConnectionForWorkspace(token.WorkspaceID)).
		WhereEq("provider", service).
		WhereEq("name", name).
		First(ctx)
	if err != nil {
		if isNotFound(err) {
			return nil, runtimeErr(ErrConnectionNotFound, "Connection %q for provider %s does not exist.", name, service)
		}
		return nil, err
	}

	if len(token.AllowedConnections.V) > 0 && !matchesRule(token.AllowedConnections.V, c.Name) {
		return nil, runtimeErr(ErrPolicyDenied, "Connection %q is not allowed for this token.", c.Name)
	}

	if c.Status != models.ConnectionActive {
		return nil, runtimeErr(ErrConnectionInactive, "Connection %q is %s.", c.Name, string(c.Status))
	}

	return &c, nil
}

func requestHash(in ExecuteActionInput, tokenID int64) string {
	h := sha256.New()
	fmt.Fprintf(h, "%s|%s|%d|", in.ActionID, in.ConnectionName, tokenID)
	if b, err := json.Marshal(in.Input); err == nil {
		h.Write(b)
	}

	return hex.EncodeToString(h.Sum(nil))
}

func claimIdempotency(ctx context.Context, wsID int64, scope, key, hash string) (*models.IdempotencyRecord, bool, error) {
	rec, err := model.Query[models.IdempotencyRecord]().
		WhereEq("workspace_id", wsID).
		WhereEq("scope", scope).
		WhereEq("key", key).
		First(ctx)
	if err == nil {
		if time.Now().After(rec.ExpiresAt) {
			// Expired claim: reset it in place so a fresh execution can
			// proceed; completeIdempotency will overwrite the response.
			if _, delErr := model.Query[models.IdempotencyRecord]().WhereEq("id", rec.ID).Delete(ctx); delErr != nil {
				return nil, false, delErr
			}
			h := hash
			newRec := models.IdempotencyRecord{
				WorkspaceID: wsID, Scope: scope, Key: key, RequestHash: &h,
				ExpiresAt: time.Now().Add(24 * time.Hour),
			}
			if err := model.Create(ctx, &newRec); err != nil {
				return nil, false, err
			}

			return &newRec, false, nil
		}

		return &rec, true, nil
	}
	if !isNotFound(err) {
		return nil, false, err
	}

	h := hash
	newRec := models.IdempotencyRecord{
		WorkspaceID: wsID, Scope: scope, Key: key, RequestHash: &h,
		ExpiresAt: time.Now().Add(24 * time.Hour),
	}
	if err := model.Create(ctx, &newRec); err != nil {
		// concurrent claim won; re-read
		rec2, err2 := model.Query[models.IdempotencyRecord]().WhereEq("workspace_id", wsID).WhereEq("scope", scope).WhereEq("key", key).First(ctx)
		if err2 == nil {
			return &rec2, true, nil
		}
		return nil, false, err
	}

	return &newRec, false, nil
}

func completeIdempotency(ctx context.Context, wsID int64, scope, key, body string, status int) error {
	rec, err := model.Query[models.IdempotencyRecord]().WhereEq("workspace_id", wsID).WhereEq("scope", scope).WhereEq("key", key).First(ctx)
	if err != nil {
		return err
	}
	bodyCopy, statusCopy := body, status

	return model.Update(ctx, &rec, db.Values{"response_body": &bodyCopy, "response_status": &statusCopy})
}
