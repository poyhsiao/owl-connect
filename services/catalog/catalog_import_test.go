package catalog_test

import (
	"slices"
	"testing"

	"app/models"
	"app/services/catalog"
	"app/services/contract"
)

func TestImportedCatalogCarriesOAuth2Definitions(t *testing.T) {
	providers, err := catalog.ImportedCatalogProviders()
	if err != nil {
		t.Fatalf("ImportedCatalogProviders() error = %v", err)
	}

	byService := make(map[string]*contract.Provider, len(providers))
	oauth2Count := 0
	for _, provider := range providers {
		byService[provider.Service] = provider
		if !slices.Contains(provider.AuthTypes, models.AuthOAuth2) {
			if provider.OAuth2 != nil {
				t.Errorf("%s declares an oauth2 definition without the oauth2 auth type", provider.Service)
			}
			continue
		}
		oauth2Count++
		if provider.OAuth2 == nil {
			t.Errorf("%s is missing its oauth2 auth definition", provider.Service)
			continue
		}
		if provider.OAuth2.AuthorizationURL == "" || provider.OAuth2.TokenURL == "" {
			t.Errorf("%s oauth2 definition lacks an endpoint: %+v", provider.Service, *provider.OAuth2)
		}
		if provider.OAuth2.Scopes == nil {
			t.Errorf("%s oauth2 definition lost its scopes list", provider.Service)
		}
		switch provider.OAuth2.TokenEndpointAuthMethod {
		case "client_secret_basic", "client_secret_post", "none":
		default:
			t.Errorf("%s tokenEndpointAuthMethod = %q", provider.Service, provider.OAuth2.TokenEndpointAuthMethod)
		}
	}
	if oauth2Count != 117 {
		t.Errorf("oauth2 provider count = %d, want 117", oauth2Count)
	}

	zoom := byService["zoom"].OAuth2
	if zoom.AuthorizationURL != "https://zoom.us/oauth/authorize" ||
		zoom.TokenURL != "https://zoom.us/oauth/token" ||
		zoom.RefreshTokenURL != "https://zoom.us/oauth/token" ||
		zoom.TokenEndpointAuthMethod != "client_secret_basic" {
		t.Errorf("zoom oauth2 endpoints = %+v", zoom)
	}
	if !slices.Equal(zoom.OptionalScopes, []string{"cloud_recording:read:recording", "cloud_recording:read:recording:admin"}) {
		t.Errorf("zoom optionalScopes = %v", zoom.OptionalScopes)
	}

	github := byService["github"].OAuth2
	if len(github.AuthorizationOptions) != 5 {
		t.Fatalf("github authorizationOptions count = %d, want 5", len(github.AuthorizationOptions))
	}
	if !github.AuthorizationOptions[0].Required || github.AuthorizationOptions[0].ID != "read:user" {
		t.Errorf("github first authorization option = %+v", github.AuthorizationOptions[0])
	}
	if workflow := github.AuthorizationOptions[3]; workflow.ID != "workflow" || !slices.Equal(workflow.Requires, []string{"repo"}) {
		t.Errorf("github workflow option = %+v", workflow)
	}

	tiktok := byService["tiktok_business"].OAuth2
	if tiktok.TokenRequestFormat != "json" {
		t.Errorf("tiktok tokenRequestFormat = %q", tiktok.TokenRequestFormat)
	}
	if tiktok.TokenResponseEnvelope == nil || tiktok.TokenResponseEnvelope.DataField != "data" ||
		tiktok.TokenResponseEnvelope.SuccessCode == nil || *tiktok.TokenResponseEnvelope.SuccessCode != 0 {
		t.Errorf("tiktok tokenResponseEnvelope = %+v", tiktok.TokenResponseEnvelope)
	}
	if tiktok.AuthorizationRequestFields == nil || tiktok.AuthorizationRequestFields.ResponseType == nil || !tiktok.AuthorizationRequestFields.ResponseType.Disabled {
		t.Errorf("tiktok authorizationRequestFields = %+v", tiktok.AuthorizationRequestFields)
	}
	if name, ok := tiktok.AuthorizationRequestFields.ClientID.Resolve("client_id"); !ok || name != "app_id" {
		t.Errorf("tiktok client id parameter = %q, %v; want app_id", name, ok)
	}
	if tiktok.TokenRequestFields == nil || tiktok.TokenRequestFields.AuthorizationCode == nil ||
		tiktok.TokenRequestFields.AuthorizationCode.GrantType == nil || !tiktok.TokenRequestFields.AuthorizationCode.GrantType.Disabled {
		t.Errorf("tiktok tokenRequestFields = %+v", tiktok.TokenRequestFields)
	}
	if len(tiktok.ClientConfigFields) != 1 || tiktok.ClientConfigFields[0].Key != "permissionScopeGuide" || tiktok.ClientConfigFields[0].DefaultValue == "" {
		t.Errorf("tiktok clientConfigFields = %+v", tiktok.ClientConfigFields)
	}

	indeed := byService["indeed"].OAuth2
	if indeed.PKCE == nil || indeed.PKCE.Method != "S256" {
		t.Errorf("indeed pkce = %+v", indeed.PKCE)
	}
	if !slices.Equal(indeed.TokenRequestCallbackParameters, []string{"employer"}) {
		t.Errorf("indeed tokenRequestCallbackParameters = %v", indeed.TokenRequestCallbackParameters)
	}
	if indeed.AuthorizationParams["prompt"] != "select_employer" {
		t.Errorf("indeed authorizationParams = %+v", indeed.AuthorizationParams)
	}
	if indeed.ClientSetup == nil || indeed.ClientSetup.DocsURL == "" || len(indeed.ClientSetup.Steps) != 3 {
		t.Errorf("indeed clientSetup = %+v", indeed.ClientSetup)
	}
}

