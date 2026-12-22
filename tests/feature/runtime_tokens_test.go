package feature_test

import (
	"strings"
	"testing"
	"time"

	"app/database/factories"
	"app/models"
	"app/services/runtime"
	"app/tests"

	"go.laravel.com/model"
)

// BDD credential-security.feature scenario 5: the plaintext token is shown
// once and only its hash is stored (see also
// TestWorkspaceMemberCanIssueTokenAndPlaintextShowsOnce).
func TestRuntimeTokenIssueStoresHashOnly(t *testing.T) {
	client := tests.New(t)

	ws := client.Create(factories.Workspace)
	token, plaintext, err := runtime.IssueRuntimeToken(client.Context(), ws.ID, runtime.IssueRuntimeTokenInput{Name: "agent"})
	if err != nil {
		t.Fatalf("issue: %v", err)
	}

	if !strings.HasPrefix(plaintext, runtime.RuntimeTokenPrefix) {
		t.Fatalf("plaintext = %q, want prefix %q", plaintext, runtime.RuntimeTokenPrefix)
	}
	if token.TokenHash != runtime.HashRuntimeToken(plaintext) {
		t.Fatal("stored hash does not match plaintext hash")
	}
	if strings.Contains(token.TokenHash, plaintext) {
		t.Fatal("plaintext leaked into stored hash")
	}

	out, err := runtime.AuthenticateRuntimeToken(client.Context(), plaintext)
	if err != nil {
		t.Fatalf("authenticate: %v", err)
	}
	if out == nil || out.ID != token.ID || out.WorkspaceID != ws.ID {
		t.Fatalf("authenticated token = %+v, want id %d workspace %d", out, token.ID, ws.ID)
	}
	if out.LastUsedAt == nil {
		t.Fatal("last_used_at was not stamped")
	}
}

// BDD legacy-and-clients.feature scenario 2: legacy oct_ tokens are rejected.
func TestRuntimeTokenRejectsRevokedExpiredAndLegacy(t *testing.T) {
	client := tests.New(t)

	ws := client.Create(factories.Workspace)

	revoked, plain, err := runtime.IssueRuntimeToken(client.Context(), ws.ID, runtime.IssueRuntimeTokenInput{Name: "rev"})
	if err != nil {
		t.Fatalf("issue revoked: %v", err)
	}
	if err := runtime.RevokeRuntimeToken(client.Context(), ws.ID, revoked.ID); err != nil {
		t.Fatalf("revoke: %v", err)
	}
	if out, err := runtime.AuthenticateRuntimeToken(client.Context(), plain); err != nil || out != nil {
		t.Fatalf("revoked token authenticated: out=%v err=%v", out, err)
	}

	past := time.Now().Add(-time.Hour)
	_, expiredPlain, err := runtime.IssueRuntimeToken(client.Context(), ws.ID, runtime.IssueRuntimeTokenInput{Name: "exp", ExpiresAt: &past})
	if err != nil {
		t.Fatalf("issue expired: %v", err)
	}
	if out, err := runtime.AuthenticateRuntimeToken(client.Context(), expiredPlain); err != nil || out != nil {
		t.Fatalf("expired token authenticated: out=%v err=%v", out, err)
	}

	// Legacy oct_ tokens are rejected by prefix before any lookup (ADR-0009).
	if out, err := runtime.AuthenticateRuntimeToken(client.Context(), "oct_legacysecret"); err != nil || out != nil {
		t.Fatalf("legacy token authenticated: out=%v err=%v", out, err)
	}
	if out, err := runtime.AuthenticateRuntimeToken(client.Context(), ""); err != nil || out != nil {
		t.Fatalf("empty token authenticated: out=%v err=%v", out, err)
	}
}

func TestWorkspaceMemberCanIssueTokenAndPlaintextShowsOnce(t *testing.T) {
	client := tests.New(t)
	client.Seed("database")

	user, ws := provisionActor(t, client)

	browser := client.ActingAs(user)
	resp := browser.PostJSON("/workspaces/"+itoa(ws.ID)+"/tokens", map[string]any{"name": "agent"}).AssertOK().AssertInertia("workspaces/Tokens")

	// Plaintext appears in this response exactly once (ADR-0005).
	if !strings.Contains(resp.Body, runtime.RuntimeTokenPrefix) {
		t.Fatal("issue response does not contain the plaintext token prefix")
	}

	// DB holds only the hash: exactly one row, and its hash is not the plaintext.
	rows, err := model.Query[models.RuntimeToken]().Scope(models.TokenForWorkspace(ws.ID)).Get(client.Context())
	if err != nil {
		t.Fatalf("list tokens: %v", err)
	}
	if len(rows) != 1 {
		t.Fatalf("tokens = %d rows, want 1", len(rows))
	}
	if strings.HasPrefix(rows[0].TokenHash, runtime.RuntimeTokenPrefix) {
		t.Fatal("plaintext stored instead of hash")
	}
}

