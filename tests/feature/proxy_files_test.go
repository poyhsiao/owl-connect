package feature_test

import (
	"context"
	"strconv"
	"strings"
	"testing"
	"time"

	"go.laravel.com/db"
	"go.laravel.com/httpclienttest"
	"go.laravel.com/laraveltest"
	"go.laravel.com/model"

	"app/database/factories"
	"app/jobs"
	"app/models"
	"app/services"
	"app/services/catalog"
	"app/services/contract"
	"app/services/files"
	"app/services/providers"
	"app/services/providers/providertest"
	"app/services/runtime"
	"app/tests"
)

// BDD proxy-files.feature scenarios 1-5.

func proxyTestClient(t *testing.T, store *memoryStore, maxBytes int64) (*laraveltest.Client, *httpclienttest.Fake) {
	t.Helper()
	client := tests.New(t)
	services.From(client.Context()).Files = files.NewFileService(store)

	provider := providers.ExampleProvider()
	// The proxy fixtures always carry an api_key Connection, so this catalog
	// copy does not advertise no_auth: it must not synthesize a virtual one.
	provider.AuthTypes = []models.ConnectionAuthType{models.AuthAPIKey}
	provider.Proxy = &providers.HTTPProxyExecutor{MaxResponseBytes: maxBytes}
	cat := catalog.NewCatalog(provider)
	client = client.WithContext(func(ctx context.Context) context.Context {
		// The fake client never resolves provider.test; treat it as public.
		return contract.WithEgressResolve(ctx, providertest.PublicResolve)
	})
	svc := services.From(client.Context())
	svc.Catalog = cat
	svc.Runtime = runtime.NewRuntime(cat, svc.Files, svc.Runtime.Runs, svc.Connections)

	return client, httpclienttest.New(client)
}

func proxyConnection(t *testing.T, client *laraveltest.Client, workspace models.Workspace, name, apiKey string) {
	t.Helper()
	client.Create(factories.Connection, func(c *models.Connection) {
		c.WorkspaceID = workspace.ID
		c.Provider = "example"
		c.Name = name
		c.AuthType = models.AuthAPIKey
		c.Status = models.ConnectionActive
		c.SetCredentials(`{"baseUrl":"https://provider.test","apiKey":"` + apiKey + `"}`)
	})
}

func proxyToken(t *testing.T, client *laraveltest.Client, workspaceID int64, allowed ...string) string {
	t.Helper()
	_, plain, err := runtime.IssueRuntimeToken(client.Context(), workspaceID, runtime.IssueRuntimeTokenInput{
		Name:           "proxy",
		AllowedProxies: allowed,
	})
	if err != nil {
		t.Fatalf("issue token: %v", err)
	}

	return plain
}

func proxyRuns(t *testing.T, client *laraveltest.Client, workspaceID int64) []models.Run {
	t.Helper()
	runs, err := model.Query[models.Run]().Scope(models.RunForWorkspace(workspaceID)).OrderBy("id").Get(client.Context())
	if err != nil {
		t.Fatalf("runs: %v", err)
	}

	return runs
}

func TestProxyUsesConnectionCredentialAndCreatesRun(t *testing.T) {
	client, fake := proxyTestClient(t, newMemoryStore(), 1024)
	ws := client.Create(factories.Workspace)
	proxyConnection(t, client, ws, "default", "sekret-value")
	token := proxyToken(t, client, ws.ID, "example")

	fake.Respond("provider.test/v1/widgets*", httpclienttest.Text("credential=sekret-value"))

	resp := client.WithToken(token).PostJSON("/v1/proxy/example", map[string]any{
		"connection": "default",
		"endpoint":   "/v1/widgets",
		"method":     "GET",
		"query":      map[string]string{"page": "2"},
	})
	resp.AssertStatus(200)
	if strings.Contains(resp.Body, "sekret-value") || !strings.Contains(resp.Body, "[redacted]") {
		t.Fatalf("response = %s, want the echoed credential redacted", resp.Body)
	}
	fake.AssertSent(func(req *httpclienttest.Request) bool {
		return req.Method == "GET" &&
			req.HasHeader("Authorization", "Bearer sekret-value") &&
			strings.Contains(req.URL, "page=2")
	})

	runs := proxyRuns(t, client, ws.ID)
	if len(runs) != 1 || runs[0].Kind != models.RunKindProxy || runs[0].Status != models.RunSuccess {
		t.Fatalf("runs = %+v, want one successful proxy run", runs)
	}
	if runs[0].ConnectionID == nil {
		t.Fatalf("run = %+v, want the connection recorded", runs[0])
	}
	for _, field := range []*string{runs[0].InputSummary, runs[0].OutputSummary, runs[0].ErrorMessage} {
		if field != nil && strings.Contains(*field, "sekret-value") {
			t.Fatalf("run summary leaked the connection credential: %+v", runs[0])
		}
	}
}

