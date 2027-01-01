package feature_test

import (
	"strings"
	"testing"

	"app/database/factories"
	"app/models"
	"app/services/runtime"
	"app/tests"

	"go.laravel.com/laraveltest"
	"go.laravel.com/model"
)

func TestRuntimePolicyAndTokenGrantWritesRequireSessionPermission(t *testing.T) {
	client := tests.New(t)
	client.Seed("database")
	user, ws := provisionActor(t, client)
	_, plain, err := runtime.IssueRuntimeToken(client.Context(), ws.ID, runtime.IssueRuntimeTokenInput{Name: "agent"})
	if err != nil {
		t.Fatalf("issue: %v", err)
	}
	client.Create(factories.Connection, func(c *models.Connection) {
		c.WorkspaceID = ws.ID
		c.Provider = "example"
		c.Name = "default"
		c.AuthType = models.AuthNoAuth
		c.Status = models.ConnectionActive
	})

	policyURL := "/workspaces/" + itoa(ws.ID) + "/policy"
	grantsURL := "/workspaces/" + itoa(ws.ID) + "/tokens/" + itoa(tokenID(t, client, plain)) + "/grants"

	// Runtime tokens cannot edit workspace policy or token grants.
	client.WithToken(plain).PostJSON(policyURL, map[string]any{"blockedActions": []string{"example.*"}}).AssertStatus(401)
	client.WithToken(plain).PostJSON(grantsURL, map[string]any{"allowedActions": []string{"*"}}).AssertStatus(401)

	// Session permission can write policy; invalid rules are rejected.
	client.ActingAs(user).PostJSON(policyURL, map[string]any{"blockedActions": []string{"bad rule"}}).AssertStatus(422)
	client.ActingAs(user).PostJSON(policyURL, map[string]any{"blockedActions": []string{"example.*"}}).AssertStatus(200)
	client.ActingAs(user).PostJSON(policyURL, map[string]any{
		"blockedActions": []string{"example.*"},
		"allowedActions": []string{"googledrive.files.*", "googledrive.files.get"},
	}).AssertStatus(200)

	read := client.WithToken(plain).GetJSON("/api/runtime-policy")
	read.AssertStatus(200)
	if !strings.Contains(read.Body, "example.*") {
		t.Fatalf("runtime-policy = %s, want blockedActions", read.Body)
	}

	// Policy denial before any execution.
	client.WithToken(plain).PostJSON("/v1/actions/example.echo", map[string]any{"input": map[string]any{}}).AssertStatus(403)

	// Grants can be updated by session, restoring access for this token.
	client.ActingAs(user).PostJSON(policyURL, map[string]any{"blockedActions": []string{}}).AssertStatus(200)
	client.ActingAs(user).PostJSON(grantsURL, map[string]any{"allowedActions": []string{"example.*"}}).AssertStatus(200)
	client.WithToken(plain).PostJSON("/v1/actions/example.echo", map[string]any{"input": map[string]any{"ok": true}}).AssertStatus(200)

	// Token-level blockedActions can be edited and denies even an allowed action.
	client.ActingAs(user).PostJSON(grantsURL, map[string]any{
		"allowedActions": []string{"example.*"}, "blockedActions": []string{"example.echo"},
	}).AssertStatus(200)
	client.WithToken(plain).PostJSON("/v1/actions/example.echo", map[string]any{"input": map[string]any{}}).AssertStatus(403)
}

func tokenID(t *testing.T, client *laraveltest.Client, plain string) int64 {
	t.Helper()
	row, err := model.Query[models.RuntimeToken]().WhereEq("token_hash", runtime.HashRuntimeToken(plain)).First(client.Context())
	if err != nil {
		t.Fatalf("find token: %v", err)
	}
	return row.ID
}

