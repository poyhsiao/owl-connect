package feature_test

import (
	"net/url"
	"testing"

	"app/database/factories"
	"app/models"
	"app/services"
	"app/tests"

	"go.laravel.com/db"
	"go.laravel.com/model"
)

func TestMarketplaceProvidersFollowPlatformConfig(t *testing.T) {
	client := tests.New(t)
	client.Seed("database")

	user := client.Create(factories.User)
	if _, err := services.ProvisionPersonalWorkspace(client.Context(), &user); err != nil {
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

func TestWorkspaceProviderPreferenceIsIsolated(t *testing.T) {
	client := tests.New(t)
	client.Seed("database")

	owner := client.Create(factories.User)
	ws, err := services.ProvisionPersonalWorkspace(client.Context(), &owner)
	if err != nil {
		t.Fatalf("provision: %v", err)
	}
	otherOwner := client.Create(factories.User)
	other, err := services.ProvisionPersonalWorkspace(client.Context(), &otherOwner)
	if err != nil {
		t.Fatalf("provision: %v", err)
	}

	browser := client.ActingAs(&owner)
	browser.Post("/console/provider-preferences", url.Values{"service": {"example"}, "enabled": {"false"}}).AssertRedirect("/console/providers")

	if _, ok := services.EnabledProviders(client.Context(), ws.ID)["example"]; ok {
		t.Fatal("disabled provider is still enabled for workspace 甲")
	}
	if _, ok := services.EnabledProviders(client.Context(), other.ID)["example"]; !ok {
		t.Fatal("workspace 乙 was affected by 甲's preference")
	}
}
