package feature_test

import (
	"strings"
	"testing"

	"go.laravel.com/db"
	"go.laravel.com/laraveltest"
	"go.laravel.com/model"

	"app/database/factories"
	"app/models"
	"app/services"
	"app/tests"
)

// BDD runtime-access.feature scenarios 1, 2, 3 and 5. Scenario 4 (proxy) is
// bound in services/runtime_policy_test.go because the proxy execution path
// does not exist before proxy-files (#21).

func accessConnection(t *testing.T, client *laraveltest.Client, ws models.Workspace, name string) {
	t.Helper()
	client.Create(factories.Connection, func(c *models.Connection) {
		c.WorkspaceID = ws.ID
		c.Provider = "example"
		c.Name = name
		c.AuthType = models.AuthNoAuth
		c.Status = models.ConnectionActive
	})
}

func TestRuntimeAccessTokenCanOnlyUseAllowedConnections(t *testing.T) {
	client := tests.New(t)
	ws := client.Create(factories.Workspace)
	accessConnection(t, client, ws, "allowed")
	accessConnection(t, client, ws, "other")

	_, plain, err := services.IssueRuntimeToken(client.Context(), ws.ID, services.IssueRuntimeTokenInput{
		Name:               "agent",
		AllowedConnections: []string{"allowed"},
	})
	if err != nil {
		t.Fatalf("issue: %v", err)
	}

	allowed := client.WithToken(plain).PostJSON("/v1/actions/example.echo", map[string]any{
		"connection": "allowed",
		"input":      map[string]any{"hello": "world"},
	})
	allowed.AssertStatus(200)

	denied := client.WithToken(plain).PostJSON("/v1/actions/example.echo", map[string]any{
		"connection": "other",
		"input":      map[string]any{"hello": "world"},
	})
	denied.AssertStatus(403)
	if !strings.Contains(denied.Body, "policy_denied") {
		t.Fatalf("body = %s, want policy_denied", denied.Body)
	}
}

func TestRuntimeAccessWorkspacePolicyBlocksTokenGrant(t *testing.T) {
	client := tests.New(t)
	ws := client.Create(factories.Workspace)
	accessConnection(t, client, ws, "default")

	policy := models.RuntimePolicy{
		WorkspaceID:    ws.ID,
		BlockedActions: db.NewJSON([]string{"example.echo"}),
	}
	if err := model.Create(client.Context(), &policy); err != nil {
		t.Fatalf("policy: %v", err)
	}

	_, plain, err := services.IssueRuntimeToken(client.Context(), ws.ID, services.IssueRuntimeTokenInput{
		Name:           "agent",
		AllowedActions: []string{"example.echo"},
	})
	if err != nil {
		t.Fatalf("issue: %v", err)
	}

	resp := client.WithToken(plain).PostJSON("/v1/actions/example.echo", map[string]any{
		"input": map[string]any{"hello": "world"},
	})
	resp.AssertStatus(403)
	if !strings.Contains(resp.Body, "policy_denied") {
		t.Fatalf("body = %s, want policy_denied", resp.Body)
	}

	runs, err := model.Query[models.Run]().WhereEq("workspace_id", ws.ID).Get(client.Context())
	if err != nil {
		t.Fatalf("runs: %v", err)
	}
	for _, run := range runs {
		if run.Status == models.RunSuccess {
			t.Fatalf("runs = %+v, want no successful run", runs)
		}
	}
}

func TestRuntimeAccessRevokedTokenIsRejectedBeforeRun(t *testing.T) {
	client := tests.New(t)
	ws := client.Create(factories.Workspace)
	accessConnection(t, client, ws, "default")

	token, plain, err := services.IssueRuntimeToken(client.Context(), ws.ID, services.IssueRuntimeTokenInput{Name: "agent"})
	if err != nil {
		t.Fatalf("issue: %v", err)
	}
	if err := services.RevokeRuntimeToken(client.Context(), ws.ID, token.ID); err != nil {
		t.Fatalf("revoke: %v", err)
	}

	client.WithToken(plain).PostJSON("/v1/actions/example.echo", map[string]any{
		"input": map[string]any{"hello": "world"},
	}).AssertStatus(401)

	runs, err := model.Query[models.Run]().WhereEq("workspace_id", ws.ID).Get(client.Context())
	if err != nil {
		t.Fatalf("runs: %v", err)
	}
	if len(runs) != 0 {
		t.Fatalf("runs = %+v, want none for a revoked token", runs)
	}
}

func TestRuntimeAccessPageListsPolicyAndTokenScopes(t *testing.T) {
	client := tests.New(t)
	client.Seed("database")

	user, ws := provisionActor(t, client)
	_, otherWS := provisionActor(t, client)

	policy := models.RuntimePolicy{
		WorkspaceID:    ws.ID,
		BlockedActions: db.NewJSON([]string{"secret.echo"}),
	}
	if err := model.Create(client.Context(), &policy); err != nil {
		t.Fatalf("policy: %v", err)
	}
	if _, _, err := services.IssueRuntimeToken(client.Context(), ws.ID, services.IssueRuntimeTokenInput{
		Name:               "scoped-agent",
		AllowedConnections: []string{"conn-a"},
		AllowedProxies:     []string{"github"},
	}); err != nil {
		t.Fatalf("issue: %v", err)
	}

	otherPolicy := models.RuntimePolicy{
		WorkspaceID:    otherWS.ID,
		BlockedActions: db.NewJSON([]string{"other.secret"}),
	}
	if err := model.Create(client.Context(), &otherPolicy); err != nil {
		t.Fatalf("other policy: %v", err)
	}
	if _, _, err := services.IssueRuntimeToken(client.Context(), otherWS.ID, services.IssueRuntimeTokenInput{Name: "other-agent"}); err != nil {
		t.Fatalf("other issue: %v", err)
	}

	resp := client.ActingAs(user).Get("/console/access").AssertOK().AssertInertia("console/Console")
	for _, want := range []string{"scoped-agent", "conn-a", "github", "secret.echo"} {
		if !strings.Contains(resp.Body, want) {
			t.Fatalf("access page missing %q", want)
		}
	}
	for _, leak := range []string{"other-agent", "other.secret"} {
		if strings.Contains(resp.Body, leak) {
			t.Fatalf("access page leaked %q from another workspace", leak)
		}
	}
}
