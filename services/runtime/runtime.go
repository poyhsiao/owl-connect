package runtime

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"net/http"
	"strconv"
	"strings"
	"sync"
	"time"

	"go.laravel.com/db"
	"go.laravel.com/model"

	"app/models"
	"app/services/catalog"
	"app/services/contract"
	"app/services/runs"
)

const (
	// The HTTP body parser rejects JSON deeper than 64 levels, so guard below it
	// to keep the runtime's own depth error reachable on idempotent requests.
	maxActionInputDepth   = 50
	maxIdempotencyKeySize = 255
)

// ExecuteActionInput is one POST /v1/actions/{actionId} call.
type ExecuteActionInput struct {
	ActionID       string
	ConnectionName string
	ConnectionID   string
	Input          map[string]any
	IdempotencyKey string
	Caller         models.RunCaller
}

// ExecuteActionResult is the outcome of an action call, replayable verbatim
// under an idempotency key. A failed replayed response returns Status >= 400
// with a nil error; HTTP callers restore the failure via ReplayedRuntimeError.
type ExecuteActionResult struct {
	Status            int
	Body              string
	RemoteExecutionID string
}

// Runtime is the action and proxy execution pipeline. Its collaborators are
// injected: the catalog it resolves definitions from, file transit for proxy
// inputs, and the Run audit writer.
type Runtime struct {
	Catalog     *catalog.Catalog
	Files       FileTransit
	Runs        runs.Writer
	Credentials CredentialResolver
	// SaaS executes hosted connections remotely. It is nil in local-only
	// test runtimes, which makes hosted connections fail explicitly instead of
	// falling back to a local executor.
	SaaS SaaSExecutor
	// Marketplace resolves configured Marketplace actions.
	Marketplace *catalog.Marketplace
	// resolvedSchemas caches compiled action input schemas by schema content.
	resolvedSchemas sync.Map
}

// NewRuntime builds the runtime pipeline over a catalog, file transit, Run
// audit writer and credential resolver.
func NewRuntime(c *catalog.Catalog, files FileTransit, runWriter runs.Writer, credentials CredentialResolver) *Runtime {
	return &Runtime{Catalog: c, Files: files, Runs: runWriter, Credentials: credentials}
}

// ExecuteAction runs one action for a workspace under a runtime token:
// policy check, connection resolution, executor call, Run audit, and
// idempotent replay (24h) when an Idempotency-Key is supplied.
func (rt *Runtime) ExecuteAction(ctx context.Context, token *models.RuntimeToken, in ExecuteActionInput) (ExecuteActionResult, error) {
	wsID := token.WorkspaceID

	if in.IdempotencyKey != "" {
		key := strings.TrimSpace(in.IdempotencyKey)
		if key == "" || len(key) > maxIdempotencyKeySize {
			return ExecuteActionResult{}, &contract.RuntimeError{
				Code: "invalid_input", Status: http.StatusBadRequest,
				Message: "Idempotency-Key must be non-empty and at most 255 UTF-8 bytes.",
			}
		}
		in.IdempotencyKey = key
	}
	reqHash := ""
	if in.IdempotencyKey != "" {
		// Input depth is guarded while canonicalizing the idempotency fingerprint.
		if err := validateInputDepth(in.Input, 0); err != nil {
			return ExecuteActionResult{}, err
		}
		reqHash = requestHash(in, token.ID)
		if rec, found, err := claimIdempotency(ctx, wsID, "action:"+in.ActionID, in.IdempotencyKey, reqHash); err != nil {
			return ExecuteActionResult{}, err
		} else if found {
			if rec.RequestHash != nil && *rec.RequestHash != reqHash {
				return ExecuteActionResult{}, &contract.RuntimeError{Code: "idempotency_key_conflict", Status: 409, Message: "Idempotency key already used for a different request."}
			}
			if rec.ResponseBody == nil || rec.ResponseStatus == nil {
				return ExecuteActionResult{}, &contract.RuntimeError{Code: "idempotency_request_in_progress", Status: 409, Message: "An identical request is still in progress."}
			}
			result := ExecuteActionResult{Status: *rec.ResponseStatus, Body: *rec.ResponseBody}
			if rec.RemoteExecutionID != nil {
				result.RemoteExecutionID = *rec.RemoteExecutionID
			}
			return result, nil
		}
	}

	started := time.Now()
	outcome, runErr := rt.dispatchAction(ctx, token, in)
	outcome.WorkspaceID = wsID
	if token.ID > 0 {
		outcome.RuntimeTokenID = &token.ID
	}
	outcome.Caller = in.Caller
	outcome.Err = runErr
	applyErrorMetadata(&outcome, runErr)
	outcome.DurationMs = int(time.Since(started).Milliseconds())
	rt.recordAudit(ctx, outcome)

	status := outcome.HTTPStatus()
	body, err := json.Marshal(outcome.Output)
	if err != nil {
		return ExecuteActionResult{}, err
	}
	if runErr != nil {
		body, err = json.Marshal(failureBody(runErr))
		if err != nil {
			return ExecuteActionResult{}, err
		}
		var runtimeErr *contract.RuntimeError
		if !errors.As(runErr, &runtimeErr) {
			status = http.StatusInternalServerError
		}
	}

	if in.IdempotencyKey != "" {
		if err := completeIdempotency(ctx, wsID, "action:"+in.ActionID, in.IdempotencyKey, string(body), status, outcome.RemoteExecutionID); err != nil {
			return ExecuteActionResult{}, err
		}
	}

	if runErr != nil {
		return ExecuteActionResult{Status: status, Body: string(body), RemoteExecutionID: outcome.RemoteExecutionID}, runErr
	}

	return ExecuteActionResult{Status: status, Body: string(body), RemoteExecutionID: outcome.RemoteExecutionID}, nil
}

