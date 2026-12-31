package feature_test

import (
	"crypto"
	"crypto/rand"
	"crypto/rsa"
	"crypto/sha256"
	"encoding/base64"
	"encoding/json"
	"math/big"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"app/database/factories"
	"app/handlers/mcp"
	"app/models"
	"app/services/runtime"
	"app/tests"

	"go.laravel.com/model"
)

type testJWKS struct {
	key *rsa.PrivateKey
	kid string
}

func newTestJWKS(t *testing.T) testJWKS {
	t.Helper()
	key, err := rsa.GenerateKey(rand.Reader, 2048)
	if err != nil {
		t.Fatalf("generate key: %v", err)
	}
	return testJWKS{key: key, kid: "test-key-1"}
}

func b64url(b []byte) string { return base64.RawURLEncoding.EncodeToString(b) }

func (j testJWKS) handler(endorsements ...string) http.Handler {
	n := b64url(j.key.N.Bytes())
	e := b64url(big.NewInt(int64(j.key.E)).Bytes())
	return http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(w).Encode(map[string]any{
			"keys": []map[string]any{{
				"kty": "RSA", "kid": j.kid, "alg": "RS256", "use": "sig",
				"n": n, "e": e, "endorsements": endorsements,
			}},
		})
	})
}

func (j testJWKS) sign(t *testing.T, claims map[string]any) string {
	t.Helper()
	header, err := json.Marshal(map[string]any{"alg": "RS256", "kid": j.kid, "typ": "JWT"})
	if err != nil {
		t.Fatalf("header: %v", err)
	}
	payload, err := json.Marshal(claims)
	if err != nil {
		t.Fatalf("payload: %v", err)
	}
	signingInput := b64url(header) + "." + b64url(payload)
	digest := sha256.Sum256([]byte(signingInput))
	signature, err := rsa.SignPKCS1v15(rand.Reader, j.key, crypto.SHA256, digest[:])
	if err != nil {
		t.Fatalf("sign: %v", err)
	}

	return signingInput + "." + b64url(signature)
}

func TestRuntimeJWTAuthenticatesAndIsolatesWorkspaces(t *testing.T) {
	jwks := newTestJWKS(t)
	server := httptest.NewServer(jwks.handler())
	t.Cleanup(server.Close)
	t.Setenv(runtime.EnvRuntimeJWKSURI, server.URL)
	t.Setenv(runtime.EnvRuntimeJWTIssuer, "https://issuer.test")
	t.Setenv(runtime.EnvRuntimeJWTAudience, "owl-runtime")
	t.Setenv(runtime.EnvRuntimeAllowedActions, "example.echo")

	client := tests.New(t)
	ws := client.Create(factories.Workspace)
	other := client.Create(factories.Workspace)
	if _, err := runtime.UpdateWorkspacePolicy(client.Context(), ws.ID, runtime.PolicyInput{
		AllowedConnections: []string{"default"},
	}); err != nil {
		t.Fatalf("workspace policy: %v", err)
	}
	stored := client.Create(factories.Connection, func(c *models.Connection) {
		c.WorkspaceID = ws.ID
		c.Provider = "example"
		c.Name = "default"
		c.AuthType = models.AuthNoAuth
		c.Status = models.ConnectionActive
	})

	claims := map[string]any{
		"iss": "https://issuer.test", "aud": "owl-runtime",
		"exp": time.Now().Add(time.Hour).Unix(), "workspace_id": ws.ID,
	}
	token := jwks.sign(t, claims)
	resp := client.WithToken(token).GetJSON("/v1/apps")
	resp.AssertStatus(200)
	if !strings.Contains(resp.Body, `"id":"`+itoa(stored.ID)+`"`) {
		t.Fatalf("jwt apps = %s, want the stored example connection", resp.Body)
	}

	// A token bound to another workspace cannot see the first workspace's apps.
	foreignClaims := map[string]any{
		"iss": "https://issuer.test", "aud": "owl-runtime",
		"exp": time.Now().Add(time.Hour).Unix(), "workspace_id": other.ID,
	}
	foreign := client.WithToken(jwks.sign(t, foreignClaims)).GetJSON("/v1/apps")
	foreign.AssertStatus(200)
	if strings.Contains(foreign.Body, `"id":"`+itoa(stored.ID)+`"`) {
		t.Fatalf("foreign jwt apps = %s, leaked workspace data", foreign.Body)
	}

	// A JWT execution is audited like any other run (no foreign key error from ID=0).
	client.WithToken(token).PostJSON("/v1/actions/example.echo", map[string]any{"input": map[string]any{"via": "jwt"}}).AssertStatus(200)
	runs := client.WithToken(token).GetJSON("/api/runs")
	runs.AssertStatus(200)
	if !strings.Contains(runs.Body, `"actionId":"example.echo"`) {
		t.Fatalf("jwt runs = %s, want audited run", runs.Body)
	}

	jwtTools := client.WithToken(token).GetJSON("/mcp/tools")
	jwtTools.AssertStatus(200)
	mcpStatus, mcpBody := mcpPost(t, client, "/mcp", `{"jsonrpc":"2.0","id":1,"method":"tools/call","params":{"name":"search_actions","arguments":{"query":"echo"}}}`, token)
	if mcpStatus != http.StatusOK || !strings.Contains(mcpBody, "example.echo") {
		t.Fatalf("jwt mcp status = %d, body = %s", mcpStatus, mcpBody)
	}

	// Wrong signature, issuer, audience, expiry, or missing workspace claim is rejected.
	tampered := token[:len(token)-2] + "AA"
	client.WithToken(tampered).GetJSON("/v1/apps").AssertStatus(401)
	for _, invalid := range []map[string]any{
		{"iss": "https://wrong.test", "aud": "owl-runtime", "exp": time.Now().Add(time.Hour).Unix(), "workspace_id": ws.ID},
		{"iss": "https://issuer.test", "aud": "wrong", "exp": time.Now().Add(time.Hour).Unix(), "workspace_id": ws.ID},
		{"iss": "https://issuer.test", "aud": "owl-runtime", "exp": time.Now().Add(-time.Hour).Unix(), "workspace_id": ws.ID},
		{"iss": "https://issuer.test", "aud": "owl-runtime", "exp": time.Now().Add(time.Hour).Unix()},
	} {
		client.WithToken(jwks.sign(t, invalid)).GetJSON("/v1/apps").AssertStatus(401)
	}
	if _, err := runtime.NewJWTVerifier(server.URL, "https://issuer.test", ""); err == nil {
		t.Fatal("partial JWKS configuration must be rejected")
	}
}

