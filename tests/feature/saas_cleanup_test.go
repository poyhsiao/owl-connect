package feature_test

import (
	"testing"
	"time"

	"app/database/factories"
	"app/jobs"
	"app/models"
	"app/services"
	"app/tests"

	"go.laravel.com/httpclienttest"
	"go.laravel.com/model"
)

// Scenario: 清理工作處理孤兒資源
func TestSaasCleanupReleasesRemoteAccount(t *testing.T) {
	client := tests.New(t)
	client.Seed("database")
	ctx := client.Context()
	createManagedProject(t, client, "https://saas.example")

	cleanup := &models.SaasCleanup{
		ID:               "account:mp_1:account_1",
		ManagedProjectID: "mp_1",
		ProviderConfigID: "pc_1",
		ExternalUserID:   "open-connector:instance_1",
		RemoteAccountID:  new("account_1"),
		CreatedAt:        time.Now().UnixMilli(),
	}
	if err := model.Create(ctx, cleanup); err != nil {
		t.Fatalf("create cleanup: %v", err)
	}

	httpclienttest.New(client).
		Respond("saas.example/v1/saas/connected-accounts/account_1*", saasEnvelope(map[string]any{
			"connectedAccountId": "account_1",
			"deleted":            true,
		})).
		PreventStrayRequests()

	if err := (jobs.SaasCleanup{}).Handle(ctx); err != nil {
		t.Fatalf("run cleanup: %v", err)
	}

	if _, err := model.Query[models.SaasCleanup]().WhereEq("id", cleanup.ID).First(ctx); err == nil {
		t.Fatal("cleanup row still exists after the remote account was released")
	}
}

// A cleanup that cannot safely identify the remote resource becomes manual:
// the row stays with the reason instead of retrying forever.
func TestSaasCleanupMarksUnsafeFailureManual(t *testing.T) {
	client := tests.New(t)
	client.Seed("database")
	ctx := client.Context()
	createManagedProject(t, client, "https://saas.example")

	cleanup := &models.SaasCleanup{
		ID:               "account:mp_1:account_2",
		ManagedProjectID: "mp_1",
		ProviderConfigID: "pc_1",
		ExternalUserID:   "open-connector:instance_1",
		RemoteAccountID:  new("account_2"),
		CreatedAt:        time.Now().UnixMilli(),
	}
	if err := model.Create(ctx, cleanup); err != nil {
		t.Fatalf("create cleanup: %v", err)
	}

	httpclienttest.New(client).
		Respond("saas.example/v1/saas/connected-accounts/account_2*", saasEnvelope(map[string]any{
			"connectedAccountId": "another-account",
			"deleted":            true,
		})).
		PreventStrayRequests()

	if err := (jobs.SaasCleanup{}).Handle(ctx); err != nil {
		t.Fatalf("run cleanup: %v", err)
	}

	stored, err := model.Query[models.SaasCleanup]().WhereEq("id", cleanup.ID).First(ctx)
	if err != nil {
		t.Fatalf("read cleanup: %v", err)
	}
	if stored.Status != models.SaasCleanupManual {
		t.Fatalf("status = %q, want manual", stored.Status)
	}
	if stored.ErrorCode == nil || *stored.ErrorCode != "oauth_source_mismatch" {
		t.Fatalf("error code = %v, want oauth_source_mismatch", stored.ErrorCode)
	}
	if stored.Attempts != 1 || stored.NextAttemptAt <= time.Now().UnixMilli() {
		t.Fatalf("cleanup = %+v, want one attempt scheduled in the future", stored)
	}
}

// A transient remote failure stays pending and backs off instead of becoming
// manual.
func TestSaasCleanupRetriesTransientFailure(t *testing.T) {
	client := tests.New(t)
	client.Seed("database")
	ctx := client.Context()
	createManagedProject(t, client, "https://saas.example")

	cleanup := &models.SaasCleanup{
		ID:               "account:mp_1:account_3",
		ManagedProjectID: "mp_1",
		ProviderConfigID: "pc_1",
		ExternalUserID:   "open-connector:instance_1",
		RemoteAccountID:  new("account_3"),
		CreatedAt:        time.Now().UnixMilli(),
	}
	if err := model.Create(ctx, cleanup); err != nil {
		t.Fatalf("create cleanup: %v", err)
	}

	httpclienttest.New(client).
		Respond("saas.example/v1/saas/connected-accounts/account_3*", httpclienttest.Status(500)).
		PreventStrayRequests()

	if err := (jobs.SaasCleanup{}).Handle(ctx); err != nil {
		t.Fatalf("run cleanup: %v", err)
	}

	stored, err := model.Query[models.SaasCleanup]().WhereEq("id", cleanup.ID).First(ctx)
	if err != nil {
		t.Fatalf("read cleanup: %v", err)
	}
	if stored.Status != models.SaasCleanupPending {
		t.Fatalf("status = %q, want pending", stored.Status)
	}
	if stored.Attempts != 1 || stored.NextAttemptAt <= time.Now().UnixMilli() {
		t.Fatalf("cleanup = %+v, want one attempt scheduled in the future", stored)
	}
	if stored.ErrorCode == nil || *stored.ErrorCode != "oauth_source_unavailable" {
		t.Fatalf("error code = %v, want oauth_source_unavailable", stored.ErrorCode)
	}
}

// An abandoned hosted request releases its remote resources through the same
// cleanup queue when it expires.
func TestExpireRequestsQueuesHostedCleanup(t *testing.T) {
	client := tests.New(t)
	client.Seed("database")
	ctx := client.Context()
	workspace := client.Create(factories.Workspace)

	request := &models.ConnectionRequest{
		WorkspaceID:      workspace.ID,
		Provider:         "example",
		Name:             "hosted",
		Kind:             models.ConnectionRequestSaas,
		State:            "state-expired",
		Status:           models.ConnectionRequestInitiated,
		ManagedProjectID: new("mp_1"),
		ProviderConfigID: new("pc_1"),
		ExternalUserID:   new("open-connector:instance_1"),
		RemoteRequestID:  new("remote-expired"),
		ExpiresAt:        time.Now().Add(-time.Minute),
	}
	if err := model.Create(ctx, request); err != nil {
		t.Fatalf("create request: %v", err)
	}

	if _, err := services.NewConnectionService().ExpireRequests(ctx, time.Now()); err != nil {
		t.Fatalf("expire requests: %v", err)
	}

	cleanup, err := model.Query[models.SaasCleanup]().WhereEq("id", "request:"+request.State).First(ctx)
	if err != nil {
		t.Fatalf("read cleanup: %v", err)
	}
	if cleanup.Status != models.SaasCleanupPending ||
		cleanup.RemoteRequestID == nil || *cleanup.RemoteRequestID != "remote-expired" {
		t.Fatalf("cleanup = %+v, want pending for the remote request", cleanup)
	}
}
