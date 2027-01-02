package triggers

import (
	"context"
	"errors"
	"sync"
	"testing"
	"time"

	"go.laravel.com/db"

	"app/models"
	"app/services/contract"
)

type memoryLeaseStore struct {
	mu          sync.Mutex
	owner       string
	until       time.Time
	saved       *models.Trigger
	maintenance *time.Time
	claims      int
	releases    int
}

func (m *memoryLeaseStore) Claim(_ context.Context, _ int64, owner string, now, until time.Time) (bool, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.until.After(now) {
		return false, nil
	}
	m.owner, m.until = owner, until
	m.claims++
	return true, nil
}

func (m *memoryLeaseStore) Save(_ context.Context, trigger *models.Trigger, owner string, now time.Time) (bool, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.owner != owner || !m.until.After(now) {
		return false, nil
	}
	m.saved = cloneLeaseTrigger(trigger)
	return true, nil
}

func (m *memoryLeaseStore) Touch(_ context.Context, _ int64, owner string, now, maintenance time.Time) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.owner != owner || !m.until.After(now) {
		return nil
	}
	m.maintenance = &maintenance
	return nil
}

func (m *memoryLeaseStore) Release(_ context.Context, _ int64, owner string) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.owner == owner {
		m.owner, m.until = "", time.Time{}
		m.releases++
	}
	return nil
}

func cloneLeaseTrigger(trigger *models.Trigger) *models.Trigger {
	out := *trigger
	if trigger.Checkpoint != nil {
		value := *trigger.Checkpoint
		out.Checkpoint = &value
	}
	if trigger.ReconcileAt != nil {
		value := *trigger.ReconcileAt
		out.ReconcileAt = &value
	}
	out.Subscription = db.JSON[map[string]any]{V: cloneMap(trigger.Subscription.V)}
	return &out
}

type fakeLeaseClock struct {
	now time.Time
}

func (c *fakeLeaseClock) Now() time.Time {
	return c.now
}

func (c *fakeLeaseClock) Advance(d time.Duration) {
	c.now = c.now.Add(d)
}

func newLeaseTestService(store *memoryLeaseStore, clock *fakeLeaseClock) *Service {
	return &Service{leases: store, clock: clock.Now}
}

func TestLeaseSessionStateCallbacksSaveAndRelease(t *testing.T) {
	clock := &fakeLeaseClock{now: time.Date(2027, 1, 2, 12, 0, 0, 0, time.UTC)}
	store := &memoryLeaseStore{}
	svc := newLeaseTestService(store, clock)
	trigger := &models.Trigger{ID: 7, Status: models.TriggerActive}

	err := withLease(svc, context.Background(), trigger, func(lease *leaseSession) error {
		if lease.owner == "" {
			t.Fatal("lease owner was not generated")
		}
		state := lease.State()
		if err := state.SaveCheckpoint(map[string]any{"cursor": "c1"}); err != nil {
			return err
		}
		if err := state.SaveSubscription(map[string]any{"webhookId": "wh_1"}, clock.Now().Add(time.Hour)); err != nil {
			return err
		}
		trigger.Status = models.TriggerDeleted
		return lease.Save()
	})
	if err != nil {
		t.Fatalf("withLease: %v", err)
	}
	if store.saved == nil {
		t.Fatal("no subscription was saved")
	}
	if store.saved.Status != models.TriggerDeleted || derefString(store.saved.Checkpoint) != `{"cursor":"c1"}` {
		t.Fatalf("saved status/checkpoint = %s / %s", store.saved.Status, derefString(store.saved.Checkpoint))
	}
	if store.saved.Subscription.V["webhookId"] != "wh_1" {
		t.Fatalf("saved subscription = %+v", store.saved.Subscription.V)
	}
	if want := clock.Now().Add(time.Hour); store.saved.ReconcileAt == nil || !store.saved.ReconcileAt.Equal(want) {
		t.Fatalf("reconcileAt = %v, want %v", store.saved.ReconcileAt, want)
	}
	if store.owner != "" || store.claims != 1 || store.releases != 1 {
		t.Fatalf("lease state = owner %q claims %d releases %d", store.owner, store.claims, store.releases)
	}
}

func TestLeaseSessionTouchOnlyRefreshesMaintenance(t *testing.T) {
	clock := &fakeLeaseClock{now: time.Date(2027, 1, 2, 12, 0, 0, 0, time.UTC)}
	store := &memoryLeaseStore{}
	svc := newLeaseTestService(store, clock)
	trigger := &models.Trigger{ID: 7}

	err := withLease(svc, context.Background(), trigger, func(lease *leaseSession) error {
		if err := lease.Save(); err != nil {
			return err
		}
		// Poll advances the checkpoint without holding a lease.
		pollCursor := `{"cursor":"poll"}`
		store.saved.Checkpoint = &pollCursor
		return lease.Touch()
	})
	if err != nil {
		t.Fatalf("withLease: %v", err)
	}
	if want := clock.Now().Add(time.Minute); store.maintenance == nil || !store.maintenance.Equal(want) {
		t.Fatalf("maintenance = %v, want %v", store.maintenance, want)
	}
	if derefString(store.saved.Checkpoint) != `{"cursor":"poll"}` {
		t.Fatalf("touch overwrote checkpoint: %s", derefString(store.saved.Checkpoint))
	}
}

