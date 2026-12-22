package feature_test

import (
	"testing"
	"time"

	"app/database/factories"
	"app/jobs"
	"app/models"
	"app/services/catalog"
	"app/services/connections"
	"app/services/credentials"
	"app/tests"

	"go.laravel.com/db"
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

	if _, err := connections.NewConnectionService(credentials.NewCatalogCredentialValidator(catalog.DefaultCatalog())).ExpireRequests(ctx, time.Now()); err != nil {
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

// Expiry settles the request and queues cleanup for exactly that settled row:
// the credential, candidate and lease are cleared, and the cleanup row keeps
// the request's own expiry.
func TestExpireRequestsClearsCandidateLeaseAndQueuesSettledRow(t *testing.T) {
	client := tests.New(t)
	client.Seed("database")
	ctx := client.Context()
	workspace := client.Create(factories.Workspace)

	expiresAt := time.Now().Add(-time.Minute).Truncate(time.Second)
	request := &models.ConnectionRequest{
		WorkspaceID:      workspace.ID,
		Provider:         "example",
		Name:             "hosted",
		Kind:             models.ConnectionRequestSaas,
		State:            "state-expired-candidate",
		Status:           models.ConnectionRequestInitiated,
		ManagedProjectID: new("mp_1"),
		ProviderConfigID: new("pc_1"),
		ExternalUserID:   new("open-connector:instance_1"),
		RemoteRequestID:  new("remote-expired"),
		ExpiresAt:        expiresAt,
	}
	if err := model.Create(ctx, request); err != nil {
		t.Fatalf("create request: %v", err)
	}
	if _, err := model.Query[models.ConnectionRequest]().WhereEq("id", request.ID).Update(ctx, db.Values{
		"candidate_value": "candidate-ciphertext",
		"lease_id":        "lease-1",
		"lease_until":     time.Now().Add(time.Minute).UnixMilli(),
	}); err != nil {
		t.Fatalf("seed candidate and lease: %v", err)
	}

	if _, err := connections.NewConnectionService(credentials.NewCatalogCredentialValidator(catalog.DefaultCatalog())).ExpireRequests(ctx, time.Now()); err != nil {
		t.Fatalf("expire requests: %v", err)
	}

	settled, err := model.Find[models.ConnectionRequest](ctx, request.ID)
	if err != nil {
		t.Fatalf("read request: %v", err)
	}
	if settled.Status != models.ConnectionRequestExpired ||
		settled.Value != nil || settled.CandidateValue != nil ||
		settled.LeaseID != nil || settled.LeaseUntil != nil {
		t.Fatalf("request = %+v, want expired with value, candidate and lease cleared", settled)
	}

	cleanup, err := model.Query[models.SaasCleanup]().WhereEq("id", "request:"+request.State).First(ctx)
	if err != nil {
		t.Fatalf("read cleanup: %v", err)
	}
	wantExpiry := expiresAt.UTC().Format(time.RFC3339)
	if cleanup.RequestExpiresAt == nil || *cleanup.RequestExpiresAt != wantExpiry {
		t.Fatalf("request_expires_at = %v, want %s", cleanup.RequestExpiresAt, wantExpiry)
	}
}

// A 404 for a remote request that never yielded an account is manual: retrying
// cannot make a vanished request identifiable.
func TestSaasCleanupMarksMissingRemoteRequestManual(t *testing.T) {
	client := tests.New(t)
	client.Seed("database")
	ctx := client.Context()
	createManagedProject(t, client, "https://saas.example")

	cleanup := &models.SaasCleanup{
		ID:               "request:gone",
		ManagedProjectID: "mp_1",
		ProviderConfigID: "pc_1",
		ExternalUserID:   "open-connector:instance_1",
		RemoteRequestID:  new("remote-gone"),
		CreatedAt:        time.Now().UnixMilli(),
	}
	if err := model.Create(ctx, cleanup); err != nil {
		t.Fatalf("create cleanup: %v", err)
	}

	httpclienttest.New(client).
		Respond("saas.example/v1/saas/connection-requests/remote-gone", httpclienttest.Status(404)).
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
	if stored.ErrorCode == nil || *stored.ErrorCode != "oauth_source_not_found" {
		t.Fatalf("error code = %v, want oauth_source_not_found", stored.ErrorCode)
	}
}

// Retiring a hosted Connection releases its remote account: the local owner is
// gone, so nothing else could ever reference it again.
func TestRetireConnectionQueuesRemoteAccountCleanup(t *testing.T) {
	client := tests.New(t)
	client.Seed("database")
	ctx := client.Context()
	workspace := client.Create(factories.Workspace)
	user := client.Create(factories.User)
	connection := createSaasConnection(t, client, workspace.ID, "external_retire")

	if _, err := connections.NewConnectionService(credentials.NewCatalogCredentialValidator(catalog.DefaultCatalog())).RetireConnection(ctx, workspace.ID, connection.ID, user.ID, "retired"); err != nil {
		t.Fatalf("retire connection: %v", err)
	}

	wantID := "account:mp_1:" + *connection.RemoteAccountID
	cleanup, err := model.Query[models.SaasCleanup]().WhereEq("id", wantID).First(ctx)
	if err != nil {
		t.Fatalf("read cleanup: %v", err)
	}
	if cleanup.RemoteAccountID == nil || *cleanup.RemoteAccountID != *connection.RemoteAccountID {
		t.Fatalf("cleanup = %+v, want the retired remote account", cleanup)
	}
}

// A pause is time-boxed: once it elapses, cleanup runs again, so fixing the
// project key needs no manual SQL.
func TestSaasCleanupResumesAfterPauseExpires(t *testing.T) {
	client := tests.New(t)
	client.Seed("database")
	ctx := client.Context()
	project := createManagedProject(t, client, "https://saas.example")

	cleanup := &models.SaasCleanup{
		ID:               "account:mp_1:account_4",
		ManagedProjectID: "mp_1",
		ProviderConfigID: "pc_1",
		ExternalUserID:   "open-connector:instance_1",
		RemoteAccountID:  new("account_4"),
		CreatedAt:        time.Now().UnixMilli(),
	}
	if err := model.Create(ctx, cleanup); err != nil {
		t.Fatalf("create cleanup: %v", err)
	}
	if _, err := model.Query[models.ManagedProject]().WhereEq("id", project.ID).
		Update(ctx, map[string]any{"cleanup_paused": time.Now().Add(-time.Minute).Unix()}); err != nil {
		t.Fatalf("seed expired pause: %v", err)
	}

	httpclienttest.New(client).
		Respond("saas.example/v1/saas/connected-accounts/account_4*", saasEnvelope(map[string]any{
			"connectedAccountId": "account_4",
			"deleted":            true,
		})).
		PreventStrayRequests()

	if err := (jobs.SaasCleanup{}).Handle(ctx); err != nil {
		t.Fatalf("run cleanup: %v", err)
	}

	if _, err := model.Query[models.SaasCleanup]().WhereEq("id", cleanup.ID).First(ctx); err == nil {
		t.Fatal("cleanup row still exists after the remote account was released")
	}
	stored, err := model.Query[models.ManagedProject]().WhereEq("id", project.ID).First(ctx)
	if err != nil {
		t.Fatalf("read managed project: %v", err)
	}
	if stored.CleanupPaused != 0 {
		t.Fatalf("cleanup_paused = %d, want cleared after the pause elapsed", stored.CleanupPaused)
	}
}

// A rejected key pauses cleanup for a bounded time and keeps the task pending
// with the reason, so a later run can retry.
func TestSaasCleanupPausesOnUnauthorizedKey(t *testing.T) {
	client := tests.New(t)
	client.Seed("database")
	ctx := client.Context()
	project := createManagedProject(t, client, "https://saas.example")

	cleanup := &models.SaasCleanup{
		ID:               "account:mp_1:account_5",
		ManagedProjectID: "mp_1",
		ProviderConfigID: "pc_1",
		ExternalUserID:   "open-connector:instance_1",
		RemoteAccountID:  new("account_5"),
		CreatedAt:        time.Now().UnixMilli(),
	}
	if err := model.Create(ctx, cleanup); err != nil {
		t.Fatalf("create cleanup: %v", err)
	}

	httpclienttest.New(client).
		Respond("saas.example/v1/saas/connected-accounts/account_5*", httpclienttest.Status(401)).
		PreventStrayRequests()

	if err := (jobs.SaasCleanup{}).Handle(ctx); err != nil {
		t.Fatalf("run cleanup: %v", err)
	}

	stored, err := model.Query[models.ManagedProject]().WhereEq("id", project.ID).First(ctx)
	if err != nil {
		t.Fatalf("read managed project: %v", err)
	}
	if stored.CleanupPaused <= int(time.Now().Unix()) {
		t.Fatalf("cleanup_paused = %d, want a future time-boxed pause", stored.CleanupPaused)
	}
	task, err := model.Query[models.SaasCleanup]().WhereEq("id", cleanup.ID).First(ctx)
	if err != nil {
		t.Fatalf("read cleanup: %v", err)
	}
	if task.Status != models.SaasCleanupPending || task.ErrorCode == nil || *task.ErrorCode != "oauth_source_unauthorized" {
		t.Fatalf("cleanup = %+v, want pending with the rejected-key reason", task)
	}
}
