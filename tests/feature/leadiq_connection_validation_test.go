package feature_test

import (
	"net/http"
	"net/http/httptest"
	"testing"

	"app/services"
)

// A local LeadIQ Connection is validated against the real catalog: the
// account query fills provider_account_id on create and rotation, and a
// rejected credential stores nothing.
func TestLeadiqConnectionValidatesEndToEnd(t *testing.T) {
	fixture := newConnectionLifecycle(t)
	ctx := fixture.client.Context()
	server := &fakeProviderServer{
		method: http.MethodPost,
		path:   "/graphql",
		body:   `{"data":{"account":{"id":"acc-1","plans":[]}}}`,
	}
	httpServer := httptest.NewServer(server)
	t.Cleanup(httpServer.Close)
	catalog := services.DefaultCatalog()
	provider, ok := catalog.Provider("leadiq")
	if !ok {
		t.Fatal("DefaultCatalog has no leadiq provider")
	}
	executor, ok := provider.Executor.(*services.LeadiqExecutor)
	if !ok {
		t.Fatalf("leadiq executor = %T, want *services.LeadiqExecutor", provider.Executor)
	}
	client, baseURL := executor.Client, executor.BaseURL
	executor.Client, executor.BaseURL = httpServer.Client(), httpServer.URL
	t.Cleanup(func() { executor.Client, executor.BaseURL = client, baseURL })
	service := services.NewConnectionService()

	state := startProviderRequest(t, fixture, service, "leadiq", "primary", `{"apiKey":"secret"}`)
	connection, _, err := service.CompleteRequest(ctx, fixture.workspace.ID, state)
	if err != nil {
		t.Fatalf("complete: %v", err)
	}
	if connection.ProviderAccountID == nil || *connection.ProviderAccountID != "acc-1" {
		t.Fatalf("provider account = %v, want acc-1", connection.ProviderAccountID)
	}

	server.respond(0, `{"data":{"account":{"id":"acc-2","plans":[]}}}`)
	state = startProviderRequest(t, fixture, service, "leadiq", "primary", `{"apiKey":"rotated"}`)
	connection, _, err = service.CompleteRequest(ctx, fixture.workspace.ID, state)
	if err != nil {
		t.Fatalf("complete rotation: %v", err)
	}
	if connection.Revision != 2 || connection.ProviderAccountID == nil || *connection.ProviderAccountID != "acc-2" {
		t.Fatalf("connection = revision %d account %v, want revision 2 account acc-2", connection.Revision, connection.ProviderAccountID)
	}

	server.respond(http.StatusUnauthorized, `{"errors":[{"message":"bad key"}]}`)
	state = startProviderRequest(t, fixture, service, "leadiq", "primary", `{"apiKey":"rejected"}`)
	if _, _, err := service.CompleteRequest(ctx, fixture.workspace.ID, state); !isCredentialInvalid(err) {
		t.Fatalf("rejected complete err = %v, want connection_credential_invalid", err)
	}
	stored, err := storedConnection(t, fixture, "leadiq", "primary")
	if err != nil {
		t.Fatalf("read connection: %v", err)
	}
	if stored.Revision != 2 || stored.ProviderAccountID == nil || *stored.ProviderAccountID != "acc-2" {
		t.Fatalf("stored = revision %d account %v, want the previous revision 2 account acc-2", stored.Revision, stored.ProviderAccountID)
	}
}
