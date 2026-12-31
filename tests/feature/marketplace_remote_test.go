package feature_test

import (
	"encoding/json"
	"strings"
	"testing"

	"app/database/factories"
	"app/models"
	"app/services"
	"app/services/runtime"
	"app/tests"

	"go.laravel.com/httpclienttest"
)

func marketplaceDiscovery() map[string]any {
	return map[string]any{
		"version":  1,
		"id":       "test",
		"name":     "Test Marketplace",
		"pricing":  "metered",
		"validate": "/validate",
		"endpoint": "/actions",
		"actions":  []string{"example.echo", "remote.only"},
	}
}

// BDD marketplace.feature scenario 4
func TestMarketplaceAPIConfigurationAndRemoteExecution(t *testing.T) {
	client := tests.New(t)
	ctx := client.Context()
	ws := client.Create(factories.Workspace)
	_, plain, err := runtime.IssueRuntimeToken(ctx, ws.ID, runtime.IssueRuntimeTokenInput{Name: "agent"})
	if err != nil {
		t.Fatalf("issue runtime token: %v", err)
	}
	other := client.Create(factories.Workspace)
	_, otherPlain, err := runtime.IssueRuntimeToken(ctx, other.ID, runtime.IssueRuntimeTokenInput{Name: "other"})
	if err != nil {
		t.Fatalf("issue other runtime token: %v", err)
	}
	auth := client.WithToken(plain)
	adminUser := client.Create(factories.User, func(u *models.User) { u.IsSuperAdmin = true })
	admin := client.ActingAs(&adminUser)
	regular := client.Create(factories.User)
	client.ActingAs(&regular).GetJSON("/api/marketplace").AssertStatus(403)
	fake := httpclienttest.New(client).
		Respond("connector.oomol.com/.well-known/oomol-connector-marketplace", httpclienttest.JSON(map[string]any{
			"version": 1, "id": "oomol", "name": "Default Marketplace", "pricing": "metered",
			"validate": "/validate", "endpoint": "/actions", "actions": []string{"example.echo"},
		})).
		Respond("marketplace.example/discovery", httpclienttest.JSON(marketplaceDiscovery())).
		Respond("marketplace.example/validate", httpclienttest.Status(204)).
		Respond("marketplace.example/actions/example.echo", httpclienttest.AnswerFunc(func(req *httpclienttest.Request) httpclienttest.Answer {
			if !req.HasHeader("Authorization", "Bearer market-secret") {
				return httpclienttest.Status(401)
			}
			var body map[string]any
			if err := json.Unmarshal(req.Body, &body); err != nil {
				return httpclienttest.Status(400)
			}
			input, _ := body["input"].(map[string]any)
			if input["x"] != float64(1) {
				return httpclienttest.Status(400)
			}
			return httpclienttest.JSON(map[string]any{"success": true, "data": map[string]any{"value": "remote"}})
		})).
		PreventStrayRequests()

	configured := admin.PutJSON("/api/marketplace", map[string]any{
		"discoveryUrl": "https://marketplace.example/discovery",
		"apiKey":       "market-secret",
	})
	configured.AssertStatus(200)
	for _, want := range []string{
		`"configured":true`, `"enabled":true`, `"status":"available"`,
		`"compatibleActionCount":1`, `"compatibleProviderCount":1`, `"id":"test"`, `"pricing":"metered"`,
	} {
		if !strings.Contains(configured.Body, want) {
			t.Fatalf("configured state = %s, want %s", configured.Body, want)
		}
	}
	if strings.Contains(configured.Body, "market-secret") {
		t.Fatalf("configured state leaked the API key: %s", configured.Body)
	}
	fake.AssertSent(func(req *httpclienttest.Request) bool {
		return strings.HasSuffix(req.URL, "/validate") && req.Method == "POST" &&
			req.HasHeader("Authorization", "Bearer market-secret")
	})

	state := admin.GetJSON("/api/marketplace")
	state.AssertStatus(200)
	if !strings.Contains(state.Body, `"status":"available"`) {
		t.Fatalf("state = %s", state.Body)
	}
	discovery := admin.GetJSON("/api/marketplace/discovery")
	discovery.AssertStatus(200)
	if !strings.Contains(discovery.Body, `"name":"Default Marketplace"`) || !strings.Contains(discovery.Body, `"example.echo"`) {
		t.Fatalf("default discovery = %s", discovery.Body)
	}

	preferences := auth.GetJSON("/api/provider-preferences")
	preferences.AssertStatus(200)
	if !strings.Contains(preferences.Body, `"service":"example"`) || !strings.Contains(preferences.Body, `"enabled":true`) {
		t.Fatalf("preferences = %s", preferences.Body)
	}
	disabled := auth.PatchJSON("/api/provider-preferences/example", map[string]any{"enabled": false})
	disabled.AssertStatus(200)
	if !strings.Contains(disabled.Body, `"enabled":false`) {
		t.Fatalf("disabled preference = %s", disabled.Body)
	}
	otherPreferences := client.WithToken(otherPlain).GetJSON("/api/provider-preferences")
	otherPreferences.AssertStatus(200)
	if !strings.Contains(otherPreferences.Body, `"enabled":true`) {
		t.Fatalf("other workspace preference = %s, want unaffected", otherPreferences.Body)
	}

	// example is a no_auth provider: the marketplace connection takes part
	// only when selected by its alias (reference resolveMarketplaceSummary).
	blocked := auth.PostJSON("/v1/actions/example.echo", map[string]any{
		"connectionName": "marketplace_test",
		"input":          map[string]any{"x": 1},
	})
	blocked.AssertStatus(404)
	if !strings.Contains(blocked.Body, "connection_not_found") {
		t.Fatalf("disabled marketplace action = %s", blocked.Body)
	}
	fake.AssertNotSent(func(req *httpclienttest.Request) bool { return strings.HasSuffix(req.URL, "/actions/example.echo") })

	enabled := auth.PatchJSON("/api/provider-preferences/example", map[string]any{"enabled": true})
	enabled.AssertStatus(200)

	executed := auth.PostJSON("/v1/actions/example.echo", map[string]any{
		"connectionName": "marketplace_test",
		"input":          map[string]any{"x": 1},
	})
	executed.AssertStatus(200)
	if !strings.Contains(executed.Body, `"value":"remote"`) {
		t.Fatalf("marketplace action = %s", executed.Body)
	}
	byID := auth.PostJSON("/v1/actions/example.echo", map[string]any{
		"input":        map[string]any{"x": 1},
		"connectionId": "marketplace:test:example",
	})
	byID.AssertStatus(200)
	if !strings.Contains(byID.Body, `"value":"remote"`) {
		t.Fatalf("marketplace action by id = %s", byID.Body)
	}
	sent := len(fake.Sent())
	conflict := auth.PostJSON("/v1/actions/example.echo", map[string]any{
		"input":          map[string]any{"x": 1},
		"connectionId":   "marketplace:test:example",
		"connectionName": "work",
	})
	conflict.AssertStatus(400)
	if !strings.Contains(conflict.Body, "invalid_input") {
		t.Fatalf("conflicting marketplace selector = %s", conflict.Body)
	}
	if len(fake.Sent()) != sent {
		t.Fatal("conflicting marketplace selector sent a request")
	}
	fake.AssertSent(func(req *httpclienttest.Request) bool {
		return req.Method == "POST" && strings.HasSuffix(req.URL, "/actions/example.echo") &&
			req.HasHeader("Authorization", "Bearer market-secret")
	})

	apps := auth.GetJSON("/v1/apps")
	apps.AssertStatus(200)
	for _, want := range []string{`"id":"marketplace:test:example"`, `"alias":"marketplace_test"`, `"authType":"marketplace"`, `"marketplace":{"id":"test","pricing":"metered"}`} {
		if !strings.Contains(apps.Body, want) {
			t.Fatalf("apps = %s, want %s", apps.Body, want)
		}
	}
	authenticated := auth.GetJSON("/v1/apps/authenticated")
	authenticated.AssertStatus(200)
	if !strings.Contains(authenticated.Body, `"example"`) {
		t.Fatalf("authenticated apps = %s", authenticated.Body)
	}

	incompatible := auth.PostJSON("/v1/actions/airtable.create_base", map[string]any{"input": map[string]any{}})
	incompatible.AssertStatus(404)
	fake.AssertNotSent(func(req *httpclienttest.Request) bool {
		return strings.HasSuffix(req.URL, "/actions/airtable.create_base")
	})

	removed := admin.DeleteJSON("/api/marketplace")
	removed.AssertStatus(200)
	if !strings.Contains(removed.Body, `"configured":false`) || !strings.Contains(removed.Body, `"status":"disabled"`) {
		t.Fatalf("removed marketplace = %s", removed.Body)
	}
	// Removed marketplace falls back to the local virtual no_auth connection.
	sentBeforeLocal := len(fake.Sent())
	afterRemove := auth.PostJSON("/v1/actions/example.echo", map[string]any{"input": map[string]any{"x": 1}})
	afterRemove.AssertStatus(200)
	if !strings.Contains(afterRemove.Body, `"echo"`) || strings.Contains(afterRemove.Body, "remote") {
		t.Fatalf("removed marketplace action = %s, want local echo", afterRemove.Body)
	}
	if len(fake.Sent()) != sentBeforeLocal {
		t.Fatal("local no_auth fallback sent a marketplace request")
	}
}

