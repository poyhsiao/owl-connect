package feature_test

import (
	"net/http"
	"net/http/httptest"
	"net/url"
	"sync"
	"testing"

	"app/services/catalog"
	"app/services/connections"
	"app/services/credentials"
)

// fakeProviderServer is a fake provider API on one path: tests switch its
// response between calls.
type fakeProviderServer struct {
	method string
	path   string
	mu     sync.Mutex
	status int
	body   string
}

func (s *fakeProviderServer) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	s.mu.Lock()
	status, body := s.status, s.body
	s.mu.Unlock()

	method := s.method
	if method == "" {
		method = http.MethodGet
	}
	if r.Method != method || r.URL.Path != s.path {
		http.NotFound(w, r)

		return
	}
	if status != 0 {
		w.WriteHeader(status)
	}

	_, _ = w.Write([]byte(body))
}

func (s *fakeProviderServer) respond(status int, body string) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.status, s.body = status, body
}

// hostRewriteTransport sends every request to the fake server, so a provider
// executor built by the real catalog can never reach the internet in a test.
type hostRewriteTransport struct {
	base   http.RoundTripper
	target *url.URL
}

func (t hostRewriteTransport) RoundTrip(request *http.Request) (*http.Response, error) {
	clone := request.Clone(request.Context())
	clone.URL.Scheme = t.target.Scheme
	clone.URL.Host = t.target.Host
	clone.Host = t.target.Host

	return t.base.RoundTrip(clone)
}

// routeDefaultClient points the shared HTTP client at the fake server for the
// duration of the test. tests/feature runs sequentially (no t.Parallel), and
// the original transport is restored by t.Cleanup.
func routeDefaultClient(t *testing.T, server *httptest.Server) {
	t.Helper()

	target, err := url.Parse(server.URL)
	if err != nil {
		t.Fatalf("parse server URL: %v", err)
	}
	original := http.DefaultClient.Transport
	http.DefaultClient.Transport = hostRewriteTransport{base: server.Client().Transport, target: target}
	t.Cleanup(func() { http.DefaultClient.Transport = original })
}

// A local CallerAPI Connection is validated against the real catalog: the
// identity query fills provider_account_id on create and rotation, and a
// rejected credential stores nothing.
func TestCallerapiConnectionValidatesEndToEnd(t *testing.T) {
	fixture := newConnectionLifecycle(t)
	ctx := fixture.client.Context()
	server := &fakeProviderServer{path: "/api/me", body: `{"status":"success","id":42,"email":"person@example.com"}`}
	httpServer := httptest.NewServer(server)
	t.Cleanup(httpServer.Close)
	routeDefaultClient(t, httpServer)
	service := connections.NewConnectionService(credentials.NewCatalogCredentialValidator(catalog.DefaultCatalog()))

	state := startProviderRequest(t, fixture, service, "callerapi", "primary", `{"apiKey":"secret"}`)
	connection, _, err := service.CompleteRequest(ctx, fixture.workspace.ID, state)
	if err != nil {
		t.Fatalf("complete: %v", err)
	}
	if connection.ProviderAccountID == nil || *connection.ProviderAccountID != "42" {
		t.Fatalf("provider account = %v, want 42", connection.ProviderAccountID)
	}

	server.respond(0, `{"status":"success","id":43,"email":"person@example.com"}`)
	state = startProviderRequest(t, fixture, service, "callerapi", "primary", `{"apiKey":"rotated"}`)
	connection, _, err = service.CompleteRequest(ctx, fixture.workspace.ID, state)
	if err != nil {
		t.Fatalf("complete rotation: %v", err)
	}
	if connection.Revision != 2 || connection.ProviderAccountID == nil || *connection.ProviderAccountID != "43" {
		t.Fatalf("connection = revision %d account %v, want revision 2 account 43", connection.Revision, connection.ProviderAccountID)
	}

	server.respond(http.StatusUnauthorized, `{"error":"bad key"}`)
	state = startProviderRequest(t, fixture, service, "callerapi", "primary", `{"apiKey":"rejected"}`)
	if _, _, err := service.CompleteRequest(ctx, fixture.workspace.ID, state); !isCredentialInvalid(err) {
		t.Fatalf("rejected complete err = %v, want connection_credential_invalid", err)
	}
	stored, err := storedConnection(t, fixture, "callerapi", "primary")
	if err != nil {
		t.Fatalf("read connection: %v", err)
	}
	if stored.Revision != 2 || stored.ProviderAccountID == nil || *stored.ProviderAccountID != "43" {
		t.Fatalf("stored = revision %d account %v, want the previous revision 2 account 43", stored.Revision, stored.ProviderAccountID)
	}

	assertRejectedCreate(t, fixture, service, "callerapi")
}
