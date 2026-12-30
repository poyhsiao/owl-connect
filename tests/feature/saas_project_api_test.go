package feature_test

import (
	"encoding/json"
	"strings"
	"testing"

	"app/database/factories"
	"app/models"
	"app/services/runtime"
	"app/tests"

	"go.laravel.com/httpclienttest"
	"go.laravel.com/model"
)

func airtableDiscovery() map[string]any {
	return map[string]any{
		"projectId": "project_1",
		"providerConfigs": []map[string]any{{
			"id":              "config",
			"service":         "airtable",
			"displayName":     "Airtable",
			"callbackUrl":     "https://saas.example/callback",
			"effectiveScopes": []string{},
			"actionIds":       []string{"airtable.create_base", "remote.only"},
			"proxyAvailable":  true,
		}},
	}
}

// BDD saas-hosting.feature scenario 8
func TestSaasProjectManagementAndSourceSelectionAPI(t *testing.T) {
	client := tests.New(t)
	ctx := client.Context()
	_ = ctx
	admin := client.Create(factories.User, func(u *models.User) { u.IsSuperAdmin = true })
	auth := client.ActingAs(&admin)
	fake := httpclienttest.New(client).
		Respond("saas.example/v1/saas/oauth/provider-configs", httpclienttest.JSON(map[string]any{
			"success": true, "data": airtableDiscovery(),
		})).
		PreventStrayRequests()

	initial := auth.GetJSON("/api/oauth/managed-project")
	initial.AssertStatus(200)
	if !strings.Contains(initial.Body, `"configured":false`) || !strings.Contains(initial.Body, `"status":"unconfigured"`) {
		t.Fatalf("initial state = %s", initial.Body)
	}

	invalid := auth.PutJSON("/api/oauth/managed-project", map[string]any{
		"baseUrl": "https://saas.example", "projectApiKey": "project-secret", "enabled": true,
	})
	invalid.AssertStatus(400)
	if !strings.Contains(invalid.Body, "invalid_input") {
		t.Fatalf("invalid configure = %s", invalid.Body)
	}
	fake.AssertNothingSent()

	configured := auth.PutJSON("/api/oauth/managed-project", map[string]any{
		"baseUrl": "https://saas.example/", "projectApiKey": "project-secret",
	})
	configured.AssertStatus(200)
	if !strings.Contains(configured.Body, `"configured":true`) ||
		!strings.Contains(configured.Body, `"projectId":"project_1"`) ||
		!strings.Contains(configured.Body, `"baseUrl":"https://saas.example"`) ||
		!strings.Contains(configured.Body, `"status":"available"`) {
		t.Fatalf("configured state = %s", configured.Body)
	}
	if strings.Contains(configured.Body, "project-secret") {
		t.Fatalf("configured state leaked the project key: %s", configured.Body)
	}
	fake.AssertSent(func(req *httpclienttest.Request) bool {
		return req.Method == "GET" &&
			strings.HasSuffix(req.URL, "/v1/saas/oauth/provider-configs") &&
			req.HasHeader("Authorization", "Bearer project-secret")
	})

	state := auth.GetJSON("/api/oauth/managed-project")
	state.AssertStatus(200)
	if state.Header.Get("Cache-Control") != "no-store" {
		t.Fatalf("cache-control = %q, want no-store", state.Header.Get("Cache-Control"))
	}
	fake.AssertSentCount(2)

	mismatch := auth.PutJSON("/api/oauth/managed-project", map[string]any{
		"baseUrl": "https://other.example", "projectApiKey": "project-secret",
	})
	mismatch.AssertStatus(409)
	if !strings.Contains(mismatch.Body, "oauth_source_mismatch") {
		t.Fatalf("mismatch configure = %s", mismatch.Body)
	}
	fake.AssertSentCount(2)
	project, err := model.Query[models.ManagedProject]().WhereEq("id", 1).First(ctx)
	if err != nil {
		t.Fatalf("read project: %v", err)
	}
	if project.ValuePlain() != "project-secret" || project.BaseURL != "https://saas.example" {
		t.Fatalf("project = %+v, want unchanged", project)
	}

	configs := auth.GetJSON("/api/oauth/managed-project/provider-configs")
	configs.AssertStatus(200)
	var configPayload struct {
		ProjectID       string `json:"projectId"`
		ProviderConfigs []struct {
			ID        string   `json:"id"`
			ActionIDs []string `json:"actionIds"`
		} `json:"providerConfigs"`
	}
	if err := json.Unmarshal([]byte(configs.Body), &configPayload); err != nil {
		t.Fatalf("decode configs: %v", err)
	}
	if configPayload.ProjectID != "project_1" || len(configPayload.ProviderConfigs) != 1 ||
		len(configPayload.ProviderConfigs[0].ActionIDs) != 1 ||
		configPayload.ProviderConfigs[0].ActionIDs[0] != "airtable.create_base" {
		t.Fatalf("provider configs = %s", configs.Body)
	}

	source := auth.GetJSON("/api/oauth/sources/airtable")
	source.AssertStatus(200)
	if !strings.Contains(source.Body, `"mode":"local"`) {
		t.Fatalf("default source = %s", source.Body)
	}
	selected := auth.PutJSON("/api/oauth/sources/airtable", map[string]any{
		"mode": "saas", "providerConfigId": "config",
	})
	selected.AssertStatus(200)
	if !strings.Contains(selected.Body, `"mode":"saas"`) ||
		!strings.Contains(selected.Body, `"projectId":"project_1"`) ||
		!strings.Contains(selected.Body, `"providerConfigId":"config"`) {
		t.Fatalf("selected source = %s", selected.Body)
	}
	workspace := client.Create(factories.Workspace)
	_, token, err := runtime.IssueRuntimeToken(ctx, workspace.ID, runtime.IssueRuntimeTokenInput{Name: "agent"})
	if err != nil {
		t.Fatalf("issue runtime token: %v", err)
	}
	setup := client.WithToken(token).GetJSON("/v1/providers/airtable/setup")
	setup.AssertStatus(200)
	if !strings.Contains(setup.Body, `"expectedRedirectUri":"https://saas.example/callback"`) {
		t.Fatalf("saas provider setup = %s", setup.Body)
	}
	readback := auth.GetJSON("/api/oauth/sources/airtable")
	readback.AssertStatus(200)
	if !strings.Contains(readback.Body, `"mode":"saas"`) {
		t.Fatalf("source readback = %s", readback.Body)
	}
	unsupported := auth.GetJSON("/api/oauth/sources/trello")
	unsupported.AssertStatus(400)
	if !strings.Contains(unsupported.Body, "unsupported_auth_type") {
		t.Fatalf("unsupported source = %s", unsupported.Body)
	}

	blocked := auth.DeleteJSON("/api/oauth/managed-project")
	blocked.AssertStatus(409)
	if !strings.Contains(blocked.Body, "oauth_source_in_use") {
		t.Fatalf("remove in-use project = %s", blocked.Body)
	}
	backToLocal := auth.PutJSON("/api/oauth/sources/airtable", map[string]any{"mode": "local"})
	backToLocal.AssertStatus(200)
	if !strings.Contains(backToLocal.Body, `"mode":"local"`) {
		t.Fatalf("local source = %s", backToLocal.Body)
	}
	removed := auth.DeleteJSON("/api/oauth/managed-project")
	removed.AssertStatus(200)
	if !strings.Contains(removed.Body, `"configured":false`) {
		t.Fatalf("removed state = %s", removed.Body)
	}
}

