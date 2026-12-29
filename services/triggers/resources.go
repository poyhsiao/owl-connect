package triggers

import (
	"context"
	"strconv"
	"time"

	"go.laravel.com/db"
	"go.laravel.com/model"

	"app/models"
	"app/services/contract"
)

func (s *Service) executeSharedResource(
	ctx context.Context,
	token *models.RuntimeToken,
	provider *contract.Provider,
	conn *models.Connection,
	base contract.TriggerExecuteRequest,
	req OperationRequest,
	resourceExecutor contract.TriggerResourceExecutor,
) (any, error) {
	config := nonNilMap(req.Config)
	if req.RequestKey == "" {
		return nil, contract.Errorf(contract.ErrInvalidInput, "requestKey is required.")
	}
	active := true
	if req.Active != nil {
		active = *req.Active
	}
	now := base.Now
	consumer, err := s.findSubscription(ctx, token, provider.Service, base.TriggerID, conn.ID, req.RequestKey)
	if err != nil && !isNotFound(err) {
		return nil, err
	}
	if consumer == nil {
		if !active {
			return map[string]any{"outcome": "ready", "subscription": map[string]any{}}, nil
		}
		requestKey := req.RequestKey
		consumer = &models.Trigger{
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
		if err := model.Create(ctx, consumer); err != nil {
			return nil, err
		}
	} else {
		if consumer.Status == models.TriggerAbandoned {
			return nil, contract.Errorf(ErrTriggerAbandoned, "Create a new request key after abandoning cleanup.")
		}
		if consumer.Status == models.TriggerDeleted && !active {
			return map[string]any{
				"outcome":      "ready",
				"checkpoint":   parseCheckpoint(consumer),
				"subscription": map[string]any{"id": consumer.ID},
				"reconcileAt":  reconcileMillis(consumer),
			}, nil
		}
		if !sameJSON(consumer.Config.V, config) {
			return nil, contract.Errorf(contract.ErrInvalidInput, "Resource request key is bound to another configuration")
		}
		if consumer.Status == models.TriggerDeleted && active {
			consumer.Status = models.TriggerActive
			consumer.Subscription = db.JSON[map[string]any]{V: map[string]any{}}
			consumer.ReconcileAt = &now
			if err := model.Update(ctx, consumer, db.Values{"status": consumer.Status, "subscription": consumer.Subscription, "reconcile_at": now}); err != nil {
				return nil, err
			}
		}
		if active && consumer.Status == models.TriggerDeleting {
			return nil, contract.Errorf(contract.ErrInvalidInput, "Resource subscription is being deleted")
		}
	}
	owner := randomToken(16)
	claimed, err := s.ClaimSubscription(ctx, consumer.ID, owner, now, now.Add(time.Minute))
	if err != nil {
		return nil, err
	}
	if !claimed {
		return nil, &contract.RuntimeError{Code: "invalid_input", Status: 409, Message: "Trigger subscription is busy"}
	}
	defer func() { _ = s.ReleaseSubscription(ctx, consumer.ID, owner) }()
	if !active && consumer.Status != models.TriggerDeleting && consumer.Status != models.TriggerDeleted {
		consumer.Status = models.TriggerDeleting
		consumer.ReconcileAt = &now
		if err := s.saveSubscription(ctx, consumer, owner, now); err != nil {
			return nil, err
		}
	}
	subscriptions, err := resourceExecutor.ResourceSubscriptions(config)
	if err != nil {
		return nil, err
	}
	for _, subscription := range subscriptions {
		if err := s.applySharedResource(ctx, base, provider, conn, consumer, subscription, active, resourceExecutor, now); err != nil {
			return nil, err
		}
	}
	if !active {
		consumer.Status = models.TriggerDeleted
		if err := s.saveSubscription(ctx, consumer, owner, now); err != nil {
			return nil, err
		}
	}
	return map[string]any{
		"outcome":      "ready",
		"checkpoint":   parseCheckpoint(consumer),
		"subscription": map[string]any{"id": consumer.ID},
		"reconcileAt":  reconcileMillis(consumer),
	}, nil
}

func (s *Service) applySharedResource(
	ctx context.Context,
	base contract.TriggerExecuteRequest,
	provider *contract.Provider,
	conn *models.Connection,
	consumer *models.Trigger,
	subscription contract.TriggerResourceSubscription,
	active bool,
	resourceExecutor contract.TriggerResourceExecutor,
	now time.Time,
) error {
	key := subscription.Key
	shared, err := s.findSharedResource(ctx, consumer.WorkspaceID, provider.Service, consumer.TriggerID, key, conn.ProviderAccountID)
	if err != nil && !isNotFound(err) {
		return err
	}
	if shared == nil {
		shared = &models.Trigger{
			WorkspaceID:        consumer.WorkspaceID,
			ConnectionID:       &conn.ID,
			Provider:           provider.Service,
			TriggerID:          consumer.TriggerID,
			Operation:          models.TriggerResource,
			Mode:               models.TriggerModeResourceSet,
			RequestKey:         &key,
			Config:             db.JSON[map[string]any]{V: nonNilMap(subscription.Config)},
			Subscription:       db.JSON[map[string]any]{V: map[string]any{"members": []any{}, "ready": false, "attempted": false}},
			ProviderAccountID:  conn.ProviderAccountID,
			ConnectionRevision: conn.Revision,
			ReconcileAt:        &now,
			Status:             models.TriggerActive,
		}
		if err := model.Create(ctx, shared); err != nil {
			return err
		}
	}
	owner := randomToken(16)
	claimed, err := s.ClaimSubscription(ctx, shared.ID, owner, now, now.Add(time.Minute))
	if err != nil {
		return err
	}
	if !claimed {
		return &contract.RuntimeError{Code: "invalid_input", Status: 409, Message: "Trigger subscription is busy"}
	}
	defer func() { _ = s.ReleaseSubscription(ctx, shared.ID, owner) }()
	if shared.Status == models.TriggerAbandoned && active {
		shared.Status = models.TriggerActive
		shared.Subscription = db.JSON[map[string]any]{V: map[string]any{"members": []any{}, "ready": false, "attempted": true}}
	}
	members := resourceMembers(shared.Subscription.V["members"])
	consumerID := strconv.FormatInt(consumer.ID, 10)
	members = toggleMember(members, consumerID, active)
	ready, _ := shared.Subscription.V["ready"].(bool)
	attempted, _ := shared.Subscription.V["attempted"].(bool)
	if ready {
		attempted = true
	}
	save := func(readyValue, attemptedValue bool) error {
		list := make([]any, 0, len(members))
		for _, member := range members {
			list = append(list, member)
		}
		shared.Subscription = db.JSON[map[string]any]{V: map[string]any{
			"members":   list,
			"ready":     readyValue,
			"attempted": attemptedValue,
		}}
		shared.ReconcileAt = &now
		return s.saveSubscription(ctx, shared, owner, now)
	}
	if len(members) > 0 && ready {
		if err := save(ready, attempted); err != nil {
			return err
		}
		return nil
	}
	if len(members) > 0 && !ready {
		attempted = true
		if err := save(false, attempted); err != nil {
			return err
		}
		if _, err := resourceExecutor.ExecuteResourceCall(ctx, base, subscription.Subscribe); err != nil {
			return err
		}
		ready = true
		if err := save(ready, attempted); err != nil {
			return err
		}
		return nil
	}
	if attempted {
		if err := save(false, true); err != nil {
			return err
		}
		if _, err := resourceExecutor.ExecuteResourceCall(ctx, base, subscription.Unsubscribe); err != nil {
			return err
		}
		ready = false
		attempted = false
		if err := save(ready, attempted); err != nil {
			return err
		}
		return nil
	}
	return save(false, false)
}

func (s *Service) findSharedResource(ctx context.Context, workspaceID int64, provider, triggerID, key string, accountID *string) (*models.Trigger, error) {
	query := model.Query[models.Trigger]().
		Scope(models.TriggerForWorkspace(workspaceID)).
		WhereEq("provider", provider).
		WhereEq("trigger_id", triggerID).
		WhereEq("mode", "resource-set").
		WhereEq("request_key", key)
	if accountID != nil && *accountID != "" {
		query = query.WhereEq("provider_account_id", *accountID)
	} else {
		query = query.WhereNull("provider_account_id")
	}
	shared, err := query.First(ctx)
	if err != nil {
		if isNotFound(err) {
			return nil, err
		}
		return nil, err
	}
	return &shared, nil
}

func (s *Service) releaseSharedResourceMember(ctx context.Context, trigger *models.Trigger, resourceExecutor contract.TriggerResourceExecutor, base contract.TriggerExecuteRequest, now time.Time, abandon bool) error {
	subscriptions, err := resourceExecutor.ResourceSubscriptions(nonNilMap(trigger.Config.V))
	if err != nil {
		return err
	}
	accountID := trigger.ProviderAccountID
	consumerID := strconv.FormatInt(trigger.ID, 10)
	for _, subscription := range subscriptions {
		shared, err := s.findSharedResource(ctx, trigger.WorkspaceID, trigger.Provider, trigger.TriggerID, subscription.Key, accountID)
		if err != nil {
			if isNotFound(err) {
				continue
			}
			return err
		}
		owner := randomToken(16)
		claimed, err := s.ClaimSubscription(ctx, shared.ID, owner, now, now.Add(time.Minute))
		if err != nil {
			return err
		}
		if !claimed {
			continue
		}
		members := toggleMember(resourceMembers(shared.Subscription.V["members"]), consumerID, false)
		ready, _ := shared.Subscription.V["ready"].(bool)
		attempted, _ := shared.Subscription.V["attempted"].(bool)
		if ready {
			attempted = true
		}
		list := make([]any, 0, len(members))
		for _, member := range members {
			list = append(list, member)
		}
		shared.Subscription = db.JSON[map[string]any]{V: map[string]any{
			"members":   list,
			"ready":     ready,
			"attempted": attempted,
		}}
		shared.ReconcileAt = &now
		if abandon {
			if len(members) == 0 {
				shared.Status = models.TriggerAbandoned
			}
			if err := s.saveSubscription(ctx, shared, owner, now); err != nil {
				_ = s.ReleaseSubscription(ctx, shared.ID, owner)
				return err
			}
			_ = s.ReleaseSubscription(ctx, shared.ID, owner)
			continue
		}
		if len(members) == 0 && attempted {
			shared.Subscription = db.JSON[map[string]any]{V: map[string]any{"members": []any{}, "ready": false, "attempted": true}}
			if err := s.saveSubscription(ctx, shared, owner, now); err != nil {
				_ = s.ReleaseSubscription(ctx, shared.ID, owner)
				return err
			}
			if _, err := resourceExecutor.ExecuteResourceCall(ctx, base, subscription.Unsubscribe); err != nil {
				_ = s.ReleaseSubscription(ctx, shared.ID, owner)
				return err
			}
			shared.Subscription = db.JSON[map[string]any]{V: map[string]any{"members": []any{}, "ready": false, "attempted": false}}
			if err := s.saveSubscription(ctx, shared, owner, now); err != nil {
				_ = s.ReleaseSubscription(ctx, shared.ID, owner)
				return err
			}
		} else {
			if err := s.saveSubscription(ctx, shared, owner, now); err != nil {
				_ = s.ReleaseSubscription(ctx, shared.ID, owner)
				return err
			}
		}
		_ = s.ReleaseSubscription(ctx, shared.ID, owner)
	}
	return nil
}

func resourceMembers(value any) []string {
	switch typed := value.(type) {
	case []any:
		out := make([]string, 0, len(typed))
		for _, item := range typed {
			if text, ok := item.(string); ok {
				out = append(out, text)
			}
		}
		return out
	case []string:
		return append([]string(nil), typed...)
	default:
		return nil
	}
}

func toggleMember(members []string, id string, active bool) []string {
	out := make([]string, 0, len(members)+1)
	found := false
	for _, member := range members {
		if member == id {
			found = true
			continue
		}
		out = append(out, member)
	}
	if active && !found {
		out = append(out, id)
	}
	return out
}
