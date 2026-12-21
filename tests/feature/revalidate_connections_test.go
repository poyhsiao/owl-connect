// BDD connection-lifecycle.feature scenarios 11-13.
package feature_test

import (
	"errors"
	"testing"

	"app/jobs"
	"app/models"
	"app/services"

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

// The scheduled job forwards to the service and succeeds with nothing to do.
func TestRevalidateConnectionsJobRuns(t *testing.T) {
	fixture := newConnectionLifecycle(t)
	connection := revalidatableConnection(t, fixture, models.ConnectionActive)

	fixture.client.Attempt(jobs.RevalidateConnections{}).AssertSucceeded()

	if status := readStatus(t, fixture, connection.ID); status != models.ConnectionActive {
		t.Fatalf("status = %s, want active", status)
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
		identity: services.CredentialIdentity{AccountID: "account-1", Queried: true},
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
	service := newValidatingConnectionService(&stubCredentialValidator{err: services.ErrCredentialInvalid})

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
}

// A transient provider failure leaves the status for the next pass.
func TestRevalidateConnectionsKeepsStatusOnTransientError(t *testing.T) {
	fixture := newConnectionLifecycle(t)
	connection := revalidatableConnection(t, fixture, models.ConnectionActive)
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