// BDD marketplace.feature scenario 5
func TestMarketplaceAPIRejectsInvalidDiscoveryAndBadKey(t *testing.T) {
	client := tests.New(t)
	adminUser := client.Create(factories.User, func(u *models.User) { u.IsSuperAdmin = true })
	admin := client.ActingAs(&adminUser)
	fake := httpclienttest.New(client).
		Respond("bad.example/discovery", httpclienttest.JSON(map[string]any{
			"version": 1, "id": "bad", "name": "Bad", "pricing": "free",
			"validate": "https://evil.example/validate", "endpoint": "/actions", "actions": []string{"example.echo"},
		})).
		Respond("marketplace.example/discovery", httpclienttest.JSON(marketplaceDiscovery())).
		Respond("marketplace.example/validate", httpclienttest.Status(401)).
		PreventStrayRequests()

	for _, discoveryURL := range []string{"http://127.0.0.1/discovery", "http://marketplace.example/discovery", "https://localhost/discovery", "https://user:secret@marketplace.example/discovery", "https://100.100.100.200/discovery", "https://2130706433/discovery", "https://[64:ff9b::7f00:1]/discovery", "https://0x7f.0.0.1/discovery"} {
		blocked := admin.PutJSON("/api/marketplace", map[string]any{
			"discoveryUrl": discoveryURL, "apiKey": "secret",
		})
		blocked.AssertStatus(400)
		if !strings.Contains(blocked.Body, "invalid_marketplace_discovery") {
			t.Fatalf("unsafe discovery URL %s = %s", discoveryURL, blocked.Body)
		}
	}
	invalid := admin.PutJSON("/api/marketplace", map[string]any{
		"discoveryUrl": "https://bad.example/discovery", "apiKey": "secret",
	})
	invalid.AssertStatus(400)
	if !strings.Contains(invalid.Body, "invalid_marketplace_discovery") {
		t.Fatalf("invalid discovery = %s", invalid.Body)
	}
	state := admin.GetJSON("/api/marketplace")
	state.AssertStatus(200)
	if !strings.Contains(state.Body, `"configured":false`) {
		t.Fatalf("state after invalid discovery = %s", state.Body)
	}

	emptyKey := admin.PutJSON("/api/marketplace", map[string]any{
		"discoveryUrl": "https://marketplace.example/discovery", "apiKey": "",
	})
	emptyKey.AssertStatus(400)
	if !strings.Contains(emptyKey.Body, "invalid_input") {
		t.Fatalf("empty key = %s", emptyKey.Body)
	}

	rejected := admin.PutJSON("/api/marketplace", map[string]any{
		"discoveryUrl": "https://marketplace.example/discovery", "apiKey": "bad-key",
	})
	rejected.AssertStatus(502)
	if !strings.Contains(rejected.Body, "marketplace_auth_error") || strings.Contains(rejected.Body, "bad-key") {
		t.Fatalf("rejected key = %s", rejected.Body)
	}
	state = admin.GetJSON("/api/marketplace")
	if !strings.Contains(state.Body, `"configured":false`) {
		t.Fatalf("state after bad key = %s", state.Body)
	}
	fake.AssertSent(func(req *httpclienttest.Request) bool {
		return strings.HasSuffix(req.URL, "/validate") && req.HasHeader("Authorization", "Bearer bad-key")
	})
}

