package connections

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"go.laravel.com/db"

	"app/models"
	"app/services/contract"
)

var credentialResolverNow = time.Unix(1_800_000_000, 0)

type memoryCredentialStore struct {
	mu          sync.Mutex
	app         *models.OAuthApp
	connection  *models.Connection
	casHook     func()
	rejectCalls int
	updateCalls int
}

func (m *memoryCredentialStore) OAuthApp(_ context.Context, _ int64, _ string) (*models.OAuthApp, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.app == nil {
		return nil, &db.NotFoundError{Table: "oauth_apps"}
	}
	return m.app, nil
}

func (m *memoryCredentialStore) Connection(_ context.Context, _, _ int64) (*models.Connection, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.connection == nil {
		return nil, &db.NotFoundError{Table: "connections"}
	}
	copy := *m.connection
	return &copy, nil
}

func (m *memoryCredentialStore) Reject(_ context.Context, connection *models.Connection) (bool, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.rejectCalls++
	if m.connection == nil || m.connection.Revision != connection.Revision || m.connection.Status != connection.Status {
		return false, nil
	}
	m.connection.Status = models.ConnectionReauthRequired
	connection.Status = models.ConnectionReauthRequired
	return true, nil
}

func (m *memoryCredentialStore) UpdateCredential(_ context.Context, current *models.Connection, credentials string) (bool, error) {
	m.mu.Lock()
	hook := m.casHook
	m.casHook = nil
	m.mu.Unlock()
	if hook != nil {
		hook()
	}

	m.mu.Lock()
	defer m.mu.Unlock()
	m.updateCalls++
	if m.connection == nil || m.connection.Revision != current.Revision ||
		m.connection.Status != models.ConnectionActive && m.connection.Status != models.ConnectionReauthRequired {
		return false, nil
	}
	m.connection.Revision++
	m.connection.Status = models.ConnectionActive
	m.connection.SetCredentials(credentials)
	return true, nil
}

func (m *memoryCredentialStore) mutate(fn func(*models.Connection)) {
	m.mu.Lock()
	defer m.mu.Unlock()
	fn(m.connection)
}

func testCredentialConnection(t *testing.T, revision int64, account, access, refresh, expiresAt string) *models.Connection {
	t.Helper()
	raw, err := json.Marshal(map[string]any{
		"authType":             "oauth2",
		"accessToken":          access,
		"refreshToken":         refresh,
		"tokenType":            "Bearer",
		"expiresAt":            expiresAt,
		"oauthAuthorizationId": "auth-1",
		"oauthAppId":           1,
	})
	if err != nil {
		t.Fatalf("marshal credential: %v", err)
	}
	conn := &models.Connection{
		ID: 7, WorkspaceID: 3, Provider: "airtable", Name: "default",
		AuthType: models.AuthOAuth2, Status: models.ConnectionActive, Revision: revision,
		Source: models.ConnectionSourceSelfHosted, ProviderAccountID: new(account),
	}
	conn.SetCredentials(string(raw))
	return conn
}

func newMemoryResolver(store *memoryCredentialStore, handler http.Handler) *credentialResolver {
	return &credentialResolver{
		store:    store,
		endpoint: oauthTestEndpoint(httptestOAuthHTTPAdapter{handler: handler}),
		now:      func(context.Context) time.Time { return credentialResolverNow },
	}
}

