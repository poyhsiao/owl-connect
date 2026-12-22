// BDD connection-lifecycle.feature scenarios 8-10.
package feature_test

import (
	"context"
	"errors"
	"testing"

	"app/models"
	"app/services"
	"app/services/contract"

	"go.laravel.com/db"
	"go.laravel.com/model"
)

// stubCredentialValidator stands in for the provider identity query: tests
// decide whether the credential resolves to an account, has no identity
// query, or is rejected.
type stubCredentialValidator struct {
	identity contract.CredentialIdentity
	err      error
	calls    int
	// inTransaction records whether the last validation ran inside a
	// database transaction.
	inTransaction bool
}

func (v *stubCredentialValidator) Validate(ctx context.Context, _, _ string) (contract.CredentialIdentity, error) {
	v.calls++
	v.inTransaction = db.InTransaction(ctx)

	return v.identity, v.err
}

func newValidatingConnectionService(validator *stubCredentialValidator) *services.ConnectionService {
	service := services.NewConnectionService()
	service.Validator = validator

	return service
}

func startLocalRequest(t *testing.T, service *services.ConnectionService, fixture *connectionLifecycle, name, value string) *models.ConnectionRequest {
	t.Helper()

	request, err := service.StartRequest(fixture.client.Context(), services.RequestInput{
		WorkspaceID: fixture.workspace.ID,
		Provider:    "example",
		Name:        name,
		Value:       &value,
	})
	if err != nil {
		t.Fatalf("start request: %v", err)
	}

	return request
}

func storedConnection(t *testing.T, fixture *connectionLifecycle, provider, name string) (models.Connection, error) {
	t.Helper()

	return model.Query[models.Connection]().
		WhereEq("workspace_id", fixture.workspace.ID).
		WhereEq("provider", provider).
		WhereEq("name", name).
		First(fixture.client.Context())
}

// The provider call is not part of the completion transaction: it runs
// before the transaction opens, so a slow provider never holds row locks.
func TestCompleteRequestValidatesOutsideTheTransaction(t *testing.T) {
	fixture := newConnectionLifecycle(t)
	validator := &stubCredentialValidator{identity: contract.CredentialIdentity{AccountID: "account-1"}}
	service := newValidatingConnectionService(validator)

	request := startLocalRequest(t, service, fixture, "outside-transaction", "secret")
	if _, _, err := service.CompleteRequest(fixture.client.Context(), fixture.workspace.ID, request.State); err != nil {
		t.Fatalf("complete: %v", err)
	}
	if validator.inTransaction {
		t.Fatal("credential validation ran inside the completion transaction")
	}
}

// Successful identity validation writes provider_account_id on create and on
// every later rotation.
func TestValidatedCredentialWritesProviderAccountID(t *testing.T) {
	fixture := newConnectionLifecycle(t)
	ctx := fixture.client.Context()
	validator := &stubCredentialValidator{identity: contract.CredentialIdentity{AccountID: "account-1"}}
	service := newValidatingConnectionService(validator)

	request := startLocalRequest(t, service, fixture, "validated", "secret")
	connection, _, err := service.CompleteRequest(ctx, fixture.workspace.ID, request.State)
	if err != nil {
		t.Fatalf("complete: %v", err)
	}
	if connection.ProviderAccountID == nil || *connection.ProviderAccountID != "account-1" {
		t.Fatalf("provider account = %v, want account-1", connection.ProviderAccountID)
	}

	validator.identity = contract.CredentialIdentity{AccountID: "account-2"}
	request = startLocalRequest(t, service, fixture, "validated", "rotated")
	connection, _, err = service.CompleteRequest(ctx, fixture.workspace.ID, request.State)
	if err != nil {
		t.Fatalf("complete rotation: %v", err)
	}
	if connection.Revision != 2 || connection.ProviderAccountID == nil || *connection.ProviderAccountID != "account-2" {
		t.Fatalf("connection = revision %d account %v, want revision 2 account account-2", connection.Revision, connection.ProviderAccountID)
	}

	flagged, err := storedConnection(t, fixture, "example", "validated")
	if err != nil {
		t.Fatalf("read connection: %v", err)
	}
	flagged.Status = models.ConnectionReauthRequired
	if err := model.Save(ctx, &flagged); err != nil {
		t.Fatalf("flag connection: %v", err)
	}
	validator.identity = contract.CredentialIdentity{AccountID: "account-3"}
	connection, err = service.UpdateConnection(ctx, fixture.workspace.ID, connection.ID, 2, "third")
	if err != nil {
		t.Fatalf("update credential: %v", err)
	}
	stored, err := storedConnection(t, fixture, "example", "validated")
	if err != nil {
		t.Fatalf("read connection: %v", err)
	}
	if connection.ProviderAccountID == nil || *connection.ProviderAccountID != "account-3" ||
		stored.ProviderAccountID == nil || *stored.ProviderAccountID != "account-3" {
		t.Fatalf("provider account = %v / stored %v, want account-3", connection.ProviderAccountID, stored.ProviderAccountID)
	}
	if connection.Status != models.ConnectionActive || stored.Status != models.ConnectionActive {
		t.Fatalf("status = %s / stored %s, want active after a validated rotation", connection.Status, stored.Status)
	}
}