// BDD proxy-files.feature scenario 6: private, loopback and link-local targets
// are rejected before any request is sent.
func TestProxyRejectsPrivateTarget(t *testing.T) {
	client, fake := proxyTestClient(t, newMemoryStore(), 1024)
	ws := client.Create(factories.Workspace)
	client.Create(factories.Connection, func(c *models.Connection) {
		c.WorkspaceID = ws.ID
		c.Provider = "example"
		c.Name = "default"
		c.AuthType = models.AuthAPIKey
		c.Status = models.ConnectionActive
		c.SetCredentials(`{"baseUrl":"http://169.254.169.254","apiKey":"sekret-value"}`)
	})
	token := proxyToken(t, client, ws.ID, "example")

	resp := client.WithToken(token).PostJSON("/v1/proxy/example", map[string]any{
		"endpoint": "/latest/meta-data",
		"method":   "GET",
	})
	resp.AssertStatus(403)
	if !strings.Contains(resp.Body, "proxy_target_blocked") {
		t.Fatalf("body = %s, want proxy_target_blocked", resp.Body)
	}
	fake.AssertNothingSent()
}

func TestProxyPolicyDenied(t *testing.T) {
	client, fake := proxyTestClient(t, newMemoryStore(), 1024)
	ws := client.Create(factories.Workspace)
	proxyConnection(t, client, ws, "default", "sekret-value")
	token := proxyToken(t, client, ws.ID) // no allowed proxies

	resp := client.WithToken(token).PostJSON("/v1/proxy/example", map[string]any{
		"endpoint": "/v1/widgets",
		"method":   "GET",
	})
	resp.AssertStatus(403)
	if !strings.Contains(resp.Body, "policy_denied") {
		t.Fatalf("body = %s, want policy_denied", resp.Body)
	}
	fake.AssertNothingSent()

	runs := proxyRuns(t, client, ws.ID)
	if len(runs) != 1 || runs[0].Kind != models.RunKindProxy || runs[0].Status != models.RunFailed {
		t.Fatalf("runs = %+v, want one failed proxy run", runs)
	}
}

func TestProxyCannotUseAnotherWorkspaceConnection(t *testing.T) {
	client, fake := proxyTestClient(t, newMemoryStore(), 1024)
	wsA := client.Create(factories.Workspace)
	wsB := client.Create(factories.Workspace)
	proxyConnection(t, client, wsB, "default", "workspace-b-secret")
	tokenA := proxyToken(t, client, wsA.ID, "example")

	resp := client.WithToken(tokenA).PostJSON("/v1/proxy/example", map[string]any{
		"endpoint": "/v1/widgets",
		"method":   "GET",
	})
	resp.AssertStatus(404)
	if !strings.Contains(resp.Body, "connection_not_found") || strings.Contains(resp.Body, "workspace-b-secret") {
		t.Fatalf("body = %s, want connection_not_found without workspace B data", resp.Body)
	}
	fake.AssertNothingSent()
}

func TestProxyResponseSizeIsBounded(t *testing.T) {
	client, fake := proxyTestClient(t, newMemoryStore(), 32)
	ws := client.Create(factories.Workspace)
	proxyConnection(t, client, ws, "default", "sekret-value")
	token := proxyToken(t, client, ws.ID, "example")

	fake.Respond("provider.test/large", httpclienttest.Text(strings.Repeat("x", 100)))

	resp := client.WithToken(token).PostJSON("/v1/proxy/example", map[string]any{
		"endpoint": "/large",
		"method":   "GET",
	})
	resp.AssertStatus(502)
	if !strings.Contains(resp.Body, "proxy_response_too_large") {
		t.Fatalf("body = %s, want proxy_response_too_large", resp.Body)
	}

	runs := proxyRuns(t, client, ws.ID)
	if len(runs) != 1 || runs[0].Status != models.RunFailed || runs[0].ErrorMessage == nil ||
		!strings.Contains(*runs[0].ErrorMessage, "proxy_response_too_large") {
		t.Fatalf("runs = %+v, want a failed run naming the size cap", runs)
	}
}

