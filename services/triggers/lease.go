package triggers

import (
	"context"
	"encoding/json"
	"time"

	"go.laravel.com/db"
	"go.laravel.com/model"

	"app/models"
	"app/services/contract"
)

const subscriptionLeaseTTL = time.Minute

var (
	errLeaseBusy    = &contract.RuntimeError{Code: "invalid_input", Status: 409, Message: "Trigger subscription is busy"}
	errLeaseExpired = &contract.RuntimeError{Code: "invalid_input", Status: 409, Message: "Trigger subscription lease expired"}
)

// subscriptionLeaseStore is the persistence seam for the subscription lease
// protocol. Claim succeeds only while the previous lease has expired; Save and
// Release only apply while the caller still owns it.
type subscriptionLeaseStore interface {
	Claim(ctx context.Context, id int64, owner string, now, until time.Time) (bool, error)
	Save(ctx context.Context, trigger *models.Trigger, owner string, now time.Time) (bool, error)
	Touch(ctx context.Context, id int64, owner string, now, maintenance time.Time) error
	Release(ctx context.Context, id int64, owner string) error
}

type dbLeaseStore struct{}

func (dbLeaseStore) Claim(ctx context.Context, id int64, owner string, now, until time.Time) (bool, error) {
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

func (dbLeaseStore) Save(ctx context.Context, trigger *models.Trigger, owner string, now time.Time) (bool, error) {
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
		return false, err
	}
	return updated > 0, nil
}

func (dbLeaseStore) Touch(ctx context.Context, id int64, owner string, now, maintenance time.Time) error {
	_, err := model.Query[models.Trigger]().
		WhereEq("id", id).
		WhereEq("lease_owner", owner).
		WhereGt("lease_until", now).
		Update(ctx, db.Values{"maintenance_at": &maintenance})
	return err
}

func (dbLeaseStore) Release(ctx context.Context, id int64, owner string) error {
	_, err := model.Query[models.Trigger]().
		WhereEq("id", id).
		WhereEq("lease_owner", owner).
		Update(ctx, db.Values{"lease_owner": nil, "lease_until": nil})
	return err
}

// leaseSession owns one subscription's claim, state callbacks, saves and
// release. Callers mutate trigger and call Save or State; they never see the
// owner or release the lease themselves.
type leaseSession struct {
	ctx     context.Context
	store   subscriptionLeaseStore
	trigger *models.Trigger
	owner   string
	now     time.Time
}

// withLease claims the subscription lease, runs the callback under it, and
// always releases it (including on error or panic). A busy subscription
// returns errLeaseBusy without running the callback.
func withLease(s *Service, ctx context.Context, trigger *models.Trigger, run func(*leaseSession) error) error {
	now := s.clock()
	owner := randomToken(16)
	claimed, err := s.leases.Claim(ctx, trigger.ID, owner, now, now.Add(subscriptionLeaseTTL))
	if err != nil {
		return err
	}
	if !claimed {
		return errLeaseBusy
	}
	lease := &leaseSession{ctx: ctx, store: s.leases, trigger: trigger, owner: owner, now: now}
	defer lease.release()
	return run(lease)
}

// State builds the checkpoint/subscription persistence callbacks for the
// leased executor call.
func (l *leaseSession) State() *contract.TriggerState {
	state := &contract.TriggerState{
		Checkpoint:   parseCheckpoint(l.trigger),
		Subscription: cloneMap(l.trigger.Subscription.V),
	}
	state.SaveCheckpoint = func(value any) error {
		encoded, err := json.Marshal(value)
		if err != nil {
			return err
		}
		text := string(encoded)
		l.trigger.Checkpoint = &text
		state.Checkpoint = value

		return l.Save()
	}
	state.SaveSubscription = func(subscription map[string]any, reconcileAt time.Time) error {
		l.trigger.Subscription = db.JSON[map[string]any]{V: cloneMap(subscription)}
		l.trigger.ReconcileAt = &reconcileAt
		state.Subscription = cloneMap(subscription)

		return l.Save()
	}
	return state
}

// Save persists the subscription state while the lease is still owned.
func (l *leaseSession) Save() error {
	updated, err := l.store.Save(l.ctx, l.trigger, l.owner, l.now)
	if err != nil {
		return err
	}
	if !updated {
		return errLeaseExpired
	}
	return nil
}

// Touch refreshes the maintenance window without rewriting subscription state
// that another unleased job (such as Poll) may have advanced.
func (l *leaseSession) Touch() error {
	return l.store.Touch(l.ctx, l.trigger.ID, l.owner, l.now, l.now.Add(time.Minute))
}

func (l *leaseSession) release() {
	_ = l.store.Release(l.ctx, l.trigger.ID, l.owner)
}
