package feature_test

import (
	"testing"
	"time"

	"app/database/factories"
	"app/models"
	"app/services"
	"app/tests"

	"go.laravel.com/db"
	"go.laravel.com/httpclienttest"
	"go.laravel.com/laraveltest"
	"go.laravel.com/model"
)

func createManagedProject(t *testing.T, client *laraveltest.Client, baseURL string) models.ManagedProject {
	t.Helper()

	project := &models.ManagedProject{ID: 1, ManagedProjectID: "mp_1", ProjectID: "project_1", BaseURL: baseURL}
	project.SetValue("project-key")
	if err := model.Create(client.Context(), project); err != nil {
		t.Fatalf("create managed project: %v", err)
	}

	return *project
}

func createOAuthSource(t *testing.T, client *laraveltest.Client, service, providerConfigID string) {
	t.Helper()

	source := &models.OAuthSource{ID: service, ManagedProjectID: "mp_1", ProviderConfigID: providerConfigID}
	if err := model.Create(client.Context(), source); err != nil {
		t.Fatalf("create oauth source: %v", err)
	}
}

func saasEnvelope(data map[string]any) httpclienttest.Answer {
	return httpclienttest.JSON(map[string]any{"success": true, "data": data})
}

func remoteRequestData(alias, externalUserID, status string) map[string]any {
	data := map[string]any{
		"id":                 "remote_1",
		"status":             status,
		"projectId":          "project_1",
		"providerConfigId":   "pc_1",
		"externalUserId":     externalUserID,
		"service":            "example",
		"alias":              alias,
		"authorizationUrl":   "https://saas.example/oauth/authorize?state=x",
		"connectedAccountId": nil,
		"errorCode":          nil,
		"errorMessage":       nil,
		"expiresAt":          "2999-01-01T00:00:00Z",
		"createdAt":          1,
		"updatedAt":          1,
	}
	if status == "connected" {
		data["connectedAccountId"] = "account_1"
	}

	return data
}

// Scenario: 啟用託管來源後 OAuth 流程走 SaaS
func TestSaasOAuthStartCreatesHostedRequest(t *testing.T) {
	client := tests.New(t)
	client.Seed("database")
	ctx := client.Context()
	createManagedProject(t, client, "https://saas.example")
	createOAuthSource(t, client, "example", "pc_1")
	if err := model.Create(ctx, &models.InstanceIdentity{ID: 1, InstanceID: "instance_1"}); err != nil {
		t.Fatalf("create instance identity: %v", err)
	}

	fake := httpclienttest.New(client).
		Respond("saas.example/v1/saas/connected-accounts/link", httpclienttest.AnswerFunc(func(req *httpclienttest.Request) httpclienttest.Answer {
			body := req.Data()
			alias, _ := body["alias"].(string)
			externalUserID, _ := body["userId"].(string)

			return saasEnvelope(remoteRequestData(alias, externalUserID, "initiated"))
		})).
		PreventStrayRequests()

	workspace := client.Create(factories.Workspace)
	start, err := services.NewSaasService().StartRequest(ctx, services.SaasRequestInput{
		WorkspaceID: workspace.ID,
		Provider:    "example",
		Name:        "hosted",
	})
	if err != nil {
		t.Fatalf("start saas request: %v", err)
	}
	if start == nil || start.Request == nil {
		t.Fatal("hosted source configured but no SaaS request was started")
	}
	if start.AuthorizationURL != "https://saas.example/oauth/authorize?state=x" {
		t.Fatalf("authorization url = %q", start.AuthorizationURL)
	}

	stored, err := model.Query[models.ConnectionRequest]().
		Scope(models.ConnectionRequestForWorkspace(workspace.ID)).
		WhereEq("id", start.Request.ID).
		First(ctx)
	if err != nil {
		t.Fatalf("read request: %v", err)
	}
	if stored.Kind != models.ConnectionRequestSaas {
		t.Fatalf("kind = %q, want saas", stored.Kind)
	}
	if stored.ManagedProjectID == nil || *stored.ManagedProjectID != "mp_1" ||
		stored.ProviderConfigID == nil || *stored.ProviderConfigID != "pc_1" {
		t.Fatalf("hosted reference = %v/%v, want mp_1/pc_1", stored.ManagedProjectID, stored.ProviderConfigID)
	}
	if stored.RemoteRequestID == nil || *stored.RemoteRequestID != "remote_1" {
		t.Fatalf("remote request = %v, want remote_1", stored.RemoteRequestID)
	}
	if stored.SaasPhase == nil || *stored.SaasPhase != models.SaasPhasePending {
		t.Fatalf("saas phase = %v, want pending", stored.SaasPhase)
	}
	if stored.ExternalUserID == nil || *stored.ExternalUserID != "open-connector:instance_1" {
		t.Fatalf("external user = %v, want the deployment identity", stored.ExternalUserID)
	}
	if stored.Value != nil || stored.ValuePlain() != "" {
		t.Fatal("saas request stored a local credential")
	}

	fake.AssertSent(func(req *httpclienttest.Request) bool {
		return req.Method == "POST" && req.HasHeader("Authorization", "Bearer project-key")
	})
}

