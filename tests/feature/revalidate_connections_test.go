// BDD connection-lifecycle.feature scenarios 11-14.
package feature_test

import (
	"errors"
	"testing"

	"app/jobs"
	"app/models"
	"app/services"
	"app/services/contract"

	"go.laravel.com/db"
	"go.laravel.com/model"
)

func revalidatableConnection(t *testing.T, fixture *connectionLifecycle, status models.ConnectionStatus) models.Connection {
	t.Helper()

	connection, err := storedConnection(t, fixture, fixture.connection.Provider, fixture.connection.Name)
	if err != nil {
		t.Fatalf("read connection: %v", err)
	}
	connection.SetCredentials("secret")
	connection.Status = status
	if err := model.Save(fixture.client.Context(), &connection); err != nil {
		t.Fatalf("save connection: %v", err)
	}

	return connection
}

// The scheduled job runs the ConnectionService from the application container:
// a validator injected there is the one the job uses.
func TestRevalidateConnectionsJobRuns(t *testing.T) {
	fixture := newConnectionLifecycle(t)
	connection := revalidatableConnection(t, fixture, models.ConnectionActive)
	services.From(fixture.client.Context()).Connections.Validator = &stubCredentialValidator{
		identity: contract.CredentialIdentity{AccountID: "account-job", Queried: true},
	}

	fixture.client.Attempt(jobs.RevalidateConnections{}).AssertSucceeded()

	stored, err := storedConnection(t, fixture, connection.Provider, connection.Name)
	if err != nil {
		t.Fatalf("read connection: %v", err)
	}
	if stored.ProviderAccountID == nil || *stored.ProviderAccountID != "account-job" {
		t.Fatalf("provider account = %v, want the container validator's account-job", stored.ProviderAccountID)
	}
	if stored.Status != models.ConnectionActive {
		t.Fatalf("status = %s, want active", stored.Status)
	}
}

func readStatus(t *testing.T, fixture *connectionLifecycle, id int64) models.ConnectionStatus {
	t.Helper()

	connection, err := model.Query[models.Connection]().WhereEq("id", id).First(fixture.client.Context())
	if err != nil {
		t.Fatalf("read connection: %v", err)
	}

	return connection.Status
}

// A credential the provider still accepts clears reauth_required.
func TestRevalidateConnectionsRestoresWorkingCredential(t *testing.T) {
	fixture := newConnectionLifecycle(t)
	connection := revalidatableConnection(t, fixture, models.ConnectionReauthRequired)
	service := newValidatingConnectionService(&stubCredentialValidator{
		identity: contract.CredentialIdentity{AccountID: "account-1", Queried: true},
	})

	result, err := service.RevalidateConnections(fixture.client.Context())
	if err != nil {
		t.Fatalf("revalidate: %v", err)
	}
	if result.Checked != 1 || result.Restored != 1 || result.Rejected != 0 || result.Transient != 0 {
		t.Fatalf("result = %+v, want one checked and restored", result)
	}
	if status := readStatus(t, fixture, connection.ID); status != models.ConnectionActive {
		t.Fatalf("status = %s, want active", status)
	}
}

// A rejected credential marks reauth_required and keeps the audit record.
func TestRevalidateConnectionsFlagsRejectedCredential(t *testing.T) {
	fixture := newConnectionLifecycle(t)
	connection := revalidatableConnection(t, fixture, models.ConnectionActive)
	connection.ProviderAccountID = new("account-1")
	if err := model.Save(fixture.client.Context(), &connection); err != nil {
		t.Fatalf("save connection: %v", err)
	}
	service := newValidatingConnectionService(&stubCredentialValidator{err: contract.ErrCredentialInvalid})

	result, err := service.RevalidateConnections(fixture.client.Context())
	if err != nil {
		t.Fatalf("revalidate: %v", err)
	}
	if result.Checked != 1 || result.Rejected != 1 || result.Restored != 0 || result.Transient != 0 {
		t.Fatalf("result = %+v, want one checked and rejected", result)
	}
	stored, err := model.Query[models.Connection]().WhereEq("id", connection.ID).First(fixture.client.Context())
	if err != nil {
		t.Fatalf("read connection: %v", err)
	}
	if stored.Status != models.ConnectionReauthRequired {
		t.Fatalf("status = %s, want reauth_required", stored.Status)
	}
	if stored.CredentialJSON() != "secret" {
		t.Fatalf("credential = %q, want the audit data kept", stored.CredentialJSON())
	}
	if stored.ProviderAccountID == nil || *stored.ProviderAccountID != "account-1" {
		t.Fatalf("provider account = %v, want account-1 untouched", stored.ProviderAccountID)
	}
}

