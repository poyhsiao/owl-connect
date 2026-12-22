package feature_test

import (
	"testing"

	"app/services/connections"

	"go.laravel.com/db"
)

// assertRejectedCreate proves a credential the fake provider rejects creates
// no Connection at all, not merely no update.
func assertRejectedCreate(t *testing.T, fixture *connectionLifecycle, service *connections.ConnectionService, provider string) {
	t.Helper()

	state := startProviderRequest(t, fixture, service, provider, "rejected-create", `{"apiKey":"rejected"}`)
	if _, _, err := service.CompleteRequest(fixture.client.Context(), fixture.workspace.ID, state); !isCredentialInvalid(err) {
		t.Fatalf("rejected create err = %v, want connection_credential_invalid", err)
	}
	if _, err := storedConnection(t, fixture, provider, "rejected-create"); !db.IsNotFound(err) {
		t.Fatalf("rejected create stored a Connection: %v", err)
	}
}