// ReplayedRuntimeError reconstructs a stored failed response so HTTP callers
// can restore the original status, Retry-After and remote execution headers.
func ReplayedRuntimeError(status int, body string) error {
	var payload struct {
		ErrorCode         string `json:"errorCode"`
		Error             string `json:"error"`
		RemoteExecutionID string `json:"remoteExecutionId"`
		FailureKind       string `json:"failureKind"`
		RetryAfter        string `json:"retryAfter"`
		Data              any    `json:"data"`
	}
	decoder := json.NewDecoder(strings.NewReader(body))
	decoder.UseNumber()
	_ = decoder.Decode(&payload)
	if payload.ErrorCode == "" {
		payload.ErrorCode = "internal_error"
	}

	return &contract.RuntimeError{
		Code:              payload.ErrorCode,
		Status:            status,
		Message:           payload.Error,
		FailureKind:       payload.FailureKind,
		RetryAfter:        payload.RetryAfter,
		RemoteExecutionID: payload.RemoteExecutionID,
		Details:           payload.Data,
	}
}

func failureBody(err error) map[string]any {
	body := map[string]any{"errorCode": "internal_error", "error": err.Error()}
	var runtimeErr *contract.RuntimeError
	if !errors.As(err, &runtimeErr) {
		return body
	}
	body["errorCode"] = runtimeErr.Code
	body["error"] = runtimeErr.Message
	if runtimeErr.RemoteExecutionID != "" {
		body["remoteExecutionId"] = runtimeErr.RemoteExecutionID
	}
	if runtimeErr.FailureKind != "" {
		body["failureKind"] = runtimeErr.FailureKind
	}
	if runtimeErr.RetryAfter != "" {
		body["retryAfter"] = runtimeErr.RetryAfter
	}
	if runtimeErr.Details != nil {
		body["data"] = runtimeErr.Details
	}

	return body
}

