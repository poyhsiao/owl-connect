package feature_test

import (
	"encoding/json"
	"reflect"
	"strings"
	"testing"

	"app/database/factories"
	"app/models"
	"app/services/runtime"
	"app/tests"

	"go.laravel.com/httpclienttest"
	"go.laravel.com/laraveltest"
	"go.laravel.com/model"
)

func saasDiscovery(actions []string, proxy bool) map[string]any {
	return map[string]any{
		"projectId": "project_1",
		"providerConfigs": []map[string]any{{
			"id":              "pc_1",
			"service":         "example",
			"displayName":     "Example",
			"callbackUrl":     "https://saas.example/callback",
			"effectiveScopes": []string{},
			"actionIds":       actions,
			"proxyAvailable":  proxy,
		}},
	}
}

func setupSaasExecution(t *testing.T, discovery map[string]any) (*laraveltest.Client, *httpclienttest.Fake, string, int64) {
	t.Helper()
	client := tests.New(t)
	ctx := client.Context()
	project := &models.ManagedProject{ID: 1, ManagedProjectID: "mp_1", ProjectID: "project_1", BaseURL: "https://saas.example"}
	project.SetValue("project-secret")
	if err := model.Create(ctx, project); err != nil {
		t.Fatalf("create managed project: %v", err)
	}
	ws := client.Create(factories.Workspace)
	_, plain, err := runtime.IssueRuntimeToken(ctx, ws.ID, runtime.IssueRuntimeTokenInput{Name: "agent", AllowedProxies: []string{"example"}})
	if err != nil {
		t.Fatalf("issue runtime token: %v", err)
	}
	client.Create(factories.Connection, func(c *models.Connection) {
		c.WorkspaceID = ws.ID
		c.Provider = "example"
		c.Name = "work"
		c.AuthType = models.AuthOAuth2
		c.Status = models.ConnectionActive
		c.Source = models.ConnectionSourceSaas
		c.ManagedProjectID = new("mp_1")
		c.ProviderConfigID = new("pc_1")
		c.ExternalUserID = new("open-connector:instance_1")
		c.RemoteAccountID = new("account_1")
		c.Revision = 1
	})
	fake := httpclienttest.New(client).
		Respond("saas.example/v1/saas/oauth/provider-configs", httpclienttest.JSON(map[string]any{
			"success": true, "data": discovery,
		})).
		PreventStrayRequests()

	return client, fake, plain, ws.ID
}

// BDD saas-hosting.feature scenario 6
func TestSaasConnectionExecutesActionRemotely(t *testing.T) {
	client, fake, plain, _ := setupSaasExecution(t, saasDiscovery([]string{"example.echo"}, true))
	fake.Respond("saas.example/v1/saas/actions/example.echo", httpclienttest.JSON(map[string]any{
		"success": true,
		"data": map[string]any{
			"executionId": "remote-action",
			"actionId":    "example.echo",
			"output":      map[string]any{"value": "remote"},
		},
	}))
	before, err := model.Query[models.Connection]().WhereEq("provider", "example").First(client.Context())
	if err != nil {
		t.Fatalf("read connection: %v", err)
	}

	withIdempotency := client.WithToken(plain).WithHeader("Idempotency-Key", "saas-action-replay")
	body := map[string]any{
		"input":          map[string]any{"value": "hello"},
		"connectionName": "work",
	}
	resp := withIdempotency.PostJSON("/v1/actions/example.echo", body)
	resp.AssertStatus(200)
	if !strings.Contains(resp.Body, `"value":"remote"`) || strings.Contains(resp.Body, `"echo"`) {
		t.Fatalf("response = %s, want remote output and no local executor output", resp.Body)
	}
	if resp.Header.Get("X-Owl-Remote-Execution-Id") != "remote-action" {
		t.Fatalf("remote execution header = %q", resp.Header.Get("X-Owl-Remote-Execution-Id"))
	}
	replayed := withIdempotency.PostJSON("/v1/actions/example.echo", body)
	replayed.AssertStatus(200)
	if replayed.Body != resp.Body || replayed.Header.Get("X-Owl-Remote-Execution-Id") != "remote-action" {
		t.Fatalf("replay = %q header %q, want original body and remote id", replayed.Body, replayed.Header.Get("X-Owl-Remote-Execution-Id"))
	}
	fake.AssertSentCount(2)
	fake.AssertSent(func(req *httpclienttest.Request) bool {
		if req.Method != "POST" || !strings.HasSuffix(req.URL, "/v1/saas/actions/example.echo") {
			return false
		}
		if !req.HasHeader("Authorization", "Bearer project-secret") {
			return false
		}
		var body map[string]any
		if err := json.Unmarshal(req.Body, &body); err != nil {
			return false
		}
		return body["providerConfigId"] == "pc_1" &&
			body["userId"] == "open-connector:instance_1" &&
			body["connectedAccountId"] == "account_1"
	})
	run, err := model.Query[models.Run]().WhereEq("action", "example.echo").First(client.Context())
	if err != nil {
		t.Fatalf("read run: %v", err)
	}
	if run.RemoteExecutionID == nil || *run.RemoteExecutionID != "remote-action" {
		t.Fatalf("run remote execution id = %v, want remote-action", run.RemoteExecutionID)
	}
	after, err := model.Query[models.Connection]().WhereEq("id", before.ID).First(client.Context())
	if err != nil {
		t.Fatalf("reload connection: %v", err)
	}
	if after.Revision != before.Revision {
		t.Fatalf("connection revision changed from %d to %d", before.Revision, after.Revision)
	}
}

