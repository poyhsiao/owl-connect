package feature_test

import (
	"net/http"
	"net/http/httptest"
	"sync"
	"testing"

	"app/services/catalog"
	"app/services/connections"
	"app/services/credentials"
	"app/services/providers/productivity"
)

// streakProviderServer is a fake Streak API: tests switch its response between
// calls.
type streakProviderServer struct {
	mu       sync.Mutex
	status   int
	identity string
}

func (s *streakProviderServer) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	s.mu.Lock()
	status, identity := s.status, s.identity
	s.mu.Unlock()

	if r.Method != http.MethodGet || r.URL.Path != "/users/me" {
		http.NotFound(w, r)

		return
	}
	if status != 0 {
		w.WriteHeader(status)

		return
	}
	_, _ = w.Write([]byte(`{"userKey":"` + identity + `","email":"person@example.com"}`))
}

func (s *streakProviderServer) respond(status int, identity string) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.status, s.identity = status, identity
}

// newStreakValidationService points the real DefaultCatalog's Streak executor
// at a fake server and returns a ConnectionService validating through it.
func newStreakValidationService(t *testing.T, server *streakProviderServer) *connections.ConnectionService {
	t.Helper()

	httpServer := httptest.NewServer(server)
	t.Cleanup(httpServer.Close)

	cat := catalog.DefaultCatalog()
	provider, ok := cat.Provider("streak")
	if !ok {
		t.Fatal("DefaultCatalog has no streak provider")
	}
	executor, ok := provider.Executor.(*productivity.StreakExecutor)
	if !ok {
		t.Fatalf("streak executor = %T, want *productivity.StreakExecutor", provider.Executor)
	}
	client, baseURL := executor.Client, executor.BaseURL
	executor.Client, executor.BaseURL = httpServer.Client(), httpServer.URL
	t.Cleanup(func() { executor.Client, executor.BaseURL = client, baseURL })

	return connections.NewConnectionService(credentials.NewCatalogCredentialValidator(cat))
}

func startProviderRequest(t *testing.T, fixture *connectionLifecycle, service *connections.ConnectionService, provider, name, value string) string {
	t.Helper()

	request, err := service.StartRequest(fixture.client.Context(), connections.RequestInput{
		WorkspaceID: fixture.workspace.ID,
		Provider:    provider,
		Name:        name,
		Value:       &value,
	})
	if err != nil {
		t.Fatalf("start request: %v", err)
	}

	return request.State
}

// A local Streak Connection is validated against the real catalog: the
// identity query fills provider_account_id on create and rotation, and a
// rejected credential stores nothing.
func TestStreakConnectionValidatesEndToEnd(t *testing.T) {
	fixture := newConnectionLifecycle(t)
	ctx := fixture.client.Context()
	server := &streakProviderServer{identity: "user_1"}
	service := newStreakValidationService(t, server)

	state := startProviderRequest(t, fixture, service, "streak", "primary", `{"apiKey":"secret"}`)
	connection, _, err := service.CompleteRequest(ctx, fixture.workspace.ID, state)
	if err != nil {
		t.Fatalf("complete: %v", err)
	}
	if connection.ProviderAccountID == nil || *connection.ProviderAccountID != "user_1" {
		t.Fatalf("provider account = %v, want user_1", connection.ProviderAccountID)
	}

	server.respond(0, "user_2")
	state = startProviderRequest(t, fixture, service, "streak", "primary", `{"apiKey":"rotated"}`)
	connection, _, err = service.CompleteRequest(ctx, fixture.workspace.ID, state)
	if err != nil {
		t.Fatalf("complete rotation: %v", err)
	}
	if connection.Revision != 2 || connection.ProviderAccountID == nil || *connection.ProviderAccountID != "user_2" {
		t.Fatalf("connection = revision %d account %v, want revision 2 account user_2", connection.Revision, connection.ProviderAccountID)
	}

	server.respond(http.StatusUnauthorized, "")
	state = startProviderRequest(t, fixture, service, "streak", "primary", `{"apiKey":"rejected"}`)
	if _, _, err := service.CompleteRequest(ctx, fixture.workspace.ID, state); !isCredentialInvalid(err) {
		t.Fatalf("rejected complete err = %v, want connection_credential_invalid", err)
	}
	stored, err := storedConnection(t, fixture, "streak", "primary")
	if err != nil {
		t.Fatalf("read connection: %v", err)
	}
	if stored.Revision != 2 || stored.ProviderAccountID == nil || *stored.ProviderAccountID != "user_2" {
		t.Fatalf("stored = revision %d account %v, want the previous revision 2 account user_2", stored.Revision, stored.ProviderAccountID)
	}

	assertRejectedCreate(t, fixture, service, "streak")
}