// Scenario: 未啟用託管來源時維持 self-hosted
func TestSaasOAuthStartFallsBackToSelfHosted(t *testing.T) {
	client := tests.New(t)
	client.Seed("database")
	ctx := client.Context()
	fake := httpclienttest.New(client).PreventStrayRequests()

	workspace := client.Create(factories.Workspace)
	start, err := services.NewSaasService().StartRequest(ctx, services.SaasRequestInput{
		WorkspaceID: workspace.ID,
		Provider:    "example",
		Name:        "oauth",
	})
	if err != nil {
		t.Fatalf("start request: %v", err)
	}
	if start != nil {
		t.Fatalf("no managed project, but a SaaS request was started: %+v", start)
	}
	fake.AssertNothingSent()

	requests, err := model.Query[models.ConnectionRequest]().
		Scope(models.ConnectionRequestForWorkspace(workspace.ID)).
		Get(ctx)
	if err != nil {
		t.Fatalf("read requests: %v", err)
	}
	if len(requests) != 0 {
		t.Fatalf("requests = %d, want none", len(requests))
	}
}

// Scenario: 輪詢完成後建立 saas Connection
func TestSaasOAuthPollCompletesHostedConnection(t *testing.T) {
	client := tests.New(t)
	client.Seed("database")
	ctx := client.Context()
	createManagedProject(t, client, "https://saas.example")
	workspace := client.Create(factories.Workspace)

	state := "state-poll-1"
	request := &models.ConnectionRequest{
		WorkspaceID:      workspace.ID,
		Provider:         "example",
		Name:             "hosted",
		Kind:             models.ConnectionRequestSaas,
		State:            state,
		Status:           models.ConnectionRequestInitiated,
		ManagedProjectID: new("mp_1"),
		ProviderConfigID: new("pc_1"),
		ExternalUserID:   new("open-connector:instance_1"),
		RemoteRequestID:  new("remote_1"),
		SaasPhase:        new(models.SaasPhasePending),
		ExpiresAt:        time.Now().Add(time.Hour),
	}
	if err := model.Create(ctx, request); err != nil {
		t.Fatalf("create request: %v", err)
	}

	httpclienttest.New(client).
		Respond("saas.example/v1/saas/connection-requests/remote_1", saasEnvelope(
			remoteRequestData("connect-"+state, "open-connector:instance_1", "connected"),
		)).
		Respond("saas.example/v1/saas/connected-accounts/account_1*", saasEnvelope(map[string]any{
			"projectId":          "project_1",
			"providerConfigId":   "pc_1",
			"service":            "example",
			"externalUserId":     "open-connector:instance_1",
			"connectedAccountId": "account_1",
			"alias":              "connect-" + state,
			"status":             "active",
			"providerAccountId":  "provider-account-1",
			"accountLabel":       "Example",
			"scopes":             []string{"read"},
		})).
		PreventStrayRequests()

	result, err := services.NewSaasService().PollRequest(ctx, workspace.ID, state)
	if err != nil {
		t.Fatalf("poll request: %v", err)
	}
	if result.Connection == nil {
		t.Fatalf("poll did not create a connection: %+v", result.Request)
	}
	connection := result.Connection
	if connection.Source != models.ConnectionSourceSaas || !connection.UsesHostedCredentials() {
		t.Fatalf("source = %q, want saas", connection.Source)
	}
	if connection.Credentials != nil || connection.CredentialJSON() != "" {
		t.Fatalf("saas connection stored a local credential: %q", connection.CredentialJSON())
	}
	if connection.RemoteAccountID == nil || *connection.RemoteAccountID != "account_1" ||
		connection.ManagedProjectID == nil || *connection.ManagedProjectID != "mp_1" {
		t.Fatalf("connection lost its remote reference: %+v", connection)
	}
	if connection.ProviderAccountID == nil || *connection.ProviderAccountID != "provider-account-1" {
		t.Fatalf("provider account = %v", connection.ProviderAccountID)
	}

	raw, err := db.From(ctx).SelectOne[*string](ctx, "SELECT credentials FROM connections WHERE id = ?", connection.ID)
	if err != nil {
		t.Fatalf("raw credential: %v", err)
	}
	if raw != nil && *raw != "" {
		t.Fatalf("connections.credentials = %q, want NULL", *raw)
	}

	reloaded, err := model.Query[models.ConnectionRequest]().WhereEq("id", request.ID).First(ctx)
	if err != nil {
		t.Fatalf("reload request: %v", err)
	}
	if reloaded.Status != models.ConnectionRequestConnected || reloaded.ConnectionID == nil || *reloaded.ConnectionID != connection.ID {
		t.Fatalf("request = %+v, want connected to %d", reloaded, connection.ID)
	}
}