func (rt *Runtime) dispatchAction(ctx context.Context, token *models.RuntimeToken, in ExecuteActionInput) (runs.Outcome, error) {
	ctx = contract.EnsureNetworkPolicy(ctx)
	out := runs.Outcome{Action: in.ActionID, Kind: models.RunKindAction}
	def, provider, ok := rt.Catalog.Action(in.ActionID)
	if !ok {
		return out, contract.Errorf(contract.ErrActionNotFound, "Action %s does not exist.", in.ActionID)
	}
	out.Provider = provider.Service

	scope, err := ScopeFor(ctx, token)
	if err != nil {
		return out, err
	}
	if err := scope.CheckAction(def.ID); err != nil {
		decision := scope.DecideAction(def.ID)
		out.Policy = &decision
		return out, err
	}

	target, err := rt.resolveTarget(ctx, token, scope, provider.Service, in.ConnectionName, in.ConnectionID)
	if err != nil {
		return out, err
	}
	if err := rt.validateActionInput(def.InputSchema, in.Input); err != nil {
		return out, err
	}
	out.Provider = provider.Service
	out.Connection = target.connection

	switch target.kind {
	case targetSaas:
		if rt.SaaS == nil {
			return out, contract.RemoteError("oauth_source_unavailable", "SaaS execution is unavailable.", http.StatusServiceUnavailable, "unavailable", "", "")
		}
		output, remoteID, err := rt.SaaS.ExecuteAction(ctx, target.connection, def.ID, in.Input)
		if err != nil {
			return out, err
		}
		out.Action = def.ID
		out.Input = in.Input
		out.Output = output
		out.Status = 200
		out.RemoteExecutionID = remoteID

		return out, nil
	case targetMarketplace:
		if rt.Marketplace == nil {
			return out, &contract.RuntimeError{Code: "connection_not_found", Status: http.StatusNotFound, Message: "The selected Marketplace connection does not support this action."}
		}
		output, err := rt.Marketplace.Execute(ctx, def.ID, target.marketplaceKey, in.Input)
		if err != nil {
			return out, marketplaceRuntimeError(err)
		}
		out.Action = def.ID
		out.Connection = nil
		out.Input = in.Input
		out.Output = output
		out.Status = 200

		return out, nil
	}

	conn := target.connection
	if provider.Executor == nil {
		return out, &contract.RuntimeError{Code: "executor_unavailable", Status: 502, Message: "Provider " + provider.Service + " has no executor."}
	}

	credentials := conn.CredentialJSON()
	if rt.Credentials != nil {
		resolved, resolvedCredentials, err := rt.Credentials.ResolveCredential(ctx, conn, provider)
		if err != nil {
			return out, err
		}
		conn = resolved
		credentials = resolvedCredentials
		out.Connection = conn
	}

	output, err := provider.Executor.Execute(ctx, contract.ExecuteRequest{
		ActionID:       def.ID,
		Input:          in.Input,
		Credentials:    credentials,
		ConnectionName: conn.Name,
		Token:          token,
	})
	if err != nil {
		return out, err
	}

	out.Action = def.ID
	out.Input = in.Input
	out.Output = output
	out.Status = 200

	return out, nil
}