func TestSaasProjectConfigureRejectsConcurrentKeyChange(t *testing.T) {
	client := tests.New(t)
	ctx := client.Context()
	admin := client.Create(factories.User, func(u *models.User) { u.IsSuperAdmin = true })
	auth := client.ActingAs(&admin)
	initial := &models.ManagedProject{ID: 1, ManagedProjectID: "mp_1", ProjectID: "project_1", BaseURL: "https://saas.example"}
	initial.SetValue("old-secret")
	if err := model.Create(ctx, initial); err != nil {
		t.Fatalf("create project: %v", err)
	}
	httpclienttest.New(client).
		Respond("saas.example/v1/saas/oauth/provider-configs", httpclienttest.AnswerFunc(func(req *httpclienttest.Request) httpclienttest.Answer {
			locked, err := model.Query[models.ManagedProject]().WhereEq("id", 1).First(ctx)
			if err != nil {
				t.Fatalf("read project: %v", err)
			}
			locked.SetValue("rotated-secret")
			if err := model.Save(ctx, &locked); err != nil {
				t.Fatalf("rotate project key: %v", err)
			}
			return httpclienttest.JSON(map[string]any{"success": true, "data": airtableDiscovery()})
		})).
		PreventStrayRequests()

	resp := auth.PutJSON("/api/oauth/managed-project", map[string]any{
		"baseUrl": "https://saas.example", "projectApiKey": "new-secret",
	})
	resp.AssertStatus(409)
	if !strings.Contains(resp.Body, "oauth_source_mismatch") {
		t.Fatalf("concurrent configure = %s", resp.Body)
	}
	stored, err := model.Query[models.ManagedProject]().WhereEq("id", 1).First(ctx)
	if err != nil {
		t.Fatalf("read stored project: %v", err)
	}
	if stored.ValuePlain() != "rotated-secret" {
		t.Fatalf("project key was overwritten by the stale configure")
	}
}