func TestCredentialResolverReturnsPostRefreshIdentityForStaleCaller(t *testing.T) {
	app := oauthTestApp("client-secret")
	app.ClientID = "client-id"
	store := &memoryCredentialStore{
		app: app,
		connection: testCredentialConnection(t, 2, "account-new", "fresh-access", "fresh-refresh",
			credentialResolverNow.Add(time.Hour).UTC().Format(time.RFC3339)),
	}
	var calls atomic.Int64
	resolver := newMemoryResolver(store, http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		calls.Add(1)
		http.Error(w, "unexpected refresh", http.StatusInternalServerError)
	}))
	stale := testCredentialConnection(t, 1, "account-old", "old-access", "old-refresh",
		credentialResolverNow.Add(-time.Minute).UTC().Format(time.RFC3339))
	provider := &contract.Provider{Service: "airtable", OAuth2: &contract.OAuth2AuthDefinition{
		TokenURL: "https://example.test/oauth/token",
	}}

	conn, credentials, err := resolver.resolve(context.Background(), stale, provider)
	if err != nil {
		t.Fatalf("resolve: %v", err)
	}
	if calls.Load() != 0 {
		t.Fatalf("token endpoint calls = %d, want 0", calls.Load())
	}
	if conn.Revision != 2 || derefAccount(conn) != "account-new" || conn.Status != models.ConnectionActive {
		t.Fatalf("post-refresh identity = revision %d account %q status %s, want 2 account-new active",
			conn.Revision, derefAccount(conn), conn.Status)
	}
	var payload map[string]any
	if err := json.Unmarshal([]byte(credentials), &payload); err != nil {
		t.Fatalf("decode credential: %v", err)
	}
	if payload["accessToken"] != "fresh-access" || payload["refreshToken"] != "fresh-refresh" ||
		payload["clientId"] != "client-id" || payload["clientSecret"] != "client-secret" {
		t.Fatalf("enriched credential = %v, want fresh tokens with client config", payload)
	}
}

func derefAccount(conn *models.Connection) string {
	if conn.ProviderAccountID == nil {
		return ""
	}
	return *conn.ProviderAccountID
}

func TestCredentialResolverSingleFlightSharesPostRefreshIdentity(t *testing.T) {
	store := &memoryCredentialStore{
		app:        oauthTestApp("client-secret"),
		connection: testCredentialConnection(t, 1, "account-1", "old-access", "shared-refresh", credentialResolverNow.Add(-time.Minute).UTC().Format(time.RFC3339)),
	}
	started := make(chan struct{})
	release := make(chan struct{})
	var once sync.Once
	var calls atomic.Int64
	resolver := newMemoryResolver(store, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		calls.Add(1)
		once.Do(func() { close(started) })
		<-release
		w.Header().Set("Content-Type", "application/json")
		_, _ = io.WriteString(w, `{"access_token":"fresh-access","refresh_token":"fresh-refresh","token_type":"Bearer","expires_in":3600}`)
	}))
	provider := &contract.Provider{Service: "airtable", OAuth2: &contract.OAuth2AuthDefinition{
		TokenURL: "https://example.test/oauth/token",
	}}
	type result struct {
		conn        *models.Connection
		credentials string
		err         error
	}
	results := make(chan result, 2)
	for range 2 {
		stale := testCredentialConnection(t, 1, "account-1", "old-access", "shared-refresh",
			credentialResolverNow.Add(-time.Minute).UTC().Format(time.RFC3339))
		go func() {
			conn, credentials, err := resolver.resolve(context.Background(), stale, provider)
			results <- result{conn, credentials, err}
		}()
	}
	<-started
	close(release)
	for i := range 2 {
		got := <-results
		if got.err != nil {
			t.Fatalf("concurrent resolve %d: %v", i, got.err)
		}
		if got.conn.Revision != 2 || derefAccount(got.conn) != "account-1" || got.conn.Status != models.ConnectionActive {
			t.Fatalf("concurrent resolve %d identity = revision %d account %q status %s, want 2 account-1 active",
				i, got.conn.Revision, derefAccount(got.conn), got.conn.Status)
		}
		var payload map[string]any
		if err := json.Unmarshal([]byte(got.credentials), &payload); err != nil {
			t.Fatalf("decode credential: %v", err)
		}
		if payload["accessToken"] != "fresh-access" || payload["refreshToken"] != "fresh-refresh" {
			t.Fatalf("concurrent resolve %d credential = %v, want fresh tokens", i, payload)
		}
	}
	if calls.Load() != 1 {
		t.Fatalf("token endpoint calls = %d, want 1", calls.Load())
	}
}

