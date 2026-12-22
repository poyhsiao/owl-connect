package feature_test

import (
	"net/http"
	"net/http/httptest"
	"testing"

	"app/services/catalog"
	"app/services/connections"
	"app/services/credentials"
	"app/services/providers/marketing"

	"go.laravel.com/model"
)

// A local LeadIQ Connection is validated against the real catalog. The
// account query exposes no identity, so provider_account_id stays NULL (and a
// previously known account survives rotation), while a rejected credential
// stores nothing.
func TestLeadiqConnectionValidatesEndToEnd(t *testing.T) {
	fixture := newConnectionLifecycle(t)
	ctx := fixture.client.Context()
	server := &fakeProviderServer{
		method: http.MethodPost,
		path:   "/graphql",
		body:   `{"data":{"account":{"plans":[{"name":"Growth"}]}}}`,
	}
	httpServer := httptest.NewServer(server)
	t.Cleanup(httpServer.Close)
	cat := catalog.DefaultCatalog()
	provider, ok := cat.Provider("leadiq")
	if !ok {
		t.Fatal("DefaultCatalog has no leadiq provider")
	}
	executor, ok := provider.Executor.(*marketing.LeadiqExecutor)
	if !ok {
		t.Fatalf("leadiq executor = %T, want *marketing.LeadiqExecutor", provider.Executor)
	}
	client, baseURL := executor.Client, executor.BaseURL
	executor.Client, executor.BaseURL = httpServer.Client(), httpServer.URL
	t.Cleanup(func() { executor.Client, executor.BaseURL = client, baseURL })
	service := connections.NewConnectionService(credentials.NewCatalogCredentialValidator(cat))

	state := startProviderRequest(t, fixture, service, "leadiq", "primary", `{"apiKey":"secret"}`)
	connection, _, err := service.CompleteRequest(ctx, fixture.workspace.ID, state)
	if err != nil {
		t.Fatalf("complete: %v", err)
	}
	if connection.ProviderAccountID != nil {
		t.Fatalf("provider account = %v, want NULL without an identity field", connection.ProviderAccountID)
	}

	stored, err := storedConnection(t, fixture, "leadiq", "primary")
	if err != nil {
		t.Fatalf("read connection: %v", err)
	}
	known := "saas-account"
	stored.ProviderAccountID = &known
	if err := model.Save(ctx, &stored); err != nil {
		t.Fatalf("set known account: %v", err)
	}

	server.respond(0, `{"data":{"account":{"plans":[]}}}`)
	state = startProviderRequest(t, fixture, service, "leadiq", "primary", `{"apiKey":"rotated"}`)
	connection, _, err = service.CompleteRequest(ctx, fixture.workspace.ID, state)
	if err != nil {
		t.Fatalf("complete rotation: %v", err)
	}
	if connection.Revision != 2 || connection.ProviderAccountID == nil || *connection.ProviderAccountID != known {
		t.Fatalf("connection = revision %d account %v, want revision 2 account %s", connection.Revision, connection.ProviderAccountID, known)
	}

	server.respond(http.StatusUnauthorized, `{"errors":[{"message":"bad key"}]}`)
	state = startProviderRequest(t, fixture, service, "leadiq", "primary", `{"apiKey":"rejected"}`)
	if _, _, err := service.CompleteRequest(ctx, fixture.workspace.ID, state); !isCredentialInvalid(err) {
		t.Fatalf("rejected complete err = %v, want connection_credential_invalid", err)
	}
	stored, err = storedConnection(t, fixture, "leadiq", "primary")
	if err != nil {
		t.Fatalf("read connection: %v", err)
	}
	if stored.Revision != 2 || stored.ProviderAccountID == nil || *stored.ProviderAccountID != known {
		t.Fatalf("stored = revision %d account %v, want the previous revision 2 account %s", stored.Revision, stored.ProviderAccountID, known)
	}

	assertRejectedCreate(t, fixture, service, "leadiq")
}
