package connections

import (
	"encoding/json"
	"testing"

	"go.laravel.com/db"

	"app/models"
	"app/services/contract"
)

func TestEnrichOAuthCredentialCarriesClientConfig(t *testing.T) {
	auth := &contract.OAuth2AuthDefinition{
		TokenURL: "https://example.test/oauth/token",
		ClientConfigFields: []contract.OAuthClientConfigField{
			{Key: "environment", DefaultValue: "production"},
			{Key: "appSecret", Secret: true},
		},
	}
	app := &models.OAuthApp{
		ClientID:    "client-id",
		ExtraFields: db.NewJSON(map[string]string{"environment": "sandbox", "appSecret": "not-copied"}),
	}
	app.SetSecret("client-secret")

	enriched, err := enrichOAuthCredential(`{"accessToken":"access-token"}`, app, auth)
	if err != nil {
		t.Fatalf("enrich: %v", err)
	}
	var payload map[string]any
	if err := json.Unmarshal([]byte(enriched), &payload); err != nil {
		t.Fatalf("decode enriched credential: %v", err)
	}
	if payload["environment"] != "sandbox" || payload["clientId"] != "client-id" || payload["clientSecret"] != "client-secret" {
		t.Fatalf("enriched credential = %v", payload)
	}
	if _, exists := payload["appSecret"]; exists {
		t.Fatalf("secret client config field was copied into the credential: %v", payload)
	}

	app.ExtraFields = db.NewJSON(map[string]string{})
	enriched, err = enrichOAuthCredential(`{"accessToken":"access-token"}`, app, auth)
	if err != nil {
		t.Fatalf("enrich default: %v", err)
	}
	payload = nil
	if err := json.Unmarshal([]byte(enriched), &payload); err != nil {
		t.Fatalf("decode default enriched credential: %v", err)
	}
	if payload["environment"] != "production" {
		t.Fatalf("default environment = %v, want production", payload["environment"])
	}
}