// Polling respects next_poll_at: a request that is not due releases no work.
func TestSaasOAuthPollHonorsNextPollAt(t *testing.T) {
	client := tests.New(t)
	client.Seed("database")
	ctx := client.Context()
	workspace := client.Create(factories.Workspace)

	request := &models.ConnectionRequest{
		WorkspaceID:      workspace.ID,
		Provider:         "example",
		Name:             "hosted",
		Kind:             models.ConnectionRequestSaas,
		State:            "state-not-due",
		Status:           models.ConnectionRequestInitiated,
		ManagedProjectID: new("mp_1"),
		ProviderConfigID: new("pc_1"),
		ExternalUserID:   new("open-connector:instance_1"),
		NextPollAt:       time.Now().Add(time.Minute).UnixMilli(),
		ExpiresAt:        time.Now().Add(time.Hour),
	}
	if err := model.Create(ctx, request); err != nil {
		t.Fatalf("create request: %v", err)
	}

	fake := httpclienttest.New(client).PreventStrayRequests()
	result, err := services.NewSaasService().PollRequest(ctx, workspace.ID, request.State)
	if err != nil {
		t.Fatalf("poll request: %v", err)
	}
	if result.Request == nil || result.Request.Status != models.ConnectionRequestInitiated {
		t.Fatalf("request = %+v, want untouched", result.Request)
	}
	fake.AssertNothingSent()
}

// A request still in the creating phase can never be confirmed remotely, so it
// fails with an explicit reason instead of polling forever.
func TestSaasOAuthPollFailsUnconfirmedCreation(t *testing.T) {
	client := tests.New(t)
	client.Seed("database")
	ctx := client.Context()
	workspace := client.Create(factories.Workspace)

	request := &models.ConnectionRequest{
		WorkspaceID:      workspace.ID,
		Provider:         "example",
		Name:             "hosted",
		Kind:             models.ConnectionRequestSaas,
		State:            "state-creating",
		Status:           models.ConnectionRequestInitiated,
		ManagedProjectID: new("mp_1"),
		ProviderConfigID: new("pc_1"),
		ExternalUserID:   new("open-connector:instance_1"),
		SaasPhase:        new(models.SaasPhaseCreating),
		ExpiresAt:        time.Now().Add(time.Hour),
	}
	if err := model.Create(ctx, request); err != nil {
		t.Fatalf("create request: %v", err)
	}

	result, err := services.NewSaasService().PollRequest(ctx, workspace.ID, request.State)
	if err != nil {
		t.Fatalf("poll request: %v", err)
	}
	if result.Request.Status != models.ConnectionRequestFailed ||
		result.Request.ErrorCode == nil || *result.Request.ErrorCode != "oauth_source_result_unknown" {
		t.Fatalf("request = %+v, want failed with a reason", result.Request)
	}
}