func TestProxyTransitFileWorkspacePrefixAndIsolation(t *testing.T) {
	store := newMemoryStore()
	client, fake := proxyTestClient(t, store, 1024)
	wsA := client.Create(factories.Workspace)
	wsB := client.Create(factories.Workspace)
	proxyConnection(t, client, wsA, "default", "sekret-value")
	proxyConnection(t, client, wsB, "default", "workspace-b-secret")
	tokenA := proxyToken(t, client, wsA.ID, "example")
	tokenB := proxyToken(t, client, wsB.ID, "example")

	uploadJSON(client, tokenA, "input.txt", "file input").AssertStatus(201)
	originalID := fileIDFor(t, client, wsA.ID, "input.txt")

	fake.Respond("provider.test/upload", httpclienttest.Text("ok"))
	resp := client.WithToken(tokenA).PostJSON("/v1/proxy/example", map[string]any{
		"endpoint": "/upload",
		"method":   "POST",
		"fileId":   originalID,
	})
	resp.AssertStatus(200)
	fake.AssertSent(func(req *httpclienttest.Request) bool {
		return string(req.Body) == "file input"
	})

	transit, err := model.Query[models.FileRecord]().
		Scope(models.FileForWorkspace(wsA.ID)).
		WhereEq("status", models.FileStatusTransit).
		First(client.Context())
	if err != nil {
		t.Fatalf("transit file: %v", err)
	}
	prefix := "workspaces/" + strconv.FormatInt(wsA.ID, 10) + "/transit/"
	if !strings.HasPrefix(transit.Path, prefix) {
		t.Fatalf("transit path %q is outside workspace prefix %q", transit.Path, prefix)
	}
	if !store.has(transit.Path) {
		t.Fatalf("transit content is not stored under %q", transit.Path)
	}

	path := "/v1/files/" + strconv.FormatInt(transit.ID, 10)
	client.WithToken(tokenB).Get(path).AssertStatus(404)
	client.WithToken(tokenA).Get(path).AssertStatus(200)

	sentBefore := len(fake.Sent())
	other := client.WithToken(tokenB).PostJSON("/v1/proxy/example", map[string]any{
		"endpoint": "/upload",
		"method":   "POST",
		"fileId":   originalID,
	})
	other.AssertStatus(404)
	if !strings.Contains(other.Body, "file_not_found") {
		t.Fatalf("body = %s, want file_not_found", other.Body)
	}
	if len(fake.Sent()) != sentBefore {
		t.Fatal("workspace B reached the provider with workspace A's file")
	}
}

func TestTransitFileRetentionCleanup(t *testing.T) {
	store := newMemoryStore()
	client, _ := proxyTestClient(t, store, 1024)
	ws := client.Create(factories.Workspace)
	token, _, err := runtime.IssueRuntimeToken(client.Context(), ws.ID, runtime.IssueRuntimeTokenInput{Name: "transit"})
	if err != nil {
		t.Fatalf("issue token: %v", err)
	}
	files := services.From(client.Context()).Files

	expired, err := files.UploadTransit(client.Context(), token, "expired.txt", []byte("old"), "text/plain")
	if err != nil {
		t.Fatalf("upload expired transit: %v", err)
	}
	fresh, err := files.UploadTransit(client.Context(), token, "fresh.txt", []byte("new"), "text/plain")
	if err != nil {
		t.Fatalf("upload fresh transit: %v", err)
	}
	past := time.Now().Add(-time.Hour)
	if _, err := model.Query[models.FileRecord]().WhereEq("id", expired.ID).
		Update(client.Context(), db.Values{"expires_at": past}); err != nil {
		t.Fatalf("expire transit: %v", err)
	}

	if err := (jobs.PruneTransitFiles{}).Handle(client.Context()); err != nil {
		t.Fatalf("prune transit: %v", err)
	}

	if _, err := model.Query[models.FileRecord]().WhereEq("id", expired.ID).First(client.Context()); err == nil {
		t.Fatalf("expired transit file %d still exists", expired.ID)
	}
	if store.has(expired.Path) {
		t.Fatalf("expired transit content %q still exists", expired.Path)
	}
	if _, err := model.Query[models.FileRecord]().WhereEq("id", fresh.ID).First(client.Context()); err != nil {
		t.Fatalf("fresh transit file was removed: %v", err)
	}
	if !store.has(fresh.Path) {
		t.Fatalf("fresh transit content %q was removed", fresh.Path)
	}
}
