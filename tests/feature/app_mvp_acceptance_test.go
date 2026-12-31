package feature_test

import (
	"net/url"
	"strings"
	"testing"

	"app/database/factories"
	"app/models"
	"app/services/runtime"
	"app/services/workspace"
	"app/tests"

	"go.laravel.com/model"
)

// BDD mvp-acceptance.feature scenario 1: the Phase 0 seven-step end-to-end
// definition (ADR-0007), from registration to a successful Runtime API call
// plus cross-Workspace isolation.
func TestPhaseZeroAcceptanceEndToEnd(t *testing.T) {
	client := tests.New(t)
	client.Seed("database")
	ctx := client.Context()
	const email = "mvp@example.com"

	// 1. Registration leaves the account pending and signed out.
	client.Post("/register", url.Values{
		"name": {"MVP User"}, "email": {email},
		"password": {"mvp-password-1"}, "password_confirmation": {"mvp-password-1"},
	}).AssertRedirectToRoute("login").AssertGuest()
	user, err := model.Query[models.User]().WhereEq("email", email).First(ctx)
	if err != nil {
		t.Fatalf("registered user: %v", err)
	}
	if user.Status != models.UserStatusPending {
		t.Fatalf("status = %q, want pending", user.Status)
	}

	// 2. SuperAdmin approval activates the user and provisions a personal
	// Workspace with an Owner membership.
	admin := client.Create(factories.User, func(u *models.User) { u.IsSuperAdmin = true })
	client.ActingAs(&admin).From("/admin/approvals").
		Post("/admin/approvals/"+itoa(user.ID)+"/decide", url.Values{"decision": {"approve"}}).
		AssertRedirectBack()

	user, err = model.Find[models.User](ctx, user.ID)
	if err != nil {
		t.Fatalf("reload user: %v", err)
	}
	if user.Status != models.UserStatusActive {
		t.Fatalf("status = %q, want active", user.Status)
	}
	ws, err := model.Query[models.Workspace]().WhereEq("slug", slugOf(user.Name)).First(ctx)
	if err != nil {
		t.Fatalf("personal workspace: %v", err)
	}

	// 3. The template role assignment grants the permissions the workspace
	// needs (the Owner template grants everything seeded).
	access, ok, err := workspace.LoadAccess(ctx, &user, ws.ID)
	if err != nil || !ok {
		t.Fatalf("access ok=%v err=%v", ok, err)
	}
	for _, permission := range []string{
		models.PermissionConnectionsWrite, models.PermissionOAuthAppsWrite, models.PermissionTokensManage,
	} {
		if !access.HasPermission(permission) {
			t.Fatalf("Owner template is missing %s", permission)
		}
	}

	// 4. The Workspace brings its own OAuth App.
	oauthApp := &models.OAuthApp{WorkspaceID: ws.ID, Provider: "example", Name: "own"}
	oauthApp.SetSecret("oauth-secret")
	if err := model.Create(ctx, oauthApp); err != nil {
		t.Fatalf("oauth app: %v", err)
	}

	// 5. Create an api_key Connection.
	client.Create(factories.Connection, func(c *models.Connection) {
		c.WorkspaceID = ws.ID
		c.Provider = "abuseipdb"
		c.Name = "default"
		c.AuthType = models.AuthAPIKey
		c.SetCredentials(`{"apiKey":"example-key"}`)
	})

	// 6. Issue a Runtime Token: plaintext once, hash only.
	token, plain, err := runtime.IssueRuntimeToken(ctx, ws.ID, runtime.IssueRuntimeTokenInput{Name: "agent"})
	if err != nil {
		t.Fatalf("issue token: %v", err)
	}
	if token.TokenHash != runtime.HashRuntimeToken(plain) || strings.Contains(token.TokenHash, plain) {
		t.Fatal("token hash does not match the plaintext or leaks it")
	}

	// 7. Call an implemented executor action with that token.
	resp := client.WithToken(plain).PostJSON("/v1/actions/example.echo", map[string]any{
		"input": map[string]any{"hello": "world"},
	})
	resp.AssertStatus(200)
	if !strings.Contains(resp.Body, "world") {
		t.Fatalf("body = %s, want the echo result", resp.Body)
	}
	runs, err := model.Query[models.Run]().WhereEq("workspace_id", ws.ID).Get(ctx)
	if err != nil {
		t.Fatalf("runs: %v", err)
	}
	if len(runs) != 1 || runs[0].Status != models.RunSuccess {
		t.Fatalf("runs = %+v, want one successful run", runs)
	}

	// Cross-Workspace isolation: another Workspace's token cannot use this
	// Workspace's Connection, and a SuperAdmin without membership gets no
	// Workspace access.
	other := client.Create(factories.Workspace)
	_, otherPlain, err := runtime.IssueRuntimeToken(ctx, other.ID, runtime.IssueRuntimeTokenInput{Name: "other"})
	if err != nil {
		t.Fatalf("issue other token: %v", err)
	}
	foreign := client.WithToken(otherPlain).PostJSON("/v1/actions/abuseipdb.check_ip", map[string]any{
		"connection": "default",
		"input":      map[string]any{"hello": "world"},
	})
	foreign.AssertStatus(404)
	if !strings.Contains(foreign.Body, "connection_not_found") {
		t.Fatalf("body = %s, want connection_not_found", foreign.Body)
	}
	if strings.Contains(foreign.Body, "example-key") {
		t.Fatalf("body = %s, cross-workspace credential leaked", foreign.Body)
	}
	if _, ok, err := workspace.LoadAccess(ctx, &admin, ws.ID); err != nil || ok {
		t.Fatalf("SuperAdmin access ok=%v err=%v, want none", ok, err)
	}
}
