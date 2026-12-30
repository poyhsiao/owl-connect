package triggers

import (
	"context"
	"encoding/json"
	"net/url"
	"time"

	"go.laravel.com/db"
	"go.laravel.com/model"

	"app/models"
	"app/services/contract"
	"app/services/runtime"
)

// ListSubscriptions returns the subscriptions owned by the Runtime Token
// without secrets.
func (s *Service) ListSubscriptions(ctx context.Context, token *models.RuntimeToken) ([]map[string]any, error) {
	query := model.Query[models.Trigger]().
		Scope(models.TriggerForWorkspace(token.WorkspaceID)).
		OrderBy("id")
	rows, err := query.Get(ctx)
	if err != nil {
		return nil, err
	}
	out := make([]map[string]any, 0, len(rows))
	for i := range rows {
		trigger := &rows[i]
		if trigger.TokenID != nil && *trigger.TokenID != token.ID {
			continue
		}
		if trigger.Mode == models.TriggerModeResourceSet {
			continue
		}
		out = append(out, map[string]any{
			"id":                trigger.ID,
			"mode":              trigger.Mode,
			"tokenId":           trigger.TokenID,
			"connectionId":      trigger.ConnectionID,
			"providerAccountId": trigger.ProviderAccountID,
			"triggerId":         trigger.TriggerID,
			"requestKey":        trigger.RequestKey,
			"status":            trigger.Status,
			"reconcileAt":       reconcileMillis(trigger),
		})
	}
	return out, nil
}

// CancelSubscription marks a subscription deleting and runs remote cleanup
// with its original credentials.
func (s *Service) CancelSubscription(ctx context.Context, token *models.RuntimeToken, id int64) error {
	ctx = contract.EnsureNetworkPolicy(ctx)
	trigger, err := s.ownedSubscription(ctx, token, id)
	if err != nil {
		return err
	}
	if trigger.Mode == models.TriggerModeResourceSet {
		return contract.Errorf(contract.ErrInvalidInput, "Cancel the owning resource subscriptions.")
	}
	if trigger.Status == models.TriggerDeleted || trigger.Status == models.TriggerAbandoned {
		return nil
	}
	now := time.Now()
	owner := randomToken(16)
	claimed, err := s.ClaimSubscription(ctx, trigger.ID, owner, now, now.Add(time.Minute))
	if err != nil {
		return err
	}
	if !claimed {
		return &contract.RuntimeError{Code: "invalid_input", Status: 409, Message: "Trigger subscription is busy"}
	}
	defer func() { _ = s.ReleaseSubscription(ctx, trigger.ID, owner) }()
	trigger.Status = models.TriggerDeleting
	trigger.ReconcileAt = &now
	if err := s.saveSubscription(ctx, trigger, owner, now); err != nil {
		return err
	}
	if err := s.cleanupSubscription(ctx, trigger, owner, now); err != nil {
		return err
	}
	return nil
}

// AbandonSubscription stops automatic cleanup and retains the record.
func (s *Service) AbandonSubscription(ctx context.Context, token *models.RuntimeToken, id int64) error {
	ctx = contract.EnsureNetworkPolicy(ctx)
	trigger, err := s.ownedSubscription(ctx, token, id)
	if err != nil {
		return err
	}
	if trigger.Mode == models.TriggerModeResourceSet {
		return contract.Errorf(contract.ErrInvalidInput, "Abandon the owning resource subscriptions.")
	}
	if trigger.Status == models.TriggerDeleted || trigger.Status == models.TriggerAbandoned {
		return nil
	}
	now := time.Now()
	owner := randomToken(16)
	claimed, err := s.ClaimSubscription(ctx, trigger.ID, owner, now, now.Add(time.Minute))
	if err != nil {
		return err
	}
	if !claimed {
		return &contract.RuntimeError{Code: "invalid_input", Status: 409, Message: "Trigger subscription is busy"}
	}
	defer func() { _ = s.ReleaseSubscription(ctx, trigger.ID, owner) }()
	if trigger.Mode == models.TriggerModeResource {
		if _, provider, ok := s.Catalog.Trigger(trigger.TriggerID); ok && provider.Service == trigger.Provider {
			if resourceExecutor, ok := provider.TriggerExecutor.(contract.TriggerResourceExecutor); ok {
				base := contract.TriggerExecuteRequest{
					TriggerID:         trigger.TriggerID,
					Operation:         models.TriggerResource,
					WorkspaceID:       trigger.WorkspaceID,
					Now:               now,
					ProviderAccountID: derefString(trigger.ProviderAccountID),
				}
				if err := s.releaseSharedResourceMember(ctx, trigger, resourceExecutor, base, now, true); err != nil {
					return err
				}
			}
		}
	}
	trigger.Status = models.TriggerAbandoned
	return s.saveSubscription(ctx, trigger, owner, now)
}

