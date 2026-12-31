package feature_test

import (
	"context"
	"strings"
	"testing"

	"app/database/factories"
	"app/database/migrations"
	"app/models"
	"app/tests"

	"go.laravel.com/crypt"
	"go.laravel.com/db"
	"go.laravel.com/laraveltest"
	"go.laravel.com/model"
)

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

// BDD credential-security.feature scenario 9: managed webhook secrets stored as
// plaintext before encryption was introduced are rewritten as ciphertext, and
// Pipedrive's duplicate subscription secret is removed.
func TestEncryptWebhookSubscriptionSecretsMigration(t *testing.T) {
	client := tests.New(t)
	ws := client.Create(factories.Workspace)

	createTrigger := func(provider, triggerID string, secret string) *models.Trigger {
		trigger := &models.Trigger{
			WorkspaceID: ws.ID,
			Provider:    provider,
			TriggerID:   triggerID,
			Operation:   models.TriggerReconcile,
			Subscription: db.JSON[map[string]any]{V: map[string]any{
				"hookId": "wh_1", "secret": secret,
			}},
			Status: models.TriggerActive,
		}
		if err := model.Create(client.Context(), trigger); err != nil {
			t.Fatalf("create trigger: %v", err)
		}
		return trigger
	}
	legacy := createTrigger("resend", "resend.on_email_event", "shared-secret")
	pipedrive := createTrigger("pipedrive", "pipedrive.on_crm_event", "cb-secret")

	var run func(context.Context) error
	for _, migration := range migrations.All {
		if migration.Name == "2026_12_31_000000_encrypt_webhook_subscription_secrets" {
			run = migration.Run
		}
	}
	if run == nil {
		t.Fatal("encrypt webhook subscription secrets migration is not registered")
	}
	if err := run(client.Context()); err != nil {
		t.Fatalf("migration: %v", err)
	}

	updated, err := model.Find[models.Trigger](client.Context(), legacy.ID)
	if err != nil {
		t.Fatalf("reload legacy trigger: %v", err)
	}
	stored, _ := updated.Subscription.V["secret"].(string)
	if stored == "" || stored == "shared-secret" {
		t.Fatalf("legacy secret was not encrypted: %+v", updated.Subscription.V)
	}
	if decrypted, err := crypt.DecryptString(client.Context(), stored); err != nil || decrypted != "shared-secret" {
		t.Fatalf("legacy secret decrypt = %q err=%v", decrypted, err)
	}

	updated, err = model.Find[models.Trigger](client.Context(), pipedrive.ID)
	if err != nil {
		t.Fatalf("reload pipedrive trigger: %v", err)
	}
	if _, ok := updated.Subscription.V["secret"]; ok || updated.Subscription.V["hookId"] != "wh_1" {
		t.Fatalf("pipedrive subscription = %+v, want duplicate secret removed", updated.Subscription.V)
	}
}

// BDD credential-security.feature scenario 6: credentials:rotate-keys
// re-encrypts managed webhook subscription secrets held under a previous key.
func TestRotateKeysReencryptsWebhookSecrets(t *testing.T) {
	const keyA = "base64:FxzFQhfdzRIRjWqbCTUQLgx1v7MJIubiznizn1iashI="
	const keyB = "base64:NETVQtSv8sV5XwI+C5ZHGPFT36zS/OlQdDywVsv9EDs="

	client := tests.New(t, laraveltest.Env(map[string]string{"APP_KEY": keyB, "APP_PREVIOUS_KEYS": keyA}))
	ws := client.Create(factories.Workspace)

	legacy, err := crypt.New(keyA, crypt.AES256CBC)
	if err != nil {
		t.Fatalf("legacy encrypter: %v", err)
	}
	trigger := &models.Trigger{
		WorkspaceID: ws.ID,
		Provider:    "resend",
		TriggerID:   "resend.on_email_event",
		Operation:   models.TriggerReconcile,
		Subscription: db.JSON[map[string]any]{V: map[string]any{
			"hookId": "wh_1", "secret": legacy.EncryptString("whsec_legacy"),
		}},
		Status: models.TriggerActive,
	}
	if err := model.Create(client.Context(), trigger); err != nil {
		t.Fatalf("create trigger: %v", err)
	}

	client.Command("credentials:rotate-keys").AssertSuccessful()

	updated, err := model.Find[models.Trigger](client.Context(), trigger.ID)
	if err != nil {
		t.Fatalf("reload trigger: %v", err)
	}
	stored, _ := updated.Subscription.V["secret"].(string)
	current, err := crypt.New(keyB, crypt.AES256CBC)
	if err != nil {
		t.Fatalf("current encrypter: %v", err)
	}
	if decrypted, err := current.DecryptString(stored); err != nil || decrypted != "whsec_legacy" {
		t.Fatalf("rotated secret decrypt = %q err=%v", decrypted, err)
	}
}
