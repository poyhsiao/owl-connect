package feature_test

import (
	"strings"
	"testing"

	"go.laravel.com/db"
	"go.laravel.com/model"

	"app/database/factories"
	"app/models"
	"app/tests"
)

// BDD credential-security.feature scenario 4: an OAuth App secret is
// ciphertext at rest.
func TestOAuthSecretIsCiphertextAtRest(t *testing.T) {
	client := tests.New(t)
	ws := client.Create(factories.Workspace)

	secret := "oauth-client-secret-value"
	app := models.OAuthApp{WorkspaceID: ws.ID, Provider: "github", Name: "default", ClientID: "client-id"}
	app.SetSecret(secret)
	if err := model.Create(client.Context(), &app); err != nil {
		t.Fatalf("create: %v", err)
	}

	raw, err := db.From(client.Context()).SelectOne[string](client.Context(), "SELECT client_secret FROM oauth_apps WHERE id = ?", app.ID)
	if err != nil {
		t.Fatalf("raw select: %v", err)
	}
	if strings.Contains(raw, secret) {
		t.Fatal("plaintext OAuth secret found in oauth_apps.client_secret")
	}
	if raw == "" {
		t.Fatal("OAuth secret column is empty")
	}

	reloaded, err := model.Find[models.OAuthApp](client.Context(), app.ID)
	if err != nil {
		t.Fatalf("reload: %v", err)
	}
	if reloaded.SecretValue() != secret {
		t.Fatal("OAuth secret does not round-trip")
	}
}
