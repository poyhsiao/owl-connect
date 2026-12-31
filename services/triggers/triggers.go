package triggers

import (
	"context"
	"crypto/hmac"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"log/slog"
	"time"

	"go.laravel.com/db"
	"go.laravel.com/model"

	"app/models"
	"app/services/catalog"
	"app/services/contract"
	"app/services/runs"
	"app/services/runtime"
)

// ADR-0008 payload ceilings. A poll page keeps at most 100 events so the
// persisted checkpoint never skips over a truncated page.
const (
	maxWebhookBodyBytes = 64 * 1024
	maxJSONBodyBytes    = 160 * 1024
	maxEventsPerPoll    = 100
)

// Trigger wire errors (ADR-0006).
var (
	ErrTriggerNotFound         = contract.ErrTriggerNotFound
	ErrWebhookSignatureInvalid = &contract.RuntimeError{Code: "webhook_signature_invalid", Status: 401}
	ErrPayloadTooLarge         = &contract.RuntimeError{Code: "payload_too_large", Status: 413}
)

// SubscribeTriggerInput creates a persisted subscription for a catalog trigger.
type SubscribeTriggerInput struct {
	TriggerID  string
	Operation  models.TriggerOperation
	Connection string
	Secret     string
	Config     map[string]any
}

// Service owns subscription, execution, polling and webhook receipt.
type Service struct {
	Catalog     *catalog.Catalog
	Runs        runs.Writer
	Credentials runtime.CredentialResolver
}

// NewTriggerService builds the trigger service over a catalog, Run audit
// writer and credential resolver.
func NewTriggerService(c *catalog.Catalog, runWriter runs.Writer, credentials runtime.CredentialResolver) *Service {
	return &Service{Catalog: c, Runs: runWriter, Credentials: credentials}
}

// Subscribe validates the token trigger grant and persists an active trigger.
func (s *Service) Subscribe(ctx context.Context, token *models.RuntimeToken, in SubscribeTriggerInput) (*models.Trigger, error) {
	if token == nil {
		return nil, contract.Errorf(contract.ErrPolicyDenied, "A runtime token is required to subscribe to a trigger.")
	}
	def, provider, ok := s.Catalog.Trigger(in.TriggerID)
	if !ok {
		return nil, contract.Errorf(ErrTriggerNotFound, "Trigger %s does not exist.", in.TriggerID)
	}
	scope, err := runtime.ScopeFor(ctx, token)
	if err != nil {
		return nil, err
	}
	if err := scope.CheckTrigger(def.ID); err != nil {
		return nil, err
	}
	op := in.Operation
	if op == "" && len(def.Operations) > 0 {
		op = def.Operations[0]
	}
	if !triggerAllows(def, op) {
		return nil, contract.Errorf(contract.ErrTriggerOperationNotFound, "Operation %s is not supported by trigger %s.", op, def.ID)
	}
	config := make(map[string]any, len(in.Config)+2)
	for k, v := range in.Config {
		config[k] = v
	}
	connection := in.Connection
	if connection == "" {
		connection = "default"
	}
	config["connection"] = connection
	config["secret"] = in.Secret
	tokenID := token.ID
	trigger := &models.Trigger{
		WorkspaceID:  token.WorkspaceID,
		TokenID:      &tokenID,
		ConnectionID: findConnectionID(ctx, token.WorkspaceID, provider.Service, connection),
		Provider:     provider.Service,
		TriggerID:    def.ID,
		Operation:    op,
		Config:       db.JSON[map[string]any]{V: config},
		Status:       models.TriggerActive,
	}
	if err := model.Create(ctx, trigger); err != nil {
		return nil, err
	}
	return trigger, nil
}

// Execute runs one operation of a persisted trigger and audits the Run.
// A subscription is owned by the Runtime Token that created it: another token
// gets the same not-found answer as another Workspace (reference 0017).
func (s *Service) Execute(ctx context.Context, trigger *models.Trigger, op models.TriggerOperation, input map[string]any, tokenID int64) (any, error) {
	ctx = contract.EnsureNetworkPolicy(ctx)
	if trigger != nil && trigger.TokenID != nil && *trigger.TokenID != tokenID {
		return nil, contract.Errorf(ErrTriggerNotFound, "Trigger does not exist.")
	}
	return s.execute(ctx, trigger, op, input, models.CallerHTTP, &tokenID)
}

