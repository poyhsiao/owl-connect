package feature_test

import (
	"net/http"
	"net/http/httptest"
	"testing"

	"app/services/catalog"
	"app/services/connections"
	"app/services/credentials"
)

// A local ntfy Connection is validated against the real catalog: the account
// query fills provider_account_id on create and rotation, and a rejected
// credential stores nothing.
func TestNtfyConnectionValidatesEndToEnd(t *testing.T) {
	fixture := newConnectionLifecycle(t)
	ctx := fixture.client.Context()
	server := &fakeProviderServer{path: "/v1/account", body: `{"username":"alice"}`}
	httpServer := httptest.NewServer(server)
	t.Cleanup(httpServer.Close)
	routeDefaultClient(t, httpServer)
	service := connections.NewConnectionService(credentials.NewCatalogCredentialValidator(catalog.DefaultCatalog()))

	state := startProviderRequest(t, fixture, service, "ntfy", "primary", `{"apiKey":"secret"}`)
	connection, _, err := service.CompleteRequest(ctx, fixture.workspace.ID, state)
	if err != nil {
		t.Fatalf("complete: %v", err)
	}
	if connection.ProviderAccountID == nil || *connection.ProviderAccountID != "alice" {
		t.Fatalf("provider account = %v, want alice", connection.ProviderAccountID)
	}

	server.respond(0, `{"username":"bob"}`)
	state = startProviderRequest(t, fixture, service, "ntfy", "primary", `{"apiKey":"rotated"}`)
	connection, _, err = service.CompleteRequest(ctx, fixture.workspace.ID, state)
	if err != nil {
		t.Fatalf("complete rotation: %v", err)
	}
	if connection.Revision != 2 || connection.ProviderAccountID == nil || *connection.ProviderAccountID != "bob" {
		t.Fatalf("connection = revision %d account %v, want revision 2 account bob", connection.Revision, connection.ProviderAccountID)
	}

	server.respond(http.StatusUnauthorized, `{"error":"bad token"}`)
	state = startProviderRequest(t, fixture, service, "ntfy", "primary", `{"apiKey":"rejected"}`)
	if _, _, err := service.CompleteRequest(ctx, fixture.workspace.ID, state); !isCredentialInvalid(err) {
		t.Fatalf("rejected complete err = %v, want connection_credential_invalid", err)
	}
	stored, err := storedConnection(t, fixture, "ntfy", "primary")
	if err != nil {
		t.Fatalf("read connection: %v", err)
	}
	if stored.Revision != 2 || stored.ProviderAccountID == nil || *stored.ProviderAccountID != "bob" {
		t.Fatalf("stored = revision %d account %v, want the previous revision 2 account bob", stored.Revision, stored.ProviderAccountID)
	}

	assertRejectedCreate(t, fixture, service, "ntfy")
}
