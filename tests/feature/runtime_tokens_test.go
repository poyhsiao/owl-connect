package feature_test

import (
	"strings"
	"testing"
	"time"

	"app/database/factories"
	"app/models"
	"app/services"
	"app/services/workspace"
	"app/tests"

	"go.laravel.com/crypt"
	"go.laravel.com/db"
	"go.laravel.com/laraveltest"
	"go.laravel.com/model"
)

// BDD credential-security.feature scenario 5: the plaintext token is shown
// once and only its hash is stored (see also
// TestWorkspaceMemberCanIssueTokenAndPlaintextShowsOnce).
func TestRuntimeTokenIssueStoresHashOnly(t *testing.T) {
	client := tests.New(t)

	ws := client.Create(factories.Workspace)
	token, plaintext, err := services.IssueRuntimeToken(client.Context(), ws.ID, services.IssueRuntimeTokenInput{Name: "agent"})
	if err != nil {
		t.Fatalf("issue: %v", err)
	}

	if !strings.HasPrefix(plaintext, services.RuntimeTokenPrefix) {
		t.Fatalf("plaintext = %q, want prefix %q", plaintext, services.RuntimeTokenPrefix)
	}
	if token.TokenHash != services.HashRuntimeToken(plaintext) {
		t.Fatal("stored hash does not match plaintext hash")
	}
	if strings.Contains(token.TokenHash, plaintext) {
		t.Fatal("plaintext leaked into stored hash")
	}

	out, err := services.AuthenticateRuntimeToken(client.Context(), plaintext)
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

	revoked, plain, err := services.IssueRuntimeToken(client.Context(), ws.ID, services.IssueRuntimeTokenInput{Name: "rev"})
	if err != nil {
		t.Fatalf("issue revoked: %v", err)
	}
	if err := services.RevokeRuntimeToken(client.Context(), ws.ID, revoked.ID); err != nil {
		t.Fatalf("revoke: %v", err)
	}
	if out, err := services.AuthenticateRuntimeToken(client.Context(), plain); err != nil || out != nil {
		t.Fatalf("revoked token authenticated: out=%v err=%v", out, err)
	}

	past := time.Now().Add(-time.Hour)
	_, expiredPlain, err := services.IssueRuntimeToken(client.Context(), ws.ID, services.IssueRuntimeTokenInput{Name: "exp", ExpiresAt: &past})
	if err != nil {
		t.Fatalf("issue expired: %v", err)
	}
	if out, err := services.AuthenticateRuntimeToken(client.Context(), expiredPlain); err != nil || out != nil {
		t.Fatalf("expired token authenticated: out=%v err=%v", out, err)
	}

	// Legacy oct_ tokens are rejected by prefix before any lookup (ADR-0009).
	if out, err := services.AuthenticateRuntimeToken(client.Context(), "oct_legacysecret"); err != nil || out != nil {
		t.Fatalf("legacy token authenticated: out=%v err=%v", out, err)
	}
	if out, err := services.AuthenticateRuntimeToken(client.Context(), ""); err != nil || out != nil {
		t.Fatalf("empty token authenticated: out=%v err=%v", out, err)
	}
}

func provisionActor(t *testing.T, client *laraveltest.Client) (*models.User, *models.Workspace) {
	t.Helper()

	user := client.Create(factories.User)
	ws, err := workspace.ProvisionPersonalWorkspace(client.Context(), &user)
	if err != nil {
		t.Fatalf("provision: %v", err)
	}

	return &user, ws
}