func TestLeaseSessionSaveRejectsExpiredLeaseUntil(t *testing.T) {
	clock := &fakeLeaseClock{now: time.Date(2027, 1, 2, 12, 0, 0, 0, time.UTC)}
	store := &memoryLeaseStore{}
	svc := newLeaseTestService(store, clock)
	trigger := &models.Trigger{ID: 7}

	err := withLease(svc, context.Background(), trigger, func(lease *leaseSession) error {
		store.until = clock.Now().Add(-time.Second)
		err := lease.Save()
		var runtimeErr *contract.RuntimeError
		if !errors.As(err, &runtimeErr) || runtimeErr.Status != 409 || runtimeErr.Message != "Trigger subscription lease expired" {
			t.Fatalf("expired save error = %v", err)
		}
		return nil
	})
	if err != nil {
		t.Fatalf("withLease: %v", err)
	}
	if store.saved != nil {
		t.Fatalf("expired lease saved state: %+v", store.saved)
	}
}

func TestLeaseSessionBusyClaimDoesNotRunCallback(t *testing.T) {
	clock := &fakeLeaseClock{now: time.Date(2027, 1, 2, 12, 0, 0, 0, time.UTC)}
	store := &memoryLeaseStore{}
	svc := newLeaseTestService(store, clock)
	trigger := &models.Trigger{ID: 7}

	err := withLease(svc, context.Background(), trigger, func(lease *leaseSession) error {
		called := false
		busy := withLease(svc, context.Background(), trigger, func(*leaseSession) error {
			called = true
			return nil
		})
		var runtimeErr *contract.RuntimeError
		if !errors.As(busy, &runtimeErr) || runtimeErr.Status != 409 || runtimeErr.Message != "Trigger subscription is busy" {
			t.Fatalf("busy error = %v", busy)
		}
		if called {
			t.Fatal("callback ran on a busy subscription")
		}
		if store.owner != lease.owner {
			t.Fatal("busy claim replaced the held lease")
		}
		return nil
	})
	if err != nil {
		t.Fatalf("withLease: %v", err)
	}
	if store.claims != 1 || store.releases != 1 {
		t.Fatalf("claims = %d, releases = %d", store.claims, store.releases)
	}
}

func TestLeaseSessionReleasesOnErrorAndPanic(t *testing.T) {
	clock := &fakeLeaseClock{now: time.Date(2027, 1, 2, 12, 0, 0, 0, time.UTC)}
	store := &memoryLeaseStore{}
	svc := newLeaseTestService(store, clock)
	trigger := &models.Trigger{ID: 7}
	failed := errors.New("executor failed")

	err := withLease(svc, context.Background(), trigger, func(*leaseSession) error { return failed })
	if !errors.Is(err, failed) {
		t.Fatalf("withLease error = %v, want %v", err, failed)
	}
	if store.owner != "" || store.releases != 1 {
		t.Fatalf("after error: owner = %q releases = %d", store.owner, store.releases)
	}

	func() {
		defer func() {
			if recover() == nil {
				t.Fatal("expected panic")
			}
		}()
		_ = withLease(svc, context.Background(), trigger, func(*leaseSession) error {
			panic("executor panicked")
		})
	}()
	if store.owner != "" || store.releases != 2 {
		t.Fatalf("after panic: owner = %q releases = %d", store.owner, store.releases)
	}
}

func TestLeaseSessionExpiredSaveDoesNotClobberNewOwner(t *testing.T) {
	clock := &fakeLeaseClock{now: time.Date(2027, 1, 2, 12, 0, 0, 0, time.UTC)}
	store := &memoryLeaseStore{}
	svc := newLeaseTestService(store, clock)
	trigger := &models.Trigger{ID: 9}

	var stale *leaseSession
	if err := withLease(svc, context.Background(), trigger, func(lease *leaseSession) error {
		stale = lease
		return nil
	}); err != nil {
		t.Fatalf("first lease: %v", err)
	}
	clock.Advance(2 * time.Minute)

	if err := withLease(svc, context.Background(), trigger, func(lease *leaseSession) error {
		err := stale.State().SaveCheckpoint("late")
		var runtimeErr *contract.RuntimeError
		if !errors.As(err, &runtimeErr) || runtimeErr.Status != 409 || runtimeErr.Message != "Trigger subscription lease expired" {
			t.Fatalf("stale save error = %v", err)
		}
		if store.owner != lease.owner {
			t.Fatalf("stale session clobbered new lease owner %q with %q", lease.owner, store.owner)
		}
		return nil
	}); err != nil {
		t.Fatalf("second lease: %v", err)
	}
}
