package feature_test

import (
	"net/http"
	"net/http/httptest"
	"testing"

	"app/services/catalog"
	"app/services/connections"
	"app/services/credentials"
)

// A local Riveter Connection is validated against the real catalog: the
// account query fills provider_account_id on create and rotation, and a
// rejected credential stores nothing.
func TestRiveterConnectionValidatesEndToEnd(t *testing.T) {
	fixture := newConnectionLifecycle(t)
	ctx := fixture.client.Context()
	server := &fakeProviderServer{path: "/v1/account", body: `{"account":{"uuid":"acct-1"}}`}
	httpServer := httptest.NewServer(server)
	t.Cleanup(httpServer.Close)
	routeDefaultClient(t, httpServer)
	service := connections.NewConnectionService(credentials.NewCatalogCredentialValidator(catalog.DefaultCatalog()))

	state := startProviderRequest(t, fixture, service, "riveter", "primary", `{"apiKey":"secret"}`)
	connection, _, err := service.CompleteRequest(ctx, fixture.workspace.ID, state)
	if err != nil {
		t.Fatalf("complete: %v", err)
	}
	if connection.ProviderAccountID == nil || *connection.ProviderAccountID != "acct-1" {
		t.Fatalf("provider account = %v, want acct-1", connection.ProviderAccountID)
	}

	server.respond(0, `{"account":{"uuid":"acct-2"}}`)
	state = startProviderRequest(t, fixture, service, "riveter", "primary", `{"apiKey":"rotated"}`)
	connection, _, err = service.CompleteRequest(ctx, fixture.workspace.ID, state)
	if err != nil {
		t.Fatalf("complete rotation: %v", err)
	}
	if connection.Revision != 2 || connection.ProviderAccountID == nil || *connection.ProviderAccountID != "acct-2" {
		t.Fatalf("connection = revision %d account %v, want revision 2 account acct-2", connection.Revision, connection.ProviderAccountID)
	}

	server.respond(http.StatusUnauthorized, `{"message":"bad key"}`)
	state = startProviderRequest(t, fixture, service, "riveter", "primary", `{"apiKey":"rejected"}`)
	if _, _, err := service.CompleteRequest(ctx, fixture.workspace.ID, state); !isCredentialInvalid(err) {
		t.Fatalf("rejected complete err = %v, want connection_credential_invalid", err)
	}
	stored, err := storedConnection(t, fixture, "riveter", "primary")
	if err != nil {
		t.Fatalf("read connection: %v", err)
	}
	if stored.Revision != 2 || stored.ProviderAccountID == nil || *stored.ProviderAccountID != "acct-2" {
		t.Fatalf("stored = revision %d account %v, want the previous revision 2 account acct-2", stored.Revision, stored.ProviderAccountID)
	}

	assertRejectedCreate(t, fixture, service, "riveter")
}