func TestCredentialResolverCasRetryReturnsPostRefreshIdentity(t *testing.T) {
	store := &memoryCredentialStore{
		app:        oauthTestApp("client-secret"),
		connection: testCredentialConnection(t, 1, "account-old", "old-access", "old-refresh", credentialResolverNow.Add(-time.Minute).UTC().Format(time.RFC3339)),
	}
	store.casHook = func() {
		store.mutate(func(conn *models.Connection) {
			conn.Revision = 2
			conn.Status = models.ConnectionReauthRequired
			conn.ProviderAccountID = new("account-concurrent")
		})
	}
	var recorded recordedOAuthRequest
	resolver := newMemoryResolver(store, oauthTestHandler(&recorded, http.StatusOK,
		`{"access_token":"fresh-access","refresh_token":"fresh-refresh","token_type":"Bearer","expires_in":3600}`))
	stale := testCredentialConnection(t, 1, "account-old", "old-access", "old-refresh",
		credentialResolverNow.Add(-time.Minute).UTC().Format(time.RFC3339))
	provider := &contract.Provider{Service: "airtable", OAuth2: &contract.OAuth2AuthDefinition{
		TokenURL: "https://example.test/oauth/token",
	}}

	conn, credentials, err := resolver.resolve(context.Background(), stale, provider)
	if err != nil {
		t.Fatalf("resolve: %v", err)
	}
	if conn.Revision != 3 || conn.Status != models.ConnectionActive || derefAccount(conn) != "account-concurrent" {
		t.Fatalf("post-CAS identity = revision %d status %s account %q, want 3 active account-concurrent",
			conn.Revision, conn.Status, derefAccount(conn))
	}
	var payload map[string]any
	if err := json.Unmarshal([]byte(credentials), &payload); err != nil {
		t.Fatalf("decode credential: %v", err)
	}
	if payload["accessToken"] != "fresh-access" || payload["refreshToken"] != "fresh-refresh" {
		t.Fatalf("CAS credential = %v, want fresh tokens", payload)
	}
}

func TestCredentialResolverInvalidGrantMarksReauthRequired(t *testing.T) {
	store := &memoryCredentialStore{
		app:        oauthTestApp("client-secret"),
		connection: testCredentialConnection(t, 1, "account-1", "old-access", "revoked-refresh", credentialResolverNow.Add(-time.Minute).UTC().Format(time.RFC3339)),
	}
	var recorded recordedOAuthRequest
	resolver := newMemoryResolver(store, oauthTestHandler(&recorded, http.StatusBadRequest,
		`{"error":"invalid_grant","error_description":"refresh token revoked"}`))
	stale := testCredentialConnection(t, 1, "account-1", "old-access", "revoked-refresh",
		credentialResolverNow.Add(-time.Minute).UTC().Format(time.RFC3339))
	provider := &contract.Provider{Service: "airtable", OAuth2: &contract.OAuth2AuthDefinition{
		TokenURL: "https://example.test/oauth/token",
	}}

	_, _, err := resolver.resolve(context.Background(), stale, provider)
	var runtimeErr *contract.RuntimeError
	if !errors.As(err, &runtimeErr) || runtimeErr.Code != contract.ErrOAuthReauthRequired.Code {
		t.Fatalf("error = %v, want %s", err, contract.ErrOAuthReauthRequired.Code)
	}
	if store.rejectCalls != 1 {
		t.Fatalf("reject calls = %d, want 1", store.rejectCalls)
	}
	store.mu.Lock()
	defer store.mu.Unlock()
	if store.connection.Status != models.ConnectionReauthRequired || store.connection.Revision != 1 {
		t.Fatalf("stored connection = status %s revision %d, want reauth_required revision 1",
			store.connection.Status, store.connection.Revision)
	}
}

func TestCredentialResolverReportsMissingOAuthApp(t *testing.T) {
	store := &memoryCredentialStore{
		connection: testCredentialConnection(t, 1, "account-1", "old-access", "old-refresh", credentialResolverNow.Add(-time.Minute).UTC().Format(time.RFC3339)),
	}
	resolver := newMemoryResolver(store, http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		_, _ = fmt.Fprint(w, "unexpected")
	}))
	stale := testCredentialConnection(t, 1, "account-1", "old-access", "old-refresh",
		credentialResolverNow.Add(-time.Minute).UTC().Format(time.RFC3339))
	provider := &contract.Provider{Service: "airtable", OAuth2: &contract.OAuth2AuthDefinition{
		TokenURL: "https://example.test/oauth/token",
	}}

	_, _, err := resolver.resolve(context.Background(), stale, provider)
	var runtimeErr *contract.RuntimeError
	if !errors.As(err, &runtimeErr) || runtimeErr.Code != contract.ErrOAuthClientConfigRequired.Code {
		t.Fatalf("error = %v, want %s", err, contract.ErrOAuthClientConfigRequired.Code)
	}
}
