package feature_test

import (
	"net/url"
	"strings"
	"testing"

	"app/database/factories"
	"app/models"
	"app/services"
	"app/services/workspace"
	"app/tests"

	"go.laravel.com/db"
	"go.laravel.com/model"
)

// BDD marketplace.feature scenario 1: the platform marketplace config decides
// which Providers are listed.
func TestMarketplaceProvidersFollowPlatformConfig(t *testing.T) {
	client := tests.New(t)
	client.Seed("database")

	user := client.Create(factories.User)
	if _, err := workspace.ProvisionPersonalWorkspace(client.Context(), &user); err != nil {
		t.Fatalf("provision: %v", err)
	}

	settings := &models.MarketplaceSetting{Providers: db.NewJSON([]string{"example"})}
	if err := model.Create(client.Context(), settings); err != nil {
		t.Fatalf("marketplace settings: %v", err)
	}

	page := client.ActingAs(&user).Get("/console/providers").AssertOK().AssertInertia("console/Console")
	page.AssertProp("data.providers.0.service", "example")

	if err := model.Update(client.Context(), settings, db.Values{"providers": db.NewJSON([]string{})}); err != nil {
		t.Fatalf("disable providers: %v", err)
	}
	page = client.ActingAs(&user).Get("/console/providers").AssertOK().AssertInertia("console/Console")
	page.AssertPropMissing("data.providers.0")
}

// BDD credential-security.feature scenario 3: the Marketplace API key is
// ciphertext at rest and round-trips.
func TestMarketplaceAPIKeyIsCiphertextAtRest(t *testing.T) {
	client := tests.New(t)
	secret := "marketplace-api-key-value"
	settings := &models.MarketplaceSetting{}
	settings.SetAPIKey(secret)
	if err := model.Create(client.Context(), settings); err != nil {
		t.Fatalf("marketplace settings: %v", err)
	}

	raw, err := db.From(client.Context()).SelectOne[string](client.Context(), "SELECT api_key FROM marketplace_config WHERE id = ?", settings.ID)
	if err != nil {
		t.Fatalf("raw select: %v", err)
	}
	if raw == "" {
		t.Fatal("marketplace_config.api_key is empty")
	}
	if strings.Contains(raw, secret) {
		t.Fatal("plaintext API key found in marketplace_config.api_key")
	}

	reloaded, err := model.Find[models.MarketplaceSetting](client.Context(), settings.ID)
	if err != nil {
		t.Fatalf("reload: %v", err)
	}
	if reloaded.APIKeyValue() != secret {
		t.Fatal("marketplace API key does not round-trip")
	}
}

// BDD marketplace.feature scenarios 2-3: a Workspace preference disables a
// Provider for that Workspace only and belongs to it.
func TestWorkspaceProviderPreferenceIsIsolated(t *testing.T) {
	client := tests.New(t)
	client.Seed("database")

	owner := client.Create(factories.User)
	ws, err := workspace.ProvisionPersonalWorkspace(client.Context(), &owner)
	if err != nil {
		t.Fatalf("provision: %v", err)
	}
	otherOwner := client.Create(factories.User)
	other, err := workspace.ProvisionPersonalWorkspace(client.Context(), &otherOwner)
	if err != nil {
		t.Fatalf("provision: %v", err)
	}

	browser := client.ActingAs(&owner)
	browser.Post("/console/provider-preferences", url.Values{"service": {"example"}, "enabled": {"false"}}).AssertRedirect("/console/providers")

	if _, ok := services.From(client.Context()).Catalog.EnabledProviders(client.Context(), ws.ID)["example"]; ok {
		t.Fatal("disabled provider is still enabled for workspace 甲")
	}
	if _, ok := services.From(client.Context()).Catalog.EnabledProviders(client.Context(), other.ID)["example"]; !ok {
		t.Fatal("workspace 乙 was affected by 甲's preference")
	}
}