// The console completion handler runs the ConnectionService from the
// application container: a validator injected there drives the write.
func TestCompleteRequestHandlerUsesContainerConnectionService(t *testing.T) {
	fixture := newConnectionLifecycle(t)
	ctx := fixture.client.Context()
	services.From(ctx).Connections.Validator = &stubCredentialValidator{
		identity: contract.CredentialIdentity{AccountID: "handler-account", Queried: true},
	}
	value := "secret"
	request, err := services.From(ctx).Connections.StartRequest(ctx, services.RequestInput{
		WorkspaceID: fixture.workspace.ID,
		Provider:    "example",
		Name:        "handler",
		Value:       &value,
	})
	if err != nil {
		t.Fatalf("start request: %v", err)
	}

	fixture.client.ActingAs(&fixture.owner).From("/console/connections").
		PostJSON("/console/connections/requests/complete", map[string]any{"state": request.State}).
		AssertRedirectBack()

	stored, err := storedConnection(t, fixture, "example", "handler")
	if err != nil {
		t.Fatalf("read connection: %v", err)
	}
	if stored.ProviderAccountID == nil || *stored.ProviderAccountID != "handler-account" {
		t.Fatalf("provider account = %v, want the container validator's handler-account", stored.ProviderAccountID)
	}
}

// A rejected credential creates nothing and leaves an existing Connection at
// its current revision.
func TestRejectedCredentialDoesNotCreateOrUpdateConnection(t *testing.T) {
	fixture := newConnectionLifecycle(t)
	ctx := fixture.client.Context()
	validator := &stubCredentialValidator{err: contract.ErrCredentialInvalid}
	service := newValidatingConnectionService(validator)

	request := startLocalRequest(t, service, fixture, "rejected", "secret")
	if _, _, err := service.CompleteRequest(ctx, fixture.workspace.ID, request.State); !isCredentialInvalid(err) {
		t.Fatalf("complete err = %v, want connection_credential_invalid", err)
	}
	if _, err := storedConnection(t, fixture, "example", "rejected"); !db.IsNotFound(err) {
		t.Fatalf("rejected connection err = %v, want not found", err)
	}

	request = startLocalRequest(t, service, fixture, fixture.connection.Name, "secret")
	if _, _, err := service.CompleteRequest(ctx, fixture.workspace.ID, request.State); !isCredentialInvalid(err) {
		t.Fatalf("complete update err = %v, want connection_credential_invalid", err)
	}
	existing, err := storedConnection(t, fixture, fixture.connection.Provider, fixture.connection.Name)
	if err != nil {
		t.Fatalf("read connection: %v", err)
	}
	if existing.Revision != fixture.connection.Revision {
		t.Fatalf("revision = %d, want unchanged %d", existing.Revision, fixture.connection.Revision)
	}

	// A rejected rotation must leave every stored field alone, including a
	// reauth_required status it could otherwise be tempted to clear.
	existing.Status = models.ConnectionReauthRequired
	if err := model.Save(ctx, &existing); err != nil {
		t.Fatalf("flag connection: %v", err)
	}
	before, err := storedConnection(t, fixture, fixture.connection.Provider, fixture.connection.Name)
	if err != nil {
		t.Fatalf("read connection: %v", err)
	}

	if _, err := service.UpdateConnection(ctx, fixture.workspace.ID, fixture.connection.ID, before.Revision, "secret"); !isCredentialInvalid(err) {
		t.Fatalf("update credential err = %v, want connection_credential_invalid", err)
	}
	after, err := storedConnection(t, fixture, fixture.connection.Provider, fixture.connection.Name)
	if err != nil {
		t.Fatalf("read connection: %v", err)
	}
	if after.Revision != before.Revision || after.Status != before.Status ||
		after.CredentialJSON() != before.CredentialJSON() ||
		(after.ProviderAccountID == nil) != (before.ProviderAccountID == nil) ||
		(after.ProviderAccountID != nil && *after.ProviderAccountID != *before.ProviderAccountID) {
		t.Fatalf("rejected rotation changed the Connection: before %+v after %+v", before, after)
	}
	if after.Status != models.ConnectionReauthRequired {
		t.Fatalf("status after rejected rotation = %s, want unchanged %s", after.Status, models.ConnectionReauthRequired)
	}
}

// A provider without an identity query still stores its Connection, with a
// NULL provider_account_id.
func TestCredentialWithoutIdentityQueryStoresNullAccountID(t *testing.T) {
	fixture := newConnectionLifecycle(t)
	ctx := fixture.client.Context()
	service := newValidatingConnectionService(&stubCredentialValidator{})

	request := startLocalRequest(t, service, fixture, "anonymous", "secret")
	connection, _, err := service.CompleteRequest(ctx, fixture.workspace.ID, request.State)
	if err != nil {
		t.Fatalf("complete: %v", err)
	}
	if connection.ProviderAccountID != nil {
		t.Fatalf("provider account = %v, want NULL", connection.ProviderAccountID)
	}
	stored, err := storedConnection(t, fixture, "example", "anonymous")
	if err != nil {
		t.Fatalf("read connection: %v", err)
	}
	if stored.ProviderAccountID != nil {
		t.Fatalf("stored provider account = %v, want NULL", stored.ProviderAccountID)
	}
}

func isCredentialInvalid(err error) bool {
	var runtimeError *contract.RuntimeError

	return errors.As(err, &runtimeError) && runtimeError.Code == contract.ErrCredentialInvalid.Code
}