// A transient provider failure leaves the status for the next pass.
func TestRevalidateConnectionsKeepsStatusOnTransientError(t *testing.T) {
	fixture := newConnectionLifecycle(t)
	connection := revalidatableConnection(t, fixture, models.ConnectionActive)
	connection.ProviderAccountID = new("account-1")
	if err := model.Save(fixture.client.Context(), &connection); err != nil {
		t.Fatalf("save connection: %v", err)
	}
	service := newValidatingConnectionService(&stubCredentialValidator{err: errors.New("dial timeout")})

	result, err := service.RevalidateConnections(fixture.client.Context())
	if err != nil {
		t.Fatalf("revalidate: %v", err)
	}
	if result.Checked != 1 || result.Transient != 1 || result.Rejected != 0 || result.Restored != 0 {
		t.Fatalf("result = %+v, want one checked and transient", result)
	}
	if status := readStatus(t, fixture, connection.ID); status != models.ConnectionActive {
		t.Fatalf("status = %s, want active", status)
	}
	stored, err := storedConnection(t, fixture, connection.Provider, connection.Name)
	if err != nil {
		t.Fatalf("read connection: %v", err)
	}
	if stored.ProviderAccountID == nil || *stored.ProviderAccountID != "account-1" {
		t.Fatalf("provider account = %v, want account-1 untouched", stored.ProviderAccountID)
	}
}

// A rotation that could not resolve an identity keeps the known account; the
// next revalidation that resolves one converges the stored value.
func TestRevalidateConnectionsConvergesProviderAccountID(t *testing.T) {
	fixture := newConnectionLifecycle(t)
	ctx := fixture.client.Context()
	validator := &stubCredentialValidator{identity: contract.CredentialIdentity{AccountID: "account-old", Queried: true}}
	service := newValidatingConnectionService(validator)

	connection := revalidatableConnection(t, fixture, models.ConnectionActive)
	rotated, err := service.UpdateConnection(ctx, fixture.workspace.ID, connection.ID, connection.Revision, "first")
	if err != nil {
		t.Fatalf("update credential: %v", err)
	}

	validator.identity = contract.CredentialIdentity{Queried: true}
	if _, err := service.UpdateConnection(ctx, fixture.workspace.ID, rotated.ID, rotated.Revision, "second"); err != nil {
		t.Fatalf("rotate with empty identity: %v", err)
	}
	stored, err := storedConnection(t, fixture, connection.Provider, connection.Name)
	if err != nil {
		t.Fatalf("read connection: %v", err)
	}
	if stored.ProviderAccountID == nil || *stored.ProviderAccountID != "account-old" {
		t.Fatalf("provider account after empty-identity rotation = %v, want account-old kept", stored.ProviderAccountID)
	}

	validator.identity = contract.CredentialIdentity{AccountID: "account-new", Queried: true}
	result, err := service.RevalidateConnections(ctx)
	if err != nil {
		t.Fatalf("revalidate: %v", err)
	}
	if result.Checked != 1 || result.Converged != 1 || result.Restored != 0 || result.Rejected != 0 || result.Transient != 0 {
		t.Fatalf("result = %+v, want one checked and converged", result)
	}
	stored, err = storedConnection(t, fixture, connection.Provider, connection.Name)
	if err != nil {
		t.Fatalf("read connection: %v", err)
	}
	if stored.ProviderAccountID == nil || *stored.ProviderAccountID != "account-new" {
		t.Fatalf("provider account = %v, want converged account-new", stored.ProviderAccountID)
	}
	if stored.Status != models.ConnectionActive {
		t.Fatalf("status = %s, want active", stored.Status)
	}
}

// A revalidation that resolves the stored identity writes nothing: the row
// version (xmin) must not change.
func TestRevalidateConnectionsDoesNotRewriteUnchangedIdentity(t *testing.T) {
	fixture := newConnectionLifecycle(t)
	ctx := fixture.client.Context()
	connection := revalidatableConnection(t, fixture, models.ConnectionActive)
	connection.ProviderAccountID = new("account-1")
	if err := model.Save(ctx, &connection); err != nil {
		t.Fatalf("save connection: %v", err)
	}
	before, err := db.SelectOne[string](ctx, "select xmin::text from connections where id = ?", connection.ID)
	if err != nil {
		t.Fatalf("read row version: %v", err)
	}
	service := newValidatingConnectionService(&stubCredentialValidator{
		identity: contract.CredentialIdentity{AccountID: "account-1", Queried: true},
	})

	result, err := service.RevalidateConnections(ctx)
	if err != nil {
		t.Fatalf("revalidate: %v", err)
	}
	if result.Checked != 1 || result.Converged != 0 || result.Restored != 0 {
		t.Fatalf("result = %+v, want one checked with no change", result)
	}
	after, err := db.SelectOne[string](ctx, "select xmin::text from connections where id = ?", connection.ID)
	if err != nil {
		t.Fatalf("read row version: %v", err)
	}
	if after != before {
		t.Fatalf("row version = %s, want the unchanged %s (revalidation updated an unchanged identity)", after, before)
	}
}

// A provider without an identity query has nothing to verify and is skipped.
func TestRevalidateConnectionsSkipsProvidersWithoutIdentityQuery(t *testing.T) {
	fixture := newConnectionLifecycle(t)
	connection := revalidatableConnection(t, fixture, models.ConnectionReauthRequired)
	service := newValidatingConnectionService(&stubCredentialValidator{})

	result, err := service.RevalidateConnections(fixture.client.Context())
	if err != nil {
		t.Fatalf("revalidate: %v", err)
	}
	if result.Checked != 0 || result.Restored != 0 {
		t.Fatalf("result = %+v, want nothing checked", result)
	}
	if status := readStatus(t, fixture, connection.ID); status != models.ConnectionReauthRequired {
		t.Fatalf("status = %s, want untouched reauth_required", status)
	}
}