func TestImportedCatalogPreservesSetupAndActionMetadata(t *testing.T) {
	providers, err := catalog.ImportedCatalogProviders()
	if err != nil {
		t.Fatalf("ImportedCatalogProviders() error = %v", err)
	}
	byService := make(map[string]*contract.Provider, len(providers))
	for _, p := range providers {
		byService[p.Service] = p
	}

	trello := byService["trello"]
	if !slices.Equal(trello.Categories, []string{"Productivity"}) || trello.HomepageURL != "https://trello.com" {
		t.Fatalf("trello categories/homepage = %v / %q", trello.Categories, trello.HomepageURL)
	}
	if len(trello.Auth) != 1 || trello.Auth[0].Type != models.AuthCustomCredential || len(trello.Auth[0].Fields) != 2 {
		t.Fatalf("trello auth = %+v", trello.Auth)
	}

	tiktok := byService["tiktok_business"]
	foundDefault := false
	for _, auth := range tiktok.Auth {
		for _, field := range auth.ClientFields {
			if field.Key == "permissionScopeGuide" && field.DefaultValue != "" {
				foundDefault = true
			}
		}
	}
	if !foundDefault {
		t.Fatalf("tiktok_business setup clientFields lost defaultValue: %+v", tiktok.Auth)
	}

	foundPermissions, foundFollowUp, foundAsync := false, false, false
	for _, p := range providers {
		for _, a := range p.Actions {
			if a.ProviderPermissions != nil {
				foundPermissions = true
			}
			if len(a.FollowUpActions) > 0 {
				foundFollowUp = true
			}
			if a.AsyncLifecycle != nil {
				foundAsync = true
			}
		}
	}
	if !foundPermissions || !foundFollowUp || !foundAsync {
		t.Fatalf("providerPermissions = %v, followUpActions = %v, asyncLifecycle = %v; all must be preserved", foundPermissions, foundFollowUp, foundAsync)
	}
}