func (s *Service) execute(ctx context.Context, trigger *models.Trigger, op models.TriggerOperation, input map[string]any, caller models.RunCaller, tokenID *int64) (any, error) {
	ctx = contract.EnsureNetworkPolicy(ctx)
	if trigger == nil {
		return nil, contract.Errorf(ErrTriggerNotFound, "Trigger does not exist.")
	}
	started := time.Now()
	out, conn, err := s.dispatch(ctx, trigger, op, input)
	s.recordAudit(ctx, runs.Outcome{
		WorkspaceID:    trigger.WorkspaceID,
		RuntimeTokenID: tokenID,
		Caller:         caller,
		Provider:       trigger.Provider,
		Kind:           models.RunKindTrigger,
		Action:         trigger.TriggerID,
		Connection:     conn,
		Input:          input,
		Output:         out,
		Err:            err,
		DurationMs:     int(time.Since(started).Milliseconds()),
	})
	if err != nil {
		return nil, err
	}
	return out, nil
}

func (s *Service) dispatch(ctx context.Context, trigger *models.Trigger, op models.TriggerOperation, input map[string]any) (any, *models.Connection, error) {
	def, provider, ok := s.Catalog.Trigger(trigger.TriggerID)
	if !ok || provider.Service != trigger.Provider {
		return nil, nil, contract.Errorf(ErrTriggerNotFound, "Trigger %s does not exist.", trigger.TriggerID)
	}
	if !triggerAllows(def, op) {
		return nil, nil, contract.Errorf(contract.ErrTriggerOperationNotFound, "Operation %s is not supported by trigger %s.", op, def.ID)
	}
	if provider.TriggerExecutor == nil {
		return nil, nil, &contract.RuntimeError{Code: "executor_unavailable", Status: 502, Message: "Provider " + provider.Service + " has no trigger executor."}
	}
	if b, err := json.Marshal(input); err == nil && len(b) > maxJSONBodyBytes {
		return nil, nil, contract.Errorf(ErrPayloadTooLarge, "Trigger input exceeds 160 KiB.")
	}
	name, _ := trigger.Config.V["connection"].(string)
	if name == "" {
		name = "default"
	}
	var conn *models.Connection
	if trigger.ConnectionID != nil {
		if c, err := model.Query[models.Connection]().
			Scope(models.ConnectionForWorkspace(trigger.WorkspaceID)).
			WhereEq("id", *trigger.ConnectionID).First(ctx); err == nil {
			conn = &c
		}
	} else if c, err := model.Query[models.Connection]().
		Scope(models.ConnectionForWorkspace(trigger.WorkspaceID)).
		WhereEq("provider", provider.Service).
		WhereEq("name", name).First(ctx); err == nil {
		conn = &c
	}
	credentials := ""
	if conn != nil {
		if s.Credentials != nil {
			resolved, resolvedCredentials, err := s.Credentials.ResolveCredential(ctx, conn, provider)
			if err != nil {
				return nil, conn, err
			}
			conn = resolved
			credentials = resolvedCredentials
		} else if conn.Status != models.ConnectionActive {
			return nil, conn, contract.Errorf(contract.ErrConnectionInactive, "Connection %q is %s.", conn.Name, string(conn.Status))
		} else {
			credentials = conn.CredentialJSON()
		}
		name = conn.Name
	}
	var providerAccountID string
	var authType models.ConnectionAuthType
	var connectionID, connectionRevision int64
	if conn != nil {
		if conn.ProviderAccountID != nil {
			providerAccountID = *conn.ProviderAccountID
		}
		authType = conn.AuthType
		connectionID = conn.ID
		connectionRevision = conn.Revision
	}
	out, err := provider.TriggerExecutor.Execute(ctx, contract.TriggerExecuteRequest{
		TriggerID:          def.ID,
		Operation:          op,
		Input:              input,
		Credentials:        credentials,
		ConnectionName:     name,
		ProviderAccountID:  providerAccountID,
		AuthType:           authType,
		ConnectionID:       connectionID,
		ConnectionRevision: connectionRevision,
		WorkspaceID:        trigger.WorkspaceID,
		Now:                time.Now(),
	})
	return out, conn, err
}

// Poll runs the trigger read/reconcile operation and advances its checkpoint.
func (s *Service) Poll(ctx context.Context, triggerID int64) error {
	ctx = contract.EnsureNetworkPolicy(ctx)
	trigger, err := findTriggerByID(ctx, triggerID)
	if err != nil {
		return err
	}
	if trigger.Status != models.TriggerActive {
		return nil
	}
	if trigger.Mode != "" || trigger.Operation == models.TriggerReceive || trigger.Operation == models.TriggerResource || trigger.Operation == models.TriggerSource {
		return nil
	}
	op := trigger.Operation
	if op != models.TriggerReconcile {
		op = models.TriggerRead
	}
	out, err := s.execute(ctx, &trigger, op, triggerInput(&trigger), models.CallerWeb, nil)
	if err != nil {
		return err
	}
	if bounded, err := limitPollOutput(out); err != nil {
		return err
	} else {
		out = bounded
	}
	cursor, ok := checkpointFrom(out)
	if !ok {
		return nil
	}
	return model.Update(ctx, &trigger, db.Values{"checkpoint": &cursor})
}