// BDD saas-hosting.feature scenario 7
func TestSaasSourceWithoutManagedProjectIsRejected(t *testing.T) {
	client := tests.New(t)
	ctx := client.Context()
	ws := client.Create(factories.Workspace)
	_, plain, err := runtime.IssueRuntimeToken(ctx, ws.ID, runtime.IssueRuntimeTokenInput{Name: "agent", AllowedProxies: []string{"example"}})
	if err != nil {
		t.Fatalf("issue runtime token: %v", err)
	}
	client.Create(factories.Connection, func(c *models.Connection) {
		c.WorkspaceID = ws.ID
		c.Provider = "example"
		c.Name = "hosted"
		c.AuthType = models.AuthOAuth2
		c.Status = models.ConnectionActive
		c.Source = models.ConnectionSourceSaas
	})
	fake := httpclienttest.New(client).PreventStrayRequests()

	resp := client.WithToken(plain).PostJSON("/v1/actions/example.echo", map[string]any{
		"input":          map[string]any{"value": "local"},
		"connectionName": "hosted",
	})
	resp.AssertStatus(503)
	if !strings.Contains(resp.Body, "oauth_source_not_configured") {
		t.Fatalf("response = %s, want oauth_source_not_configured", resp.Body)
	}
	if strings.Contains(resp.Body, `"echo"`) {
		t.Fatalf("response = %s, hosted connection was handed to the local executor", resp.Body)
	}
	fake.AssertNothingSent()
}

func TestSaasSourceCapabilityRejectedWithoutLocalExecutor(t *testing.T) {
	client, fake, plain, _ := setupSaasExecution(t, saasDiscovery([]string{}, false))

	resp := client.WithToken(plain).PostJSON("/v1/actions/example.echo", map[string]any{
		"input":          map[string]any{"value": "hello"},
		"connectionName": "work",
	})
	resp.AssertStatus(400)
	if !strings.Contains(resp.Body, "oauth_source_unsupported") {
		t.Fatalf("response = %s, want oauth_source_unsupported", resp.Body)
	}
	fake.AssertSentCount(1)

	proxy := client.WithToken(plain).PostJSON("/v1/proxy/example", map[string]any{
		"endpoint": "/items", "method": "GET", "connectionName": "work",
	})
	proxy.AssertStatus(501)
	if !strings.Contains(proxy.Body, "proxy_not_supported") {
		t.Fatalf("response = %s, want proxy_not_supported", proxy.Body)
	}
	fake.AssertSentCount(2)
}

func TestSaasProxyExecutesRemotely(t *testing.T) {
	client, fake, plain, _ := setupSaasExecution(t, saasDiscovery([]string{"example.echo"}, true))
	fake.Respond("saas.example/v1/saas/proxy/example", httpclienttest.JSON(map[string]any{
		"success": true,
		"data": map[string]any{
			"status":  202,
			"headers": map[string]any{"content-type": "application/json"},
			"data":    map[string]any{"data": "nested"},
		},
		"meta": map[string]any{"executionId": "remote-proxy", "service": "example"},
	}))

	resp := client.WithToken(plain).PostJSON("/v1/proxy/example", map[string]any{
		"endpoint":       "/items",
		"method":         "post",
		"body":           "hello",
		"query":          map[string]any{"limit": "2"},
		"headers":        map[string]any{"X-Test": "value"},
		"connectionName": "work",
	})
	resp.AssertStatus(202)
	if !strings.Contains(resp.Body, `"nested"`) {
		t.Fatalf("proxy body = %s, want remote data", resp.Body)
	}
	if resp.Header.Get("X-Owl-Remote-Execution-Id") != "remote-proxy" {
		t.Fatalf("remote execution header = %q", resp.Header.Get("X-Owl-Remote-Execution-Id"))
	}
	fake.AssertSent(func(req *httpclienttest.Request) bool {
		if req.Method != "POST" || !strings.HasSuffix(req.URL, "/v1/saas/proxy/example") {
			return false
		}
		var body map[string]any
		if err := json.Unmarshal(req.Body, &body); err != nil {
			return false
		}
		request, _ := body["request"].(map[string]any)
		query, _ := request["query"].(map[string]any)
		headers, _ := request["headers"].(map[string]any)
		return body["providerConfigId"] == "pc_1" &&
			body["connectedAccountId"] == "account_1" &&
			request["endpoint"] == "/items" &&
			request["method"] == "POST" &&
			request["body"] == "hello" &&
			query["limit"] == "2" &&
			headers["X-Test"] == "value"
	})

	invalid := client.WithToken(plain).PostJSON("/v1/proxy/example", map[string]any{
		"endpoint": "/items", "method": "GET",
		"headers":        map[string]any{"Authorization": "Bearer secret"},
		"connectionName": "work",
	})
	invalid.AssertStatus(400)
	if !strings.Contains(invalid.Body, "invalid_input") {
		t.Fatalf("invalid proxy body = %s", invalid.Body)
	}
	fake.AssertNotSent(func(req *httpclienttest.Request) bool {
		return strings.Contains(req.URL, "/v1/saas/proxy/example") &&
			strings.Contains(string(req.Body), "Bearer secret")
	})
}