// BDD runtime-access.feature scenario 11.
func TestRuntimePolicyUpdateReturnsCamelCaseRuleLists(t *testing.T) {
	client := tests.New(t)
	client.Seed("database")
	user, ws := provisionActor(t, client)

	resp := client.ActingAs(user).PostJSON("/workspaces/"+itoa(ws.ID)+"/policy", map[string]any{
		"allowedActions":     []string{"example.*"},
		"blockedActions":     []string{"example.echo"},
		"allowedProxies":     []string{"example"},
		"blockedProxies":     []string{},
		"allowedTriggers":    []string{},
		"blockedTriggers":    []string{},
		"allowedConnections": []string{"default"},
		"blockedConnections": []string{},
	}).AssertStatus(200)

	for _, want := range []string{
		`"allowedActions":["example.*"]`,
		`"blockedActions":["example.echo"]`,
		`"allowedProxies":["example"]`,
		`"allowedConnections":["default"]`,
	} {
		if !strings.Contains(resp.Body, want) {
			t.Fatalf("policy response = %s, want %s", resp.Body, want)
		}
	}
}

// BDD runtime-access.feature scenario 13.
func TestTokenGrantsUpdateReturnsBlockedActions(t *testing.T) {
	client := tests.New(t)
	client.Seed("database")
	user, ws := provisionActor(t, client)
	token, _, err := runtime.IssueRuntimeToken(client.Context(), ws.ID, runtime.IssueRuntimeTokenInput{Name: "agent"})
	if err != nil {
		t.Fatalf("issue: %v", err)
	}

	resp := client.ActingAs(user).PostJSON("/workspaces/"+itoa(ws.ID)+"/tokens/"+itoa(token.ID)+"/grants", map[string]any{
		"allowedActions":     []string{"example.*"},
		"blockedActions":     []string{"example.echo"},
		"allowedProxies":     []string{"example"},
		"allowedTriggers":    []string{"example.event"},
		"allowedConnections": []string{"default"},
	}).AssertStatus(200)

	for _, want := range []string{
		`"allowedActions":["example.*"]`,
		`"blockedActions":["example.echo"]`,
		`"allowedProxies":["example"]`,
		`"allowedTriggers":["example.event"]`,
		`"allowedConnections":["default"]`,
	} {
		if !strings.Contains(resp.Body, want) {
			t.Fatalf("grants response = %s, want %s", resp.Body, want)
		}
	}
}

// BDD runtime-access.feature scenario 12.
func TestRuntimeTokenCreateValidatesPolicyRulesAndStoresScopes(t *testing.T) {
	client := tests.New(t)
	client.Seed("database")
	user, ws := provisionActor(t, client)
	browser := client.ActingAs(user)
	url := "/workspaces/" + itoa(ws.ID) + "/tokens"

	browser.PostJSON(url, map[string]any{
		"name":            "bad",
		"allowed_actions": []string{"bad rule"},
	}).AssertStatus(422)
	rows, err := model.Query[models.RuntimeToken]().Scope(models.TokenForWorkspace(ws.ID)).Get(client.Context())
	if err != nil {
		t.Fatalf("list tokens: %v", err)
	}
	if len(rows) != 0 {
		t.Fatalf("tokens = %d rows, want none after invalid policy rules", len(rows))
	}

	browser.PostJSON(url, map[string]any{
		"name":                "scoped",
		"allowed_actions":     []string{"example.*"},
		"blocked_actions":     []string{"example.echo"},
		"allowed_proxies":     []string{"example"},
		"allowed_triggers":    []string{"example.event"},
		"allowed_connections": []string{"default"},
	}).AssertOK().AssertInertia("workspaces/Tokens")

	rows, err = model.Query[models.RuntimeToken]().Scope(models.TokenForWorkspace(ws.ID)).Get(client.Context())
	if err != nil {
		t.Fatalf("list tokens: %v", err)
	}
	if len(rows) != 1 {
		t.Fatalf("tokens = %d rows, want 1", len(rows))
	}
	row := rows[0]
	if row.Name != "scoped" || len(row.AllowedActions.V) != 1 || row.AllowedActions.V[0] != "example.*" ||
		len(row.BlockedActions.V) != 1 || row.BlockedActions.V[0] != "example.echo" ||
		len(row.AllowedProxies.V) != 1 || row.AllowedProxies.V[0] != "example" ||
		len(row.AllowedTriggers.V) != 1 || row.AllowedTriggers.V[0] != "example.event" ||
		len(row.AllowedConnections.V) != 1 || row.AllowedConnections.V[0] != "default" {
		t.Fatalf("stored token = %+v, want all grant lists persisted", row)
	}
}