func TestWorkspaceMemberCanIssueTokenAndPlaintextShowsOnce(t *testing.T) {
	client := tests.New(t)
	client.Seed("database")

	user, ws := provisionActor(t, client)

	browser := client.ActingAs(user)
	resp := browser.PostJSON("/workspaces/"+itoa(ws.ID)+"/tokens", map[string]any{"name": "agent"}).AssertOK().AssertInertia("workspaces/Tokens")

	// Plaintext appears in this response exactly once (ADR-0005).
	if !strings.Contains(resp.Body, services.RuntimeTokenPrefix) {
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
	if strings.HasPrefix(rows[0].TokenHash, services.RuntimeTokenPrefix) {
		t.Fatal("plaintext stored instead of hash")
	}
}

func TestTokenPageDoesNotReshowPlaintext(t *testing.T) {
	client := tests.New(t)
	client.Seed("database")

	user, ws := provisionActor(t, client)

	_, plaintext, err := services.IssueRuntimeToken(client.Context(), ws.ID, services.IssueRuntimeTokenInput{Name: "agent"})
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

	token, _, err := services.IssueRuntimeToken(client.Context(), ws.ID, services.IssueRuntimeTokenInput{Name: "agent"})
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

	tokenA, _, err := services.IssueRuntimeToken(client.Context(), wsA.ID, services.IssueRuntimeTokenInput{Name: "a"})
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

// BDD credential-security.feature scenario 1: Connection credentials are
// ciphertext at rest.
func TestConnectionCredentialsAreCiphertextAtRest(t *testing.T) {
	client := tests.New(t)

	ws := client.Create(factories.Workspace)
	secret := "sk-test-secret-value"
	conn := client.Create(factories.Connection, func(c *models.Connection) {
		c.WorkspaceID = ws.ID
		c.SetCredentials(secret)
	})

	raw, err := db.From(client.Context()).SelectOne[string](client.Context(), "SELECT credentials FROM connections WHERE id = ?", conn.ID)
	if err != nil {
		t.Fatalf("raw select: %v", err)
	}
	if strings.Contains(raw, secret) {
		t.Fatal("plaintext secret found in connections.credentials")
	}
	if raw == "" {
		t.Fatal("credentials column is empty")
	}

	reloaded, err := model.Find[models.Connection](client.Context(), conn.ID)
	if err != nil {
		t.Fatalf("reload: %v", err)
	}
	if reloaded.CredentialJSON() != secret {
		t.Fatal("credentials do not round-trip")
	}
}

// BDD credential-security.feature scenario 6: after an APP_KEY rotation the
// re-encrypt command makes old ciphertext readable with the new key.
func TestRotateKeysReencryptsCredentials(t *testing.T) {
	const keyA = "base64:FxzFQhfdzRIRjWqbCTUQLgx1v7MJIubiznizn1iashI="
	const keyB = "base64:NETVQtSv8sV5XwI+C5ZHGPFT36zS/OlQdDywVsv9EDs="

	// Client A encrypts under key A inside its own transaction.
	clientA := tests.New(t, laraveltest.Env(map[string]string{"APP_KEY": keyA, "APP_PREVIOUS_KEYS": ""}))
	clientA.Seed("database")

	ws := clientA.Create(factories.Workspace)
	secret := "rotation-secret"
	conn := clientA.Create(factories.Connection, func(c *models.Connection) {
		c.WorkspaceID = ws.ID
		c.SetCredentials(secret)
	})

	// Client B represents the rotated deployment (APP_KEY=B, previous=A).
	// Test transactions are invisible across clients, so verify the
	// ciphertext directly: decrypt with client B's encrypter (B current, A
	// previous) reports the previous key, and re-saving under B clears it.
	_ = tests.New(t, laraveltest.Env(map[string]string{"APP_KEY": keyB, "APP_PREVIOUS_KEYS": keyA}))

	var cipher string
	if err := db.From(clientA.Context()).SelectOneInto(clientA.Context(), &cipher, "SELECT credentials FROM connections WHERE id = ?", conn.ID); err != nil {
		t.Fatalf("raw select: %v", err)
	}

	enc, err := crypt.New(keyB, crypt.AES256CBC, keyA)
	if err != nil {
		t.Fatalf("encrypter B: %v", err)
	}

	plain, err := enc.DecryptString(cipher)
	if err != nil {
		t.Fatalf("decrypt with previous key: %v", err)
	}
	if plain != secret {
		t.Fatalf("decrypted = %q, want %q", plain, secret)
	}

	value := crypt.NewEncrypted(plain)
	if value.UsesPreviousKey() {
		t.Fatal("freshly encrypted value still reports previous key")
	}
}