func TestSaasProjectDiscoveryFailureEnvelopePreservesFailure(t *testing.T) {
	client := tests.New(t)
	admin := client.Create(factories.User, func(u *models.User) { u.IsSuperAdmin = true })
	auth := client.ActingAs(&admin)
	httpclienttest.New(client).
		Respond("saas.example/v1/saas/oauth/provider-configs", httpclienttest.JSON(map[string]any{
			"success":   false,
			"errorCode": "rate_limited",
			"message":   "Slow down",
			"meta":      map[string]any{"executionId": "remote-discovery"},
		}).WithStatus(429).WithHeader("Retry-After", "7")).
		PreventStrayRequests()

	resp := auth.PutJSON("/api/oauth/managed-project", map[string]any{
		"baseUrl": "https://saas.example", "projectApiKey": "project-secret",
	})
	resp.AssertStatus(429)
	if !strings.Contains(resp.Body, "rate_limited") || resp.Header.Get("Retry-After") != "7" {
		t.Fatalf("discovery failure = %s, Retry-After %q", resp.Body, resp.Header.Get("Retry-After"))
	}
}

func TestSaasProjectConfigureRequiresPublicHTTPSOrigin(t *testing.T) {
	client := tests.New(t)
	ctx := client.Context()
	_ = ctx
	admin := client.Create(factories.User, func(u *models.User) { u.IsSuperAdmin = true })
	auth := client.ActingAs(&admin)
	fake := httpclienttest.New(client).PreventStrayRequests()

	for _, baseURL := range []string{"http://saas.example", "https://127.0.0.1", "https://localhost", "https://metadata.google.internal", "https://user:secret@saas.example", "https://saas.example/path", "https://100.100.100.200", "https://2130706433", "https://[64:ff9b::7f00:1]", "https://0x7f.0.0.1"} {
		resp := auth.PutJSON("/api/oauth/managed-project", map[string]any{
			"baseUrl": baseURL, "projectApiKey": "project-secret",
		})
		resp.AssertStatus(400)
		if !strings.Contains(resp.Body, "invalid_input") {
			t.Fatalf("baseUrl %s response = %s", baseURL, resp.Body)
		}
	}
	fake.AssertNothingSent()
}