func (s *Service) ownedSubscription(ctx context.Context, token *models.RuntimeToken, id int64) (*models.Trigger, error) {
	trigger, err := model.Query[models.Trigger]().
		Scope(models.TriggerForWorkspace(token.WorkspaceID)).
		WhereEq("id", id).First(ctx)
	if err != nil {
		if isNotFound(err) {
			return nil, contract.Errorf(ErrTriggerNotFound, "Subscription not found")
		}
		return nil, err
	}
	if trigger.TokenID != nil && *trigger.TokenID != token.ID {
		return nil, contract.Errorf(ErrTriggerNotFound, "Subscription not found")
	}
	return &trigger, nil
}

func (s *Service) cleanupSubscription(ctx context.Context, trigger *models.Trigger, owner string, now time.Time) error {
	def, provider, ok := s.Catalog.Trigger(trigger.TriggerID)
	if !ok || provider.Service != trigger.Provider || provider.TriggerExecutor == nil {
		return contract.Errorf(ErrTriggerNotFound, "Trigger %s does not exist.", trigger.TriggerID)
	}
	var conn *models.Connection
	if trigger.ConnectionID != nil {
		c, err := model.Query[models.Connection]().
			Scope(models.ConnectionForWorkspace(trigger.WorkspaceID)).
			WhereEq("id", *trigger.ConnectionID).First(ctx)
		if err == nil {
			conn = &c
		}
	}
	credentials := ""
	providerAccountID := ""
	if conn == nil {
		return contract.Errorf(ErrTriggerConnectionError, "The subscription's original provider account is unavailable.")
	}
	if trigger.ProviderAccountID != nil && (conn.ProviderAccountID == nil || *conn.ProviderAccountID != *trigger.ProviderAccountID) {
		return contract.Errorf(ErrTriggerConnectionError, "The subscription's original provider account is unavailable.")
	}
	if conn != nil {
		providerAccountID = derefString(conn.ProviderAccountID)
		credentials = conn.CredentialJSON()
		if s.Credentials != nil {
			resolved, resolvedCredentials, err := s.Credentials.ResolveCredential(ctx, conn, provider)
			if err != nil {
				return err
			}
			conn = resolved
			credentials = resolvedCredentials
		} else if conn.Status != models.ConnectionActive {
			return contract.Errorf(contract.ErrConnectionInactive, "Connection %q is %s.", conn.Name, string(conn.Status))
		}
	}
	base := contract.TriggerExecuteRequest{
		TriggerID:          def.ID,
		Credentials:        credentials,
		ConnectionName:     defaultString(conn, "default"),
		ProviderAccountID:  providerAccountID,
		AuthType:           connectionAuthType(conn),
		ConnectionID:       connectionID(conn),
		ConnectionRevision: connectionRevision(conn),
		WorkspaceID:        trigger.WorkspaceID,
		Now:                now,
	}
	if trigger.Mode == models.TriggerModeResource {
		if resourceExecutor, ok := provider.TriggerExecutor.(contract.TriggerResourceExecutor); ok {
			if err := s.releaseSharedResourceMember(ctx, trigger, resourceExecutor, base, now, false); err != nil {
				return err
			}
			trigger.Status = models.TriggerDeleted
			return s.saveSubscription(ctx, trigger, owner, now)
		}
	}
	state := &contract.TriggerState{
		Checkpoint:   parseCheckpoint(trigger),
		Subscription: cloneMap(trigger.Subscription.V),
		SaveCheckpoint: func(value any) error {
			encoded, err := json.Marshal(value)
			if err != nil {
				return err
			}
			text := string(encoded)
			trigger.Checkpoint = &text
			return s.saveSubscription(ctx, trigger, owner, now)
		},
		SaveSubscription: func(subscription map[string]any, reconcileAt time.Time) error {
			trigger.Subscription = db.JSON[map[string]any]{V: cloneMap(subscription)}
			trigger.ReconcileAt = &reconcileAt
			return s.saveSubscription(ctx, trigger, owner, now)
		},
	}
	active := false
	callbackURL := derefString(trigger.EndpointURL)
	if trigger.CallbackNonce != nil && callbackURL != "" {
		if parsed, parseErr := url.Parse(callbackURL); parseErr == nil {
			query := parsed.Query()
			query.Set("connector_subscription", *trigger.CallbackNonce)
			parsed.RawQuery = query.Encode()
			callbackURL = parsed.String()
		}
	}
	input := map[string]any{
		"config":         nonNilMap(trigger.Config.V),
		"requestKey":     derefString(trigger.RequestKey),
		"endpointUrl":    callbackURL,
		"callbackSecret": trigger.DecryptedCallbackSecret(),
		"idempotencyKey": derefString(trigger.CallbackNonce),
		"active":         active,
		"subscriptionId": trigger.ID,
	}
	request := contract.TriggerExecuteRequest{
		TriggerID:          def.ID,
		Operation:          models.TriggerReconcile,
		Input:              input,
		Credentials:        credentials,
		ConnectionName:     defaultString(conn, "default"),
		ProviderAccountID:  providerAccountID,
		AuthType:           connectionAuthType(conn),
		ConnectionID:       connectionID(conn),
		ConnectionRevision: connectionRevision(conn),
		WorkspaceID:        trigger.WorkspaceID,
		Now:                now,
		State:              state,
	}
	if trigger.Mode == models.TriggerModeResource || trigger.Operation == models.TriggerResource {
		request.Operation = models.TriggerResource
	}
	out, err := provider.TriggerExecutor.Execute(ctx, request)
	if err != nil {
		return err
	}
	if record, ok := out.(map[string]any); ok && record["outcome"] == "ready" {
		trigger.Status = models.TriggerDeleted
		return s.saveSubscription(ctx, trigger, owner, now)
	}
	return nil
}