func TestMarketplaceExecutionRejectsSuccessEnvelopeOnNon2xx(t *testing.T) {
	client := tests.New(t)
	ctx := client.Context()
	ws := client.Create(factories.Workspace)
	_, plain, err := runtime.IssueRuntimeToken(ctx, ws.ID, runtime.IssueRuntimeTokenInput{Name: "agent"})
	if err != nil {
		t.Fatalf("issue runtime token: %v", err)
	}
	auth := client.WithToken(plain)
	adminUser := client.Create(factories.User, func(u *models.User) { u.IsSuperAdmin = true })
	admin := client.ActingAs(&adminUser)
	httpclienttest.New(client).
		Respond("marketplace.example/discovery", httpclienttest.JSON(marketplaceDiscovery())).
		Respond("marketplace.example/validate", httpclienttest.Status(204)).
		Respond("marketplace.example/actions/example.echo", httpclienttest.JSON(map[string]any{
			"success": true,
			"data":    map[string]any{"value": "spoofed"},
		}).WithStatus(500)).
		PreventStrayRequests()

	admin.PutJSON("/api/marketplace", map[string]any{
		"discoveryUrl": "https://marketplace.example/discovery", "apiKey": "market-secret",
	}).AssertStatus(200)

	resp := auth.PostJSON("/v1/actions/example.echo", map[string]any{
		"connectionName": "marketplace_test",
		"input":          map[string]any{},
	})
	resp.AssertStatus(502)
	if !strings.Contains(resp.Body, "provider_error") || strings.Contains(resp.Body, "spoofed") {
		t.Fatalf("non-2xx success envelope = %s", resp.Body)
	}
}