func loadPolicy(ctx context.Context, wsID int64) (*models.RuntimePolicy, error) {
	p, err := model.Query[models.RuntimePolicy]().Scope(models.RuntimePolicyForWorkspace(wsID)).First(ctx)
	if err != nil {
		if isNotFound(err) {
			return &models.RuntimePolicy{WorkspaceID: wsID}, nil
		}
		return nil, err
	}

	return &p, nil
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

// matchesProxyRule treats `service.*` as covering the bare service too,
// because proxies are addressed by service name.
func matchesProxyRule(rules []string, service string) bool {
	return matchesRule(rules, service) || matchesRule(rules, service+".")
}

func resolveConnection(ctx context.Context, token *models.RuntimeToken, scope *Scope, service, name, connectionID string) (*models.Connection, error) {
	query := func() *model.Builder[models.Connection] {
		return model.Query[models.Connection]().
			Scope(models.ConnectionForWorkspace(token.WorkspaceID)).
			WhereEq("provider", service)
	}

	var byID *models.Connection
	if connectionID != "" {
		c, err := findConnectionByID(ctx, query(), connectionID)
		if err != nil {
			return nil, err
		}
		byID = c
	}
	var byName *models.Connection
	if name != "" {
		c, err := query().WhereEq("name", name).First(ctx)
		if err != nil {
			if isNotFound(err) {
				return nil, contract.Errorf(contract.ErrConnectionNotFound, "Connection %q for provider %s does not exist.", name, service)
			}
			return nil, err
		}
		byName = &c
	}
	var c *models.Connection
	switch {
	case byID != nil && byName != nil:
		if byID.ID != byName.ID {
			return nil, &contract.RuntimeError{
				Code: "invalid_input", Status: http.StatusBadRequest,
				Message: "Connection alias and connection id identify different connections.",
			}
		}
		c = byID
	case byID != nil:
		c = byID
	case byName != nil:
		c = byName
	default:
		row, err := query().WhereEq("name", "default").First(ctx)
		if err != nil {
			if isNotFound(err) {
				return nil, contract.Errorf(contract.ErrConnectionNotFound, "Connection %q for provider %s does not exist.", "default", service)
			}
			return nil, err
		}
		c = &row
	}

	if err := scope.CheckConnection(c.Name); err != nil {
		return nil, err
	}

	if c.Status != models.ConnectionActive {
		if c.Status == models.ConnectionReauthRequired && c.AuthType == models.AuthOAuth2 {
			return nil, contract.Errorf(contract.ErrOAuthReauthRequired, "OAuth authorization is no longer valid. Reconnect %s.", c.Provider)
		}
		return nil, contract.Errorf(contract.ErrConnectionInactive, "Connection %q is %s.", c.Name, string(c.Status))
	}

	return c, nil
}

func findConnectionByID(ctx context.Context, q *model.Builder[models.Connection], id string) (*models.Connection, error) {
	if numeric, err := strconv.ParseInt(id, 10, 64); err == nil {
		c, err := q.WhereEq("id", numeric).First(ctx)
		if err != nil {
			return nil, connectionIDNotFound()
		}
		return &c, nil
	}
	c, err := q.WhereEq("provider_account_id", id).First(ctx)
	if err != nil {
		return nil, connectionIDNotFound()
	}

	return &c, nil
}

func connectionIDNotFound() error {
	return contract.Errorf(contract.ErrConnectionNotFound, "Connection id does not exist in this workspace.")
}

// validateInputDepth rejects inputs nested deeper than maxActionInputDepth
// before idempotency fingerprinting or executor dispatch.
func validateInputDepth(value any, depth int) error {
	if depth > maxActionInputDepth {
		return &contract.RuntimeError{
			Code: "invalid_input", Status: http.StatusBadRequest,
			Message: "Input exceeds the maximum nesting depth of 50.",
		}
	}
	switch typed := value.(type) {
	case map[string]any:
		for _, v := range typed {
			if err := validateInputDepth(v, depth+1); err != nil {
				return err
			}
		}
	case []any:
		for _, v := range typed {
			if err := validateInputDepth(v, depth+1); err != nil {
				return err
			}
		}
	}

	return nil
}

func requestHash(in ExecuteActionInput, tokenID int64) string {
	identity := fmt.Sprintf("%s|%s|%d|", in.ActionID, in.ConnectionName, tokenID)
	if in.ConnectionID != "" {
		identity = fmt.Sprintf("%s|%s|%s|%d|", in.ActionID, in.ConnectionName, in.ConnectionID, tokenID)
	}
	h := sha256.New()
	h.Write([]byte(identity))
	if b, err := json.Marshal(in.Input); err == nil {
		h.Write(b)
	}

	return hex.EncodeToString(h.Sum(nil))
}

func claimIdempotency(ctx context.Context, wsID int64, scope, key, hash string) (*models.IdempotencyRecord, bool, error) {
	rec, err := model.Query[models.IdempotencyRecord]().
		Scope(models.IdempotencyRecordForWorkspace(wsID)).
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
		rec2, err2 := model.Query[models.IdempotencyRecord]().Scope(models.IdempotencyRecordForWorkspace(wsID)).WhereEq("scope", scope).WhereEq("key", key).First(ctx)
		if err2 == nil {
			return &rec2, true, nil
		}
		return nil, false, err
	}

	return &newRec, false, nil
}

func completeIdempotency(ctx context.Context, wsID int64, scope, key, body string, status int, remoteExecutionID string) error {
	rec, err := model.Query[models.IdempotencyRecord]().Scope(models.IdempotencyRecordForWorkspace(wsID)).WhereEq("scope", scope).WhereEq("key", key).First(ctx)
	if err != nil {
		return err
	}
	bodyCopy, statusCopy := body, status
	values := db.Values{"response_body": &bodyCopy, "response_status": &statusCopy}
	var remoteID *string
	if remoteExecutionID != "" {
		remoteID = &remoteExecutionID
	}
	if remoteID != nil {
		values["remote_execution_id"] = remoteID
	}

	return model.Update(ctx, &rec, values)
}

// recordAudit writes one outcome through the injected Writer. Auditing is
// best-effort: the execution already happened and its result is real, so a
// write failure is logged, never returned as the execution result.
func (rt *Runtime) recordAudit(ctx context.Context, outcome runs.Outcome) {
	runs.RecordAudit(ctx, slog.Default(), rt.Runs, outcome)
}

func isNotFound(err error) bool {
	var notFound *db.NotFoundError

	return errors.As(err, &notFound)
}
