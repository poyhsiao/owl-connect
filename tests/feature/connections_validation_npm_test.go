package feature_test

import (
	"net/http"
	"net/http/httptest"
	"testing"

	"app/services/catalog"
	"app/services/connections"
	"app/services/credentials"
)

// A local npm Connection is validated against the real catalog: the whoami
// query fills provider_account_id on create and rotation, and a rejected
// credential stores nothing.
func TestNpmConnectionValidatesEndToEnd(t *testing.T) {
	fixture := newConnectionLifecycle(t)
	ctx := fixture.client.Context()
	server := &fakeProviderServer{path: "/-/whoami", body: `{"username":"octocat"}`}
	httpServer := httptest.NewServer(server)
	t.Cleanup(httpServer.Close)
	routeDefaultClient(t, httpServer)
	service := connections.NewConnectionService(credentials.NewCatalogCredentialValidator(catalog.DefaultCatalog()))

	state := startProviderRequest(t, fixture, service, "npm", "primary", `{"apiKey":"npm-token"}`)
	connection, _, err := service.CompleteRequest(ctx, fixture.workspace.ID, state)
	if err != nil {
		t.Fatalf("complete: %v", err)
	}
	if connection.ProviderAccountID == nil || *connection.ProviderAccountID != "octocat" {
		t.Fatalf("provider account = %v, want octocat", connection.ProviderAccountID)
	}

	server.respond(0, `{"username":"hubot"}`)
	state = startProviderRequest(t, fixture, service, "npm", "primary", `{"apiKey":"npm-rotated"}`)
	connection, _, err = service.CompleteRequest(ctx, fixture.workspace.ID, state)
	if err != nil {
		t.Fatalf("complete rotation: %v", err)
	}
	if connection.Revision != 2 || connection.ProviderAccountID == nil || *connection.ProviderAccountID != "hubot" {
		t.Fatalf("connection = revision %d account %v, want revision 2 account hubot", connection.Revision, connection.ProviderAccountID)
	}

	server.respond(http.StatusUnauthorized, `{"message":"bad token"}`)
	state = startProviderRequest(t, fixture, service, "npm", "primary", `{"apiKey":"npm-rejected"}`)
	if _, _, err := service.CompleteRequest(ctx, fixture.workspace.ID, state); !isCredentialInvalid(err) {
		t.Fatalf("rejected complete err = %v, want connection_credential_invalid", err)
	}
	stored, err := storedConnection(t, fixture, "npm", "primary")
	if err != nil {
		t.Fatalf("read connection: %v", err)
	}
	if stored.Revision != 2 || stored.ProviderAccountID == nil || *stored.ProviderAccountID != "hubot" {
		t.Fatalf("stored = revision %d account %v, want the previous revision 2 account hubot", stored.Revision, stored.ProviderAccountID)
	}

	assertRejectedCreate(t, fixture, service, "npm")
}