func TestMarketplaceDisablePreservesDiscoveryURLAndClearsSnapshot(t *testing.T) {
	client := tests.New(t)
	ctx := client.Context()
	ws := client.Create(factories.Workspace)
	_, plain, err := runtime.IssueRuntimeToken(ctx, ws.ID, runtime.IssueRuntimeTokenInput{Name: "agent"})
	if err != nil {
		t.Fatalf("issue runtime token: %v", err)
	}
	auth := client.WithToken(plain)
	adminUser := client.Create(factories.User, func(u *models.User) { u.IsSuperAdmin = true })
	admin := client.ActingAs(&adminUser)
	fake := httpclienttest.New(client).
		Respond("marketplace.example/discovery", httpclienttest.JSON(marketplaceDiscovery())).
		Respond("marketplace.example/validate", httpclienttest.Status(204)).
		PreventStrayRequests()

	configured := admin.PutJSON("/api/marketplace", map[string]any{
		"discoveryUrl": "https://marketplace.example/discovery", "apiKey": "market-secret",
	})
	configured.AssertStatus(200)
	disabled := admin.PutJSON("/api/marketplace", map[string]any{"enabled": false})
	disabled.AssertStatus(200)
	if !strings.Contains(disabled.Body, `"enabled":false`) ||
		!strings.Contains(disabled.Body, `"discoveryUrl":"https://marketplace.example/discovery"`) {
		t.Fatalf("disabled state = %s", disabled.Body)
	}
	state := admin.GetJSON("/api/marketplace")
	state.AssertStatus(200)
	if !strings.Contains(state.Body, `"enabled":false`) ||
		!strings.Contains(state.Body, `"discoveryUrl":"https://marketplace.example/discovery"`) {
		t.Fatalf("persisted state = %s", state.Body)
	}
	apps := auth.GetJSON("/v1/apps")
	apps.AssertStatus(200)
	if strings.Contains(apps.Body, `"alias":"marketplace_test"`) {
		t.Fatalf("disabled marketplace still listed: %s", apps.Body)
	}
	// example is no_auth: with the marketplace disabled the local virtual
	// connection answers instead of a remote call.
	executed := auth.PostJSON("/v1/actions/example.echo", map[string]any{"input": map[string]any{}})
	executed.AssertStatus(200)
	if !strings.Contains(executed.Body, `"echo"`) {
		t.Fatalf("disabled marketplace action = %s, want local echo", executed.Body)
	}
	fake.AssertSentCount(2)
}