// BDD runtime-access.feature scenario 14.
func TestConsoleAccessAndTokenPagesExposePolicyEditorContext(t *testing.T) {
	client := tests.New(t)
	client.Seed("database")
	user, ws := provisionActor(t, client)
	_, otherWS := provisionActor(t, client)
	t.Setenv(runtime.EnvRuntimeBlockedActions, "secret.action")

	client.Create(factories.Connection, func(c *models.Connection) {
		c.WorkspaceID = ws.ID
		c.Provider = "example"
		c.Name = "policy-conn"
		c.AuthType = models.AuthNoAuth
		c.Status = models.ConnectionActive
	})
	client.Create(factories.Connection, func(c *models.Connection) {
		c.WorkspaceID = otherWS.ID
		c.Provider = "example"
		c.Name = "other-conn"
		c.AuthType = models.AuthNoAuth
		c.Status = models.ConnectionActive
	})
	policy, err := runtime.UpdateWorkspacePolicy(client.Context(), ws.ID, runtime.PolicyInput{
		AllowedConnections: []string{"policy-conn"},
	})
	if err != nil {
		t.Fatalf("policy: %v", err)
	}
	_ = policy
	token, _, err := runtime.IssueRuntimeToken(client.Context(), ws.ID, runtime.IssueRuntimeTokenInput{Name: "scoped"})
	if err != nil {
		t.Fatalf("issue: %v", err)
	}
	if _, err := runtime.UpdateTokenGrants(client.Context(), ws.ID, token.ID, runtime.TokenGrantInput{
		AllowedActions:     []string{"example.*"},
		BlockedActions:     []string{"example.echo"},
		AllowedProxies:     []string{"example"},
		AllowedConnections: []string{"policy-conn"},
	}); err != nil {
		t.Fatalf("grants: %v", err)
	}

	page := client.ActingAs(user).Get("/console/access").AssertOK().AssertInertia("console/Console")
	page.AssertProp("data.deploymentPolicy.blockedActions.0", "secret.action")
	page.AssertProp("data.runtimePolicy.allowedConnections.0", "policy-conn")
	page.AssertProp("data.runtimeTokens.0.blockedActions.0", "example.echo")
	page.AssertProp("data.runtimeTokens.0.allowedActions.0", "example.*")
	for _, want := range []string{"policy-conn", "example.echo", `"displayName"`} {
		if !strings.Contains(page.Body, want) {
			t.Fatalf("access page missing %q", want)
		}
	}
	if strings.Contains(page.Body, "other-conn") {
		t.Fatal("access page leaked another workspace's connection")
	}

	tokens := client.ActingAs(user).Get("/workspaces/" + itoa(ws.ID) + "/tokens").AssertOK().AssertInertia("workspaces/Tokens")
	tokens.AssertProp("tokens.0.blockedActions.0", "example.echo")
	tokens.AssertProp("tokens.0.allowedConnections.0", "policy-conn")
	for _, want := range []string{"example.echo", `"displayName"`} {
		if !strings.Contains(tokens.Body, want) {
			t.Fatalf("tokens page missing %q", want)
		}
	}
	if strings.Contains(tokens.Body, "other-conn") {
		t.Fatal("tokens page leaked another workspace's connection")
	}
}