func TestImportedCatalogCarriesTriggerDefinitionsAndPermissions(t *testing.T) {
	providers, err := catalog.ImportedCatalogProviders()
	if err != nil {
		t.Fatalf("ImportedCatalogProviders() error = %v", err)
	}
	byService := make(map[string]*contract.Provider, len(providers))
	for _, provider := range providers {
		byService[provider.Service] = provider
	}

	slackbot := byService["slackbot"]
	if slackbot == nil || len(slackbot.Triggers) != 1 {
		t.Fatalf("slackbot triggers = %+v", slackbot)
	}
	trigger := slackbot.Triggers[0]
	if trigger.ID != "slackbot.on_event" || trigger.Key != "slackbot.on_event" || trigger.Type != "integration" {
		t.Fatalf("slackbot trigger = %+v", trigger)
	}
	if trigger.Provider != "slackbot" || trigger.DefinitionVersion != 2 || trigger.DisplayName == "" {
		t.Fatalf("slackbot trigger metadata = %+v", trigger)
	}
	if len(trigger.ConfigInputs) != 3 || trigger.ConfigInputs[0]["handle"] != "sourceId" {
		t.Fatalf("slackbot configInputs = %+v", trigger.ConfigInputs)
	}
	if len(trigger.Outputs) == 0 || trigger.Outputs[0]["handle"] != "event" {
		t.Fatalf("slackbot outputs = %+v", trigger.Outputs)
	}
	if trigger.Endpoint == nil || trigger.Endpoint["successStatus"] != float64(200) {
		t.Fatalf("slackbot endpoint = %+v", trigger.Endpoint)
	}
	if len(slackbot.TriggerPermissions) != 1 {
		t.Fatalf("slackbot triggerPermissions = %+v", slackbot.TriggerPermissions)
	}
	permission := slackbot.TriggerPermissions[0]
	if permission.ID != "slackbot.on_event" || len(permission.ProviderPermissions) != 2 ||
		!slices.Equal(permission.RequiredScopes, permission.ProviderPermissions) || permission.Instructions == "" {
		t.Fatalf("slackbot permission = %+v", permission)
	}

	zoom := byService["zoom"]
	if zoom == nil || len(zoom.TriggerPermissions) != 1 || len(zoom.TriggerPermissions[0].ProviderScopeAlternatives) != 2 {
		t.Fatalf("zoom triggerPermissions = %+v", zoom)
	}

	// Integration triggers without an explicit operations list still expose
	// valid operations derived from their type.
	if !slices.Contains(trigger.Operations, models.TriggerReconcile) || !slices.Contains(trigger.Operations, models.TriggerReceive) {
		t.Fatalf("slackbot operations = %v", trigger.Operations)
	}

	// The polling Slack trigger keeps its own config schema.
	slack := byService["slack"]
	if slack == nil || len(slack.Triggers) != 1 || len(slack.Triggers[0].ConfigInputs) == 0 {
		t.Fatalf("slack triggers = %+v", slack)
	}
	if !slices.Contains(slack.Triggers[0].Operations, models.TriggerRead) {
		t.Fatalf("slack operations = %v", slack.Triggers[0].Operations)
	}
}

func TestDefaultCatalogExposesSevenTriggerSources(t *testing.T) {
	cat := catalog.DefaultCatalog()
	want := []string{
		"feishu_app_bot.on_event",
		"slackbot.on_event",
		"zoom.on_recording_ready",
		"intercom.on_conversation_event",
		"sentry.on_issue_alert",
		"fireflies.on_meeting_ready",
		"jira.on_issue_event",
	}
	for _, id := range want {
		def, provider, ok := cat.Trigger(id)
		if !ok {
			t.Errorf("DefaultCatalog is missing trigger %s", id)
			continue
		}
		if provider.TriggerExecutor == nil || def.Service != provider.Service {
			t.Errorf("trigger %s has no executor (provider %s)", id, provider.Service)
		}
		if !slices.Contains(def.Operations, models.TriggerSource) {
			t.Errorf("trigger %s operations = %v, want source", id, def.Operations)
		}
	}
}

// A trigger without a Go executor is absent from the public catalog
// (ADR-0001): it must not be looked up, listed, or exposed on its provider.
// All 36 upstream triggers now have executors; the invariant that every
// listed trigger resolves to an executor remains.
func TestDefaultCatalogHidesTriggersWithoutExecutor(t *testing.T) {
	cat := catalog.DefaultCatalog()
	published := 0
	for _, trigger := range cat.Triggers() {
		_, provider, ok := cat.Trigger(trigger.ID)
		if !ok || provider.TriggerExecutor == nil {
			t.Errorf("listed trigger %s has no executor", trigger.ID)
		}
		published++
	}
	if published != 37 {
		t.Fatalf("published triggers = %d, want 37 (36 upstream + example.event)", published)
	}
}