// BDD marketplace.feature scenario 6
func TestMarketplaceExecutionPreservesBusinessFailure(t *testing.T) {
	client := tests.New(t)
	ctx := client.Context()
	ws := client.Create(factories.Workspace)
	_, plain, err := runtime.IssueRuntimeToken(ctx, ws.ID, runtime.IssueRuntimeTokenInput{Name: "agent"})
	if err != nil {
		t.Fatalf("issue runtime token: %v", err)
	}
	auth := client.WithToken(plain)
	adminUser := client.Create(factories.User, func(u *models.User) { u.IsSuperAdmin = true })
	admin := client.ActingAs(&adminUser)
	httpclienttest.New(client).
		Respond("marketplace.example/discovery", httpclienttest.JSON(marketplaceDiscovery())).
		Respond("marketplace.example/validate", httpclienttest.Status(204)).
		Respond("marketplace.example/actions/example.echo", httpclienttest.JSON(map[string]any{
			"success":   false,
			"errorCode": "rate_limited",
			"message":   "Slow down",
			"data":      map[string]any{"retryAfterSeconds": 12, "secret": "provider-secret"},
		}).WithStatus(429).WithHeader("Retry-After", "9")).
		PreventStrayRequests()

	admin.PutJSON("/api/marketplace", map[string]any{
		"discoveryUrl": "https://marketplace.example/discovery", "apiKey": "market-secret",
	}).AssertStatus(200)

	resp := auth.PostJSON("/v1/actions/example.echo", map[string]any{
		"connectionName": "marketplace_test",
		"input":          map[string]any{},
	})
	resp.AssertStatus(429)
	if resp.Header.Get("Retry-After") != "9" {
		t.Fatalf("Retry-After = %q, want 9", resp.Header.Get("Retry-After"))
	}
	for _, want := range []string{`"errorCode":"rate_limited"`, `"error":"Slow down"`, `"failureKind":"rate_limited"`, `"retryAfterSeconds":12`} {
		if !strings.Contains(resp.Body, want) {
			t.Fatalf("marketplace business failure = %s, want %s", resp.Body, want)
		}
	}
	if strings.Contains(resp.Body, "provider-secret") {
		t.Fatalf("marketplace business failure leaked upstream data: %s", resp.Body)
	}
}

func TestMarketplaceExecuteEnforcesWorkspacePreference(t *testing.T) {
	client := tests.New(t)
	ctx := client.Context()
	ws := client.Create(factories.Workspace)
	adminUser := client.Create(factories.User, func(u *models.User) { u.IsSuperAdmin = true })
	admin := client.ActingAs(&adminUser)
	_, plain, err := runtime.IssueRuntimeToken(ctx, ws.ID, runtime.IssueRuntimeTokenInput{Name: "agent"})
	if err != nil {
		t.Fatalf("issue runtime token: %v", err)
	}
	auth := client.WithToken(plain)
	fake := httpclienttest.New(client).
		Respond("marketplace.example/discovery", httpclienttest.JSON(marketplaceDiscovery())).
		Respond("marketplace.example/validate", httpclienttest.Status(204)).
		Respond("marketplace.example/actions/example.echo", httpclienttest.JSON(map[string]any{"success": true, "data": map[string]any{"value": "remote"}})).
		PreventStrayRequests()

	admin.PutJSON("/api/marketplace", map[string]any{
		"discoveryUrl": "https://marketplace.example/discovery", "apiKey": "market-secret",
	}).AssertStatus(200)
	auth.PatchJSON("/api/provider-preferences/example", map[string]any{"enabled": false}).AssertStatus(200)

	_, err = services.From(client.Context()).Marketplace.Execute(client.Context(), ws.ID, "example.echo", "marketplace_test", map[string]any{"x": 1})
	if err == nil {
		t.Fatal("Execute allowed a Provider the Workspace disabled")
	}
	fake.AssertNotSent(func(req *httpclienttest.Request) bool { return strings.HasSuffix(req.URL, "/actions/example.echo") })
}