// ReceiveWebhook verifies the HMAC signature before any Run is recorded.
// Webhook calls carry no Runtime Token; the trigger binds both the workspace
// and the provider (ADR-0008).
func (s *Service) ReceiveWebhook(ctx context.Context, triggerID int64, body []byte, signature string) (any, error) {
	ctx = contract.EnsureNetworkPolicy(ctx)
	if len(body) > maxWebhookBodyBytes {
		return nil, contract.Errorf(ErrPayloadTooLarge, "Webhook body exceeds 64 KiB.")
	}
	trigger, err := findTriggerByID(ctx, triggerID)
	if err != nil {
		return nil, err
	}
	secret, _ := trigger.Config.V["secret"].(string)
	if !validWebhookSignature(body, secret, signature) {
		return nil, contract.Errorf(ErrWebhookSignatureInvalid, "Invalid webhook signature.")
	}
	payload := map[string]any{}
	if len(body) > 0 {
		if err := json.Unmarshal(body, &payload); err != nil || payload == nil {
			return nil, &contract.RuntimeError{Code: "invalid_webhook_payload", Status: 400, Message: "Webhook body must be a JSON object."}
		}
	}
	return s.execute(ctx, &trigger, models.TriggerReceive, payload, models.CallerWeb, nil)
}

// findConnectionID resolves the subscription's Connection at subscribe time so
// later renames or credential rotations still deliver to the same connection.
// A missing connection leaves the subscription unbound; dispatch falls back to
// the configured name.
func findConnectionID(ctx context.Context, workspaceID int64, provider, name string) *int64 {
	conn, err := model.Query[models.Connection]().
		Scope(models.ConnectionForWorkspace(workspaceID)).
		WhereEq("provider", provider).
		WhereEq("name", name).First(ctx)
	if err != nil {
		return nil
	}
	id := conn.ID
	return &id
}

func findTriggerByID(ctx context.Context, id int64) (models.Trigger, error) {
	trigger, err := model.Find[models.Trigger](ctx, id)
	if err != nil {
		if isNotFound(err) {
			return models.Trigger{}, contract.Errorf(ErrTriggerNotFound, "Trigger %d does not exist.", id)
		}
		return models.Trigger{}, err
	}
	return trigger, nil
}

func (s *Service) recordAudit(ctx context.Context, outcome runs.Outcome) {
	runs.RecordAudit(ctx, slog.Default(), s.Runs, outcome)
}

func isNotFound(err error) bool {
	var notFound *db.NotFoundError
	return errors.As(err, &notFound)
}

func triggerAllows(def contract.TriggerDefinition, op models.TriggerOperation) bool {
	for _, candidate := range def.Operations {
		if candidate == op {
			return true
		}
	}
	return false
}

func triggerInput(trigger *models.Trigger) map[string]any {
	config := make(map[string]any, len(trigger.Config.V))
	in := make(map[string]any, len(trigger.Config.V)+2)
	for k, v := range trigger.Config.V {
		if k == "secret" {
			continue
		}
		config[k] = v
		in[k] = v
	}
	in["config"] = config
	if trigger.Checkpoint != nil {
		in["cursor"] = *trigger.Checkpoint
	}
	return in
}

func checkpointFrom(out any) (string, bool) {
	b, err := json.Marshal(out)
	if err != nil {
		return "", false
	}
	var result struct {
		NextCursor string `json:"nextCursor"`
		Events     []struct {
			Cursor string `json:"cursor"`
		} `json:"events"`
		Checkpoint json.RawMessage `json:"checkpoint"`
	}
	if err := json.Unmarshal(b, &result); err != nil {
		return "", false
	}
	if len(result.Events) > maxEventsPerPoll {
		result.Events = result.Events[:maxEventsPerPoll]
		last := result.Events[len(result.Events)-1].Cursor
		if last == "" {
			return "", false
		}
		return last, true
	}
	if result.NextCursor != "" {
		return result.NextCursor, true
	}
	if len(result.Checkpoint) > 0 && string(result.Checkpoint) != "null" {
		return string(result.Checkpoint), true
	}
	return "", false
}

func validWebhookSignature(body []byte, secret, signature string) bool {
	if secret == "" || signature == "" {
		return false
	}
	mac := hmac.New(sha256.New, []byte(secret))
	mac.Write(body)
	expected := "sha256=" + hex.EncodeToString(mac.Sum(nil))
	return hmac.Equal([]byte(signature), []byte(expected))
}