// Trigger batch 4 registers the poll triggers for Airtable, Gmail,
// Google Calendar, Google Sheets and Linear.
func TestDefaultCatalogExposesBatchFourTriggers(t *testing.T) {
	cat := catalog.DefaultCatalog()
	for _, id := range []string{
		"airtable.on_record_changed", "gmail.on_message_received",
		"googlecalendar.on_event_changed", "googlesheets.on_row_added",
		"linear.on_issue_changed",
	} {
		def, provider, ok := cat.Trigger(id)
		if !ok || provider.TriggerExecutor == nil {
			t.Errorf("DefaultCatalog is missing trigger %s", id)
			continue
		}
		if !slices.Contains(def.Operations, models.TriggerRead) {
			t.Errorf("trigger %s operations = %v, want read", id, def.Operations)
		}
	}
}

// Trigger batch 2 registers the integration triggers for Stripe, Tally,
// Telegram, Vercel, Shopify and WooCommerce.
func TestDefaultCatalogExposesBatchTwoTriggers(t *testing.T) {
	cat := catalog.DefaultCatalog()
	for _, id := range []string{
		"stripe.on_event", "tally.on_form_response", "telegram.on_update",
		"vercel.on_deployment_event", "shopify.on_shop_event", "woocommerce.on_store_event",
	} {
		if _, provider, ok := cat.Trigger(id); !ok || provider.TriggerExecutor == nil {
			t.Errorf("DefaultCatalog is missing trigger %s", id)
		}
	}
}

// Trigger batch 5 registers the poll trigger googledrive.on_file_change
// alongside the integration triggers from batch 3.
func TestDefaultCatalogExposesBatchThreeTriggers(t *testing.T) {
	cat := catalog.DefaultCatalog()
	for _, id := range []string{
		"asana.on_task_event", "calendly.on_booking_event", "clickup.on_task_event",
		"typeform.on_form_response", "zendesk.on_event",
		"googledrive.changes_detected", "googledrive.watch_changes",
	} {
		if _, provider, ok := cat.Trigger(id); !ok || provider.TriggerExecutor == nil {
			t.Errorf("DefaultCatalog is missing trigger %s", id)
		}
	}
	if drive, ok := cat.Provider("googledrive"); !ok || len(drive.Triggers) != 3 || len(drive.TriggerPermissions) != 3 {
		t.Fatalf("googledrive triggers = %+v permissions = %+v", drive.Triggers, drive.TriggerPermissions)
	}
}

// Trigger batch 5 registers the poll triggers for Notion, OneDrive,
// Outlook, Slack and Google Drive.
func TestDefaultCatalogExposesBatchFiveTriggers(t *testing.T) {
	cat := catalog.DefaultCatalog()
	for _, id := range []string{
		"notion.on_database_page_event", "one_drive.on_item_changed",
		"outlook.on_message_received", "slack.on_message_posted",
		"googledrive.on_file_change",
	} {
		def, provider, ok := cat.Trigger(id)
		if !ok || provider.TriggerExecutor == nil {
			t.Errorf("DefaultCatalog is missing trigger %s", id)
			continue
		}
		if !slices.Contains(def.Operations, models.TriggerRead) {
			t.Errorf("trigger %s operations = %v, want read", id, def.Operations)
		}
	}
}

// Trigger batch 1 registers the integration triggers for GitHub, GitLab,
// PandaDoc, Pipedrive and Resend.
func TestDefaultCatalogExposesBatchOneTriggers(t *testing.T) {
	cat := catalog.DefaultCatalog()
	for _, id := range []string{
		"github.on_repo_event", "github.watch_pull_request", "gitlab.on_project_event",
		"pandadoc.on_document_event", "pipedrive.on_crm_event", "resend.on_email_event",
	} {
		if _, provider, ok := cat.Trigger(id); !ok || provider.TriggerExecutor == nil {
			t.Errorf("DefaultCatalog is missing trigger %s", id)
		}
	}
}