// BDD saas-hosting.feature scenario 9
func TestSaasActionFailureReplayPreservesStatusAndHeaders(t *testing.T) {
	client, fake, plain, _ := setupSaasExecution(t, saasDiscovery([]string{"example.echo"}, true))
	fake.Respond("saas.example/v1/saas/actions/example.echo", httpclienttest.JSON(map[string]any{
		"success":   false,
		"errorCode": "rate_limited",
		"message":   "Slow down",
		"meta":      map[string]any{"executionId": "remote-failure"},
	}).WithStatus(429).WithHeader("Retry-After", "9"))

	request := client.WithToken(plain).WithHeader("Idempotency-Key", "saas-failure-replay")
	body := map[string]any{
		"input":          map[string]any{"value": "hello"},
		"connectionName": "work",
	}
	first := request.PostJSON("/v1/actions/example.echo", body)
	first.AssertStatus(429)
	if first.Header.Get("Retry-After") != "9" || first.Header.Get("X-Owl-Remote-Execution-Id") != "remote-failure" {
		t.Fatalf("first failure headers = %v", first.Header)
	}
	replayed := request.PostJSON("/v1/actions/example.echo", body)
	replayed.AssertStatus(429)
	var firstPayload, replayPayload map[string]any
	if err := json.Unmarshal([]byte(first.Body), &firstPayload); err != nil {
		t.Fatalf("decode first body: %v", err)
	}
	if err := json.Unmarshal([]byte(replayed.Body), &replayPayload); err != nil {
		t.Fatalf("decode replay body: %v", err)
	}
	if !reflect.DeepEqual(firstPayload, replayPayload) {
		t.Fatalf("replay body = %s, want %s", replayed.Body, first.Body)
	}
	if replayed.Header.Get("Retry-After") != "9" || replayed.Header.Get("X-Owl-Remote-Execution-Id") != "remote-failure" {
		t.Fatalf("replay headers = %v", replayed.Header)
	}
	fake.AssertSentCount(2)
}

func TestSaasActionFailureClassificationAndAudit(t *testing.T) {
	client, fake, plain, _ := setupSaasExecution(t, saasDiscovery([]string{"example.echo"}, true))
	fake.Respond("saas.example/v1/saas/actions/example.echo", httpclienttest.JSON(map[string]any{
		"success":      false,
		"errorCode":    "rate_limited",
		"message":      "secret raw provider error",
		"data":         map[string]any{"token": "secret"},
		"meta":         map[string]any{"executionId": "remote-failure"},
		"errorMessage": "ignored",
	}).WithStatus(429).WithHeader("Retry-After", "9"))

	resp := client.WithToken(plain).PostJSON("/v1/actions/example.echo", map[string]any{
		"input":          map[string]any{"value": "hello"},
		"connectionName": "work",
	})
	resp.AssertStatus(429)
	if resp.Header.Get("Retry-After") != "9" {
		t.Fatalf("Retry-After = %q", resp.Header.Get("Retry-After"))
	}
	for _, want := range []string{`"errorCode":"rate_limited"`, `"failureKind":"rate_limited"`, `"remoteExecutionId":"remote-failure"`} {
		if !strings.Contains(resp.Body, want) {
			t.Fatalf("response = %s, want %s", resp.Body, want)
		}
	}
	if strings.Contains(resp.Body, "secret") {
		t.Fatalf("response leaked remote error payload: %s", resp.Body)
	}
	run, err := model.Query[models.Run]().WhereEq("action", "example.echo").First(client.Context())
	if err != nil {
		t.Fatalf("read run: %v", err)
	}
	if run.Status != models.RunFailed || run.FailureKind == nil || *run.FailureKind != "rate_limited" ||
		run.RemoteExecutionID == nil || *run.RemoteExecutionID != "remote-failure" {
		t.Fatalf("run = %+v, want failed with rate_limited and remote-failure", run)
	}
	if run.ErrorMessage == nil || strings.Contains(*run.ErrorMessage, "secret") {
		t.Fatalf("run error message = %v, leaks remote payload", run.ErrorMessage)
	}
	fake.AssertSentCount(2)
}