// MaintainSubscriptions runs one maintenance batch: revoking subscriptions
// whose owner token or connection is no longer allowed, and retrying pending
// cleanup.
func (s *Service) MaintainSubscriptions(ctx context.Context, now time.Time, limit int, onlyID int64) error {
	ctx = contract.EnsureNetworkPolicy(ctx)
	if limit <= 0 {
		limit = 10
	}
	// Maintenance runs deployment-wide, so this intentionally does not use a
	// single-workspace scope; each row keeps its own Workspace for cleanup.
	query := model.Query[models.Trigger]().
		WhereIn("status", []string{string(models.TriggerActive), string(models.TriggerDeleting)}).
		WhereNe("mode", string(models.TriggerModeResourceSet)).
		When(onlyID != 0, func(q *model.Builder[models.Trigger]) *model.Builder[models.Trigger] {
			return q.WhereEq("id", onlyID)
		}).
		When(onlyID == 0, func(q *model.Builder[models.Trigger]) *model.Builder[models.Trigger] {
			return q.WhereGroup(func(inner *model.Builder[models.Trigger]) *model.Builder[models.Trigger] {
				return inner.WhereNull("maintenance_at").OrWhereLe("maintenance_at", now)
			})
		}).
		WhereGroup(func(q *model.Builder[models.Trigger]) *model.Builder[models.Trigger] {
			return q.WhereNull("lease_until").OrWhereLe("lease_until", now)
		}).
		OrderBy("maintenance_at").
		OrderBy("id").
		Limit(limit)
	rows, err := query.Get(ctx)
	if err != nil {
		return err
	}
	for i := range rows {
		trigger := &rows[i]
		if onlyID != 0 && trigger.ID != onlyID {
			continue
		}
		if err := s.maintainOne(ctx, trigger, now); err != nil {
			continue
		}
	}
	return nil
}

func (s *Service) maintainOne(ctx context.Context, trigger *models.Trigger, now time.Time) error {
	owner := randomToken(16)
	claimed, err := s.ClaimSubscription(ctx, trigger.ID, owner, now, now.Add(time.Minute))
	if err != nil || !claimed {
		return err
	}
	defer func() { _ = s.ReleaseSubscription(ctx, trigger.ID, owner) }()
	if trigger.Status == models.TriggerActive && s.subscriptionStillAllowed(ctx, trigger) {
		maintenance := now.Add(time.Minute)
		trigger.MaintenanceAt = &maintenance
		_, err := model.Query[models.Trigger]().WhereEq("id", trigger.ID).Update(ctx, db.Values{"maintenance_at": maintenance})
		return err
	}
	if trigger.Status == models.TriggerActive {
		trigger.Status = models.TriggerDeleting
		trigger.ReconcileAt = &now
		if err := s.saveSubscription(ctx, trigger, owner, now); err != nil {
			return err
		}
	}
	return s.cleanupSubscription(ctx, trigger, owner, now)
}

func (s *Service) subscriptionStillAllowed(ctx context.Context, trigger *models.Trigger) bool {
	if trigger.TokenID == nil || trigger.ConnectionID == nil {
		return false
	}
	token, err := model.Query[models.RuntimeToken]().
		Scope(models.TokenForWorkspace(trigger.WorkspaceID)).
		WhereEq("id", *trigger.TokenID).First(ctx)
	if err != nil {
		return false
	}
	if token.IsRevoked() || token.IsExpired() {
		return false
	}
	conn, err := model.Query[models.Connection]().
		Scope(models.ConnectionForWorkspace(trigger.WorkspaceID)).
		WhereEq("id", *trigger.ConnectionID).First(ctx)
	if err != nil || conn.Status != models.ConnectionActive {
		return false
	}
	scope, err := runtime.ScopeFor(ctx, &token)
	if err != nil {
		return false
	}
	return scope.CheckTrigger(trigger.TriggerID) == nil && scope.CheckConnection(conn.Name) == nil
}

func defaultString(conn *models.Connection, fallback string) string {
	if conn == nil || conn.Name == "" {
		return fallback
	}
	return conn.Name
}

func connectionAuthType(conn *models.Connection) models.ConnectionAuthType {
	if conn == nil {
		return ""
	}
	return conn.AuthType
}

func connectionID(conn *models.Connection) int64 {
	if conn == nil {
		return 0
	}
	return conn.ID
}

func connectionRevision(conn *models.Connection) int64 {
	if conn == nil {
		return 0
	}
	return conn.Revision
}