func TestTokenPageDoesNotReshowPlaintext(t *testing.T) {
	client := tests.New(t)
	client.Seed("database")

	user, ws := provisionActor(t, client)

	_, plaintext, err := runtime.IssueRuntimeToken(client.Context(), ws.ID, runtime.IssueRuntimeTokenInput{Name: "agent"})
	if err != nil {
		t.Fatalf("issue: %v", err)
	}

	browser := client.ActingAs(user)
	resp := browser.Get("/workspaces/" + itoa(ws.ID) + "/tokens").AssertOK().AssertInertia("workspaces/Tokens")
	if strings.Contains(resp.Body, plaintext) {
		t.Fatal("plaintext re-shown on the tokens page")
	}
}

func TestRevokeTokenViaConsoleRoute(t *testing.T) {
	client := tests.New(t)
	client.Seed("database")

	user, ws := provisionActor(t, client)

	token, _, err := runtime.IssueRuntimeToken(client.Context(), ws.ID, runtime.IssueRuntimeTokenInput{Name: "agent"})
	if err != nil {
		t.Fatalf("issue: %v", err)
	}

	browser := client.ActingAs(user)
	browser.From("/workspaces/"+itoa(ws.ID)+"/tokens").
		Post("/workspaces/"+itoa(ws.ID)+"/tokens/"+itoa(token.ID)+"/revoke", nil).AssertRedirectBack()

	client.AssertDatabaseHas("runtime_tokens", map[string]any{"id": token.ID})
	reloaded, err := model.Find[models.RuntimeToken](client.Context(), token.ID)
	if err != nil {
		t.Fatalf("reload: %v", err)
	}
	if !reloaded.IsRevoked() {
		t.Fatal("token not revoked after console revoke")
	}
}

func TestTokenRoutesDenyNonMemberAndViewer(t *testing.T) {
	client := tests.New(t)
	client.Seed("database")

	user, ws := provisionActor(t, client)

	// Non-member: permission check denies (403) for a workspace they don't belong to.
	stranger := client.Create(factories.User)
	client.ActingAs(&stranger).Get("/workspaces/" + itoa(ws.ID) + "/tokens").AssertForbidden()

	// Member with a read-only viewer-style role: can list, cannot issue.
	viewer := client.Create(factories.User)
	viewerRole := client.Create(factories.Role, func(r *models.Role) { r.WorkspaceID = ws.ID; r.Name = "Token Reader" })
	perms, err := model.Query[models.Permission]().WhereEq("key", models.PermissionTokensRead).Get(client.Context())
	if err != nil {
		t.Fatalf("perms: %v", err)
	}
	if err := model.AttachTo(client.Context(), &viewerRole, "permissions", perms[0].ID); err != nil {
		t.Fatalf("attach: %v", err)
	}
	if err := model.Create(client.Context(), &models.WorkspaceMember{WorkspaceID: ws.ID, UserID: viewer.ID, RoleID: viewerRole.ID}); err != nil {
		t.Fatalf("member: %v", err)
	}

	browser := client.ActingAs(&viewer)
	browser.Get("/workspaces/" + itoa(ws.ID) + "/tokens").AssertOK().AssertInertia("workspaces/Tokens")
	browser.PostJSON("/workspaces/"+itoa(ws.ID)+"/tokens", map[string]any{"name": "x"}).AssertForbidden()

	_ = user
}

func TestRevokeDeniedAcrossWorkspaces(t *testing.T) {
	client := tests.New(t)
	client.Seed("database")

	_, wsA := provisionActor(t, client)
	userB, wsB := provisionActor(t, client)

	tokenA, _, err := runtime.IssueRuntimeToken(client.Context(), wsA.ID, runtime.IssueRuntimeTokenInput{Name: "a"})
	if err != nil {
		t.Fatalf("issue: %v", err)
	}

	// B is an Owner of B but a non-member of A; revoking A's token via A's
	// route is denied, and via B's route it 404s (existence hiding).
	browser := client.ActingAs(userB)
	browser.Post("/workspaces/"+itoa(wsA.ID)+"/tokens/"+itoa(tokenA.ID)+"/revoke", nil).AssertForbidden()
	browser.Post("/workspaces/"+itoa(wsB.ID)+"/tokens/"+itoa(tokenA.ID)+"/revoke", nil).AssertNotFound()

	reloaded, err := model.Find[models.RuntimeToken](client.Context(), tokenA.ID)
	if err != nil {
		t.Fatalf("reload: %v", err)
	}
	if reloaded.IsRevoked() {
		t.Fatal("cross-workspace revoke succeeded")
	}
}
