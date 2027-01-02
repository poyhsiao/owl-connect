package triggers

import (
	"context"
	"errors"
	"net/url"
	"time"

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
	return withLease(s, ctx, trigger, func(lease *leaseSession) error {
		trigger.Status = models.TriggerDeleting
		trigger.ReconcileAt = &lease.now
		if err := lease.Save(); err != nil {
			return err
		}
		return s.cleanupSubscription(ctx, trigger, lease)
	})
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
	return withLease(s, ctx, trigger, func(lease *leaseSession) error {
		if trigger.Mode == models.TriggerModeResource {
			if _, provider, ok := s.Catalog.Trigger(trigger.TriggerID); ok && provider.Service == trigger.Provider {
				if resourceExecutor, ok := provider.TriggerExecutor.(contract.TriggerResourceExecutor); ok {
					base := contract.TriggerExecuteRequest{
						TriggerID:         trigger.TriggerID,
						Operation:         models.TriggerResource,
						WorkspaceID:       trigger.WorkspaceID,
						Now:               lease.now,
						ProviderAccountID: derefString(trigger.ProviderAccountID),
					}
					if err := s.releaseSharedResourceMember(ctx, trigger, resourceExecutor, base, true); err != nil {
						return err
					}
				}
			}
		}
		trigger.Status = models.TriggerAbandoned
		return lease.Save()
	})
}

// cleanupConnectionIdentity resolves the Connection used for remote cleanup
// and checks that it still belongs to the subscription's provider account.
func (s *Service) cleanupConnectionIdentity(ctx context.Context, trigger *models.Trigger, conn *models.Connection, provider *contract.Provider) (*models.Connection, string, error) {
	conn, credentials, err := runtime.ResolveExecutionCredential(ctx, s.Credentials, conn, provider)
	if err != nil {
		return nil, "", err
	}
	if trigger.ProviderAccountID != nil && (conn.ProviderAccountID == nil || *conn.ProviderAccountID != *trigger.ProviderAccountID) {
		return nil, "", contract.Errorf(ErrTriggerConnectionError, "The subscription's original provider account is unavailable.")
	}

	return conn, credentials, nil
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

func (s *Service) cleanupSubscription(ctx context.Context, trigger *models.Trigger, lease *leaseSession) error {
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
	if conn == nil {
		return contract.Errorf(ErrTriggerConnectionError, "The subscription's original provider account is unavailable.")
	}
	conn, credentials, err := s.cleanupConnectionIdentity(ctx, trigger, conn, provider)
	if err != nil {
		return err
	}
	providerAccountID := derefString(conn.ProviderAccountID)
	base := contract.TriggerExecuteRequest{
		TriggerID:          def.ID,
		Credentials:        credentials,
		ConnectionName:     defaultString(conn, "default"),
		ProviderAccountID:  providerAccountID,
		AuthType:           connectionAuthType(conn),
		ConnectionID:       connectionID(conn),
		ConnectionRevision: connectionRevision(conn),
		WorkspaceID:        trigger.WorkspaceID,
		Now:                lease.now,
	}
	if trigger.Mode == models.TriggerModeResource {
		if resourceExecutor, ok := provider.TriggerExecutor.(contract.TriggerResourceExecutor); ok {
			if err := s.releaseSharedResourceMember(ctx, trigger, resourceExecutor, base, false); err != nil {
				return err
			}
			trigger.Status = models.TriggerDeleted
			return lease.Save()
		}
	}
	state := lease.State()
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
		Now:                lease.now,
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
		return lease.Save()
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
		if err := s.maintainOne(ctx, trigger); err != nil {
			continue
		}
	}
	return nil
}

func (s *Service) maintainOne(ctx context.Context, trigger *models.Trigger) error {
	err := withLease(s, ctx, trigger, func(lease *leaseSession) error {
		if trigger.Status == models.TriggerActive && s.subscriptionStillAllowed(ctx, trigger) {
			return lease.Touch()
		}
		if trigger.Status == models.TriggerActive {
			trigger.Status = models.TriggerDeleting
			trigger.ReconcileAt = &lease.now
			if err := lease.Save(); err != nil {
				return err
			}
		}
		return s.cleanupSubscription(ctx, trigger, lease)
	})
	if errors.Is(err, errLeaseBusy) {
		return nil
	}
	return err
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