// BDD runtime-access.feature scenarios 10
func TestRuntimeJWTRequiresExplicitPolicyAllowlist(t *testing.T) {
	jwks := newTestJWKS(t)
	server := httptest.NewServer(jwks.handler())
	t.Cleanup(server.Close)
	t.Setenv(runtime.EnvRuntimeJWKSURI, server.URL)
	t.Setenv(runtime.EnvRuntimeJWTIssuer, "https://issuer.test")
	t.Setenv(runtime.EnvRuntimeJWTAudience, "owl-runtime")

	client := tests.New(t)
	ws := client.Create(factories.Workspace)
	client.Create(factories.Connection, func(c *models.Connection) {
		c.WorkspaceID = ws.ID
		c.Provider = "example"
		c.Name = "default"
		c.AuthType = models.AuthNoAuth
		c.Status = models.ConnectionActive
	})
	token := jwks.sign(t, map[string]any{
		"iss": "https://issuer.test", "aud": "owl-runtime",
		"exp": time.Now().Add(time.Hour).Unix(), "workspace_id": ws.ID,
	})

	denied := client.WithToken(token).PostJSON("/v1/actions/example.echo", map[string]any{"input": map[string]any{}})
	denied.AssertStatus(403)
	if !strings.Contains(denied.Body, "policy_denied") {
		t.Fatalf("jwt without allowlist = %s, want policy_denied", denied.Body)
	}
	if _, err := runtime.UpdateWorkspacePolicy(client.Context(), ws.ID, runtime.PolicyInput{
		AllowedActions:     []string{"example.echo"},
		AllowedConnections: []string{"default"},
	}); err != nil {
		t.Fatalf("workspace policy: %v", err)
	}
	client.WithToken(token).PostJSON("/v1/actions/example.echo", map[string]any{"input": map[string]any{}}).AssertStatus(200)
}

// BDD runtime-access.feature scenarios 9
func TestRuntimeJWTExpiresInsideMCPSSESession(t *testing.T) {
	jwks := newTestJWKS(t)
	server := httptest.NewServer(jwks.handler())
	t.Cleanup(server.Close)
	t.Setenv(runtime.EnvRuntimeJWKSURI, server.URL)
	t.Setenv(runtime.EnvRuntimeJWTIssuer, "https://issuer.test")
	t.Setenv(runtime.EnvRuntimeJWTAudience, "owl-runtime")

	client := tests.New(t)
	ws := client.Create(factories.Workspace)
	client.Create(factories.Connection, func(c *models.Connection) {
		c.WorkspaceID = ws.ID
		c.Provider = "example"
		c.Name = "default"
		c.AuthType = models.AuthNoAuth
		c.Status = models.ConnectionActive
	})

	expires := time.Now().Add(2 * time.Second)
	token := jwks.sign(t, map[string]any{
		"iss": "https://issuer.test", "aud": "owl-runtime",
		"exp": expires.Unix(), "workspace_id": ws.ID,
	})
	handler := mcp.SSE()
	recorder, cancel := connectSSE(t, client, handler, token)
	defer cancel()
	endpoint := sseEventEndpoint(t, recorder)
	if status := postSSE(t, handler, endpoint, initializeRequest, token); status != http.StatusAccepted {
		t.Fatalf("initialize POST status = %d, want 202", status)
	}
	waitForSSEEvent(t, recorder, "message")

	time.Sleep(time.Until(expires.Add(100 * time.Millisecond)))

	call := `{"jsonrpc":"2.0","id":2,"method":"tools/call","params":{"name":"execute_action","arguments":{"actionId":"example.echo","input":{"hello":"world"}}}}`
	if status := postSSE(t, handler, endpoint, call, token); status != http.StatusAccepted {
		t.Fatalf("tools/call POST status = %d, want 202", status)
	}
	result, rpcError := waitForRPC(t, recorder, 2)
	if !strings.Contains(string(result)+string(rpcError), "Runtime Token") {
		t.Fatalf("tools/call result = %s error = %s, want Runtime Token rejection", result, rpcError)
	}
	runs, err := model.Query[models.Run]().WhereEq("workspace_id", ws.ID).Get(client.Context())
	if err != nil {
		t.Fatalf("runs: %v", err)
	}
	if len(runs) != 0 {
		t.Fatalf("runs = %d, want none after JWT expiry", len(runs))
	}
}
