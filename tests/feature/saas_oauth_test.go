package feature_test

import (
	"net/url"
	"testing"
	"time"

	"app/database/factories"
	"app/models"
	"app/services/saas"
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
	start, err := saas.NewSaasService().StartRequest(ctx, saas.RequestInput{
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
	start, err := saas.NewSaasService().StartRequest(ctx, saas.RequestInput{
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

func TestSaasOAuthStartWithInvalidOriginLeavesNoRequest(t *testing.T) {
	client := tests.New(t, laraveltest.Env(map[string]string{"APP_URL": "not-an-origin"}))
	client.Seed("database")
	ctx := client.Context()
	createManagedProject(t, client, "https://saas.example")
	createOAuthSource(t, client, "example", "pc_1")
	workspace := client.Create(factories.Workspace)

	if _, err := saas.NewSaasService().StartRequest(ctx, saas.RequestInput{
		WorkspaceID: workspace.ID,
		Provider:    "example",
		Name:        "oauth",
	}); err == nil {
		t.Fatal("expected origin configuration error")
	}
	requests, err := model.Query[models.ConnectionRequest]().Get(ctx)
	if err != nil {
		t.Fatalf("read requests: %v", err)
	}
	if len(requests) != 0 {
		t.Fatalf("requests = %d, want no lingering request", len(requests))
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

	result, err := saas.NewSaasService().PollRequest(ctx, workspace.ID, state)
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
	result, err := saas.NewSaasService().PollRequest(ctx, workspace.ID, request.State)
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

	result, err := saas.NewSaasService().PollRequest(ctx, workspace.ID, request.State)
	if err != nil {
		t.Fatalf("poll request: %v", err)
	}
	if result.Request.Status != models.ConnectionRequestFailed ||
		result.Request.ErrorCode == nil || *result.Request.ErrorCode != "oauth_source_result_unknown" {
		t.Fatalf("request = %+v, want failed with a reason", result.Request)
	}
}

// Scenario: 啟用託管來源後 OAuth 流程走 SaaS (HTTP entry point)
// BDD hosted-source-reserved.feature scenario 2: with managed_project and an
// oauth source configured, the request takes the hosted SaaS path.
func TestStoreConnectionRequestUsesHostedSourceWhenConfigured(t *testing.T) {
	fixture := newConnectionLifecycle(t)
	ctx := fixture.client.Context()
	createManagedProject(t, fixture.client, "https://saas.example")
	createOAuthSource(t, fixture.client, "example", "pc_1")
	httpclienttest.New(fixture.client).
		Respond("saas.example/v1/saas/connected-accounts/link", httpclienttest.AnswerFunc(func(req *httpclienttest.Request) httpclienttest.Answer {
			body := req.Data()
			alias, _ := body["alias"].(string)
			externalUserID, _ := body["userId"].(string)

			return saasEnvelope(remoteRequestData(alias, externalUserID, "initiated"))
		})).
		PreventStrayRequests()

	fixture.client.ActingAs(&fixture.owner).WithoutRedirects().
		Post("/console/connections/requests", url.Values{
			"provider":   {"example"},
			"name":       {"hosted"},
			"return_uri": {"/console/connections?done=1"},
		}).
		AssertRedirect("https://saas.example/oauth/authorize?state=x")

	request, err := model.Query[models.ConnectionRequest]().
		Scope(models.ConnectionRequestForWorkspace(fixture.workspace.ID)).
		WhereEq("name", "hosted").
		First(ctx)
	if err != nil {
		t.Fatalf("read request: %v", err)
	}
	if request.Kind != models.ConnectionRequestSaas ||
		request.ManagedProjectID == nil || *request.ManagedProjectID != "mp_1" ||
		request.ProviderConfigID == nil || *request.ProviderConfigID != "pc_1" {
		t.Fatalf("request = %+v, want a hosted request", request)
	}
	if request.ReturnURI == nil || *request.ReturnURI != "/console/connections?done=1" {
		t.Fatalf("return uri = %v, want the submitted local path", request.ReturnURI)
	}
}

// A return URI is where a browser is sent after the hosted flow: only a local
// path is accepted, never another origin.
func TestStoreConnectionRequestRejectsExternalReturnURI(t *testing.T) {
	fixture := newConnectionLifecycle(t)
	createManagedProject(t, fixture.client, "https://saas.example")
	createOAuthSource(t, fixture.client, "example", "pc_1")
	fake := httpclienttest.New(fixture.client).PreventStrayRequests()

	fixture.client.ActingAs(&fixture.owner).WithoutRedirects().
		Post("/console/connections/requests", url.Values{
			"provider":   {"example"},
			"name":       {"hosted"},
			"return_uri": {"https://evil.example/steal"},
		}).
		AssertInvalid("return_uri")
	fake.AssertNothingSent()
}

// Scenario: 輪詢完成後建立 saas Connection (completion callback)
func TestSaasCompletionCallbackPollsAndRedirectsToReturnURI(t *testing.T) {
	client := tests.New(t)
	client.Seed("database")
	ctx := client.Context()
	createManagedProject(t, client, "https://saas.example")
	workspace := client.Create(factories.Workspace)

	state := "state-callback-1"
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
		ReturnURI:        new("/console/connections?done=1"),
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
		})).
		PreventStrayRequests()

	client.WithoutRedirects().Get("/oauth/saas/complete?request=" + state).
		AssertRedirect("/console/connections?done=1")

	connection, err := model.Query[models.Connection]().
		Scope(models.ConnectionForWorkspace(workspace.ID)).
		WhereEq("name", "hosted").
		First(ctx)
	if err != nil {
		t.Fatalf("read connection: %v", err)
	}
	if connection.Source != models.ConnectionSourceSaas || connection.RemoteAccountID == nil || *connection.RemoteAccountID != "account_1" {
		t.Fatalf("connection = %+v, want a completed hosted connection", connection)
	}
}

// A stored return URI is re-validated: a non-local value can never redirect
// the browser away from this origin.
func TestSaasCompletionCallbackIgnoresExternalReturnURI(t *testing.T) {
	client := tests.New(t)
	client.Seed("database")
	ctx := client.Context()
	workspace := client.Create(factories.Workspace)

	request := &models.ConnectionRequest{
		WorkspaceID:      workspace.ID,
		Provider:         "example",
		Name:             "hosted",
		Kind:             models.ConnectionRequestSaas,
		State:            "state-callback-2",
		Status:           models.ConnectionRequestConnected,
		ManagedProjectID: new("mp_1"),
		ReturnURI:        new("https://evil.example/steal"),
		ExpiresAt:        time.Now().Add(time.Hour),
	}
	if err := model.Create(ctx, request); err != nil {
		t.Fatalf("create request: %v", err)
	}

	client.WithoutRedirects().Get("/oauth/saas/complete?request=" + request.State).
		AssertRedirect("/")
}

// Scenario: 輪詢重試保留 provider_account_id
func TestSaasPollRetryPreservesProviderAccountID(t *testing.T) {
	client := tests.New(t)
	client.Seed("database")
	ctx := client.Context()
	createManagedProject(t, client, "https://saas.example")
	workspace := client.Create(factories.Workspace)

	connection := &models.Connection{
		WorkspaceID:       workspace.ID,
		Provider:          "example",
		Name:              "hosted",
		AuthType:          models.AuthOAuth2,
		Status:            models.ConnectionActive,
		Revision:          1,
		Source:            models.ConnectionSourceSaas,
		ManagedProjectID:  new("mp_1"),
		ProviderConfigID:  new("pc_1"),
		ExternalUserID:    new("open-connector:instance_1"),
		RemoteAccountID:   new("account_1"),
		ProviderAccountID: new("provider-account-1"),
	}
	if err := model.Create(ctx, connection); err != nil {
		t.Fatalf("create connection: %v", err)
	}

	request := &models.ConnectionRequest{
		WorkspaceID:      workspace.ID,
		Provider:         "example",
		Name:             "hosted",
		Kind:             models.ConnectionRequestSaas,
		State:            "state-retry",
		Status:           models.ConnectionRequestInitiated,
		ManagedProjectID: new("mp_1"),
		ProviderConfigID: new("pc_1"),
		ExternalUserID:   new("open-connector:instance_1"),
		RemoteAccountID:  new("account_1"),
		SaasPhase:        new(models.SaasPhaseCandidate),
		ExpiresAt:        time.Now().Add(time.Hour),
	}
	if err := model.Create(ctx, request); err != nil {
		t.Fatalf("create request: %v", err)
	}

	result, err := saas.NewSaasService().PollRequest(ctx, workspace.ID, request.State)
	if err != nil {
		t.Fatalf("poll request: %v", err)
	}
	if result.Connection == nil {
		t.Fatalf("poll did not complete the candidate request: %+v", result.Request)
	}
	if result.Connection.ProviderAccountID == nil || *result.Connection.ProviderAccountID != "provider-account-1" {
		t.Fatalf("provider account = %v, want the already persisted value", result.Connection.ProviderAccountID)
	}
	stored, err := model.Query[models.Connection]().WhereEq("id", connection.ID).First(ctx)
	if err != nil {
		t.Fatalf("read connection: %v", err)
	}
	if stored.ProviderAccountID == nil || *stored.ProviderAccountID != "provider-account-1" {
		t.Fatalf("stored provider account = %v, want the already persisted value", stored.ProviderAccountID)
	}
}

// Scenario: 重新授權時舊的遠端帳號排入清理
func TestSaasReauthorizationQueuesReplacedRemoteAccount(t *testing.T) {
	client := tests.New(t)
	client.Seed("database")
	ctx := client.Context()
	createManagedProject(t, client, "https://saas.example")
	workspace := client.Create(factories.Workspace)

	connection := &models.Connection{
		WorkspaceID:      workspace.ID,
		Provider:         "example",
		Name:             "hosted",
		AuthType:         models.AuthOAuth2,
		Status:           models.ConnectionActive,
		Revision:         1,
		Source:           models.ConnectionSourceSaas,
		ManagedProjectID: new("mp_1"),
		ProviderConfigID: new("pc_1"),
		ExternalUserID:   new("open-connector:instance_1"),
		RemoteAccountID:  new("account-old"),
	}
	if err := model.Create(ctx, connection); err != nil {
		t.Fatalf("create connection: %v", err)
	}

	// The request references differ from the connection's: the replaced
	// account is named by the connection that owned it, not by the request.
	request := &models.ConnectionRequest{
		WorkspaceID:      workspace.ID,
		Provider:         "example",
		Name:             "hosted",
		Kind:             models.ConnectionRequestSaas,
		State:            "state-reauth",
		Status:           models.ConnectionRequestInitiated,
		ManagedProjectID: new("mp_2"),
		ProviderConfigID: new("pc_2"),
		ExternalUserID:   new("open-connector:instance_2"),
		RemoteAccountID:  new("account-new"),
		SaasPhase:        new(models.SaasPhaseCandidate),
		ExpiresAt:        time.Now().Add(time.Hour),
	}
	if err := model.Create(ctx, request); err != nil {
		t.Fatalf("create request: %v", err)
	}

	if _, err := saas.NewSaasService().PollRequest(ctx, workspace.ID, request.State); err != nil {
		t.Fatalf("poll request: %v", err)
	}

	cleanup, err := model.Query[models.SaasCleanup]().WhereEq("id", "account:mp_1:account-old").First(ctx)
	if err != nil {
		t.Fatalf("read cleanup for the replaced account: %v", err)
	}
	if cleanup.RemoteAccountID == nil || *cleanup.RemoteAccountID != "account-old" {
		t.Fatalf("cleanup = %+v, want the replaced account", cleanup)
	}
	if cleanup.ManagedProjectID != "mp_1" || cleanup.ProviderConfigID != "pc_1" ||
		cleanup.ExternalUserID != "open-connector:instance_1" {
		t.Fatalf("cleanup = %+v, want the replaced connection's references", cleanup)
	}
}

// Scenario: 輪詢完成後建立 saas Connection 時回傳最新狀態
func TestSaasPollReturnsReloadedConnectionAfterRotation(t *testing.T) {
	client := tests.New(t)
	client.Seed("database")
	ctx := client.Context()
	createManagedProject(t, client, "https://saas.example")
	workspace := client.Create(factories.Workspace)

	connection := &models.Connection{
		WorkspaceID: workspace.ID,
		Provider:    "example",
		Name:        "hosted",
		AuthType:    models.AuthAPIKey,
		Status:      models.ConnectionActive,
		Revision:    1,
	}
	connection.SetCredentials("old-local-secret")
	if err := model.Create(ctx, connection); err != nil {
		t.Fatalf("create connection: %v", err)
	}

	request := &models.ConnectionRequest{
		WorkspaceID:      workspace.ID,
		Provider:         "example",
		Name:             "hosted",
		Kind:             models.ConnectionRequestSaas,
		State:            "state-rotate",
		Status:           models.ConnectionRequestInitiated,
		ManagedProjectID: new("mp_1"),
		ProviderConfigID: new("pc_1"),
		ExternalUserID:   new("open-connector:instance_1"),
		RemoteAccountID:  new("account-1"),
		SaasPhase:        new(models.SaasPhaseCandidate),
		ExpiresAt:        time.Now().Add(time.Hour),
	}
	if err := model.Create(ctx, request); err != nil {
		t.Fatalf("create request: %v", err)
	}

	result, err := saas.NewSaasService().PollRequest(ctx, workspace.ID, request.State)
	if err != nil {
		t.Fatalf("poll request: %v", err)
	}
	if result.Connection == nil {
		t.Fatalf("poll did not rotate the connection: %+v", result.Request)
	}
	if result.Connection.Source != models.ConnectionSourceSaas || !result.Connection.UsesHostedCredentials() {
		t.Fatalf("returned connection = %+v, want the rotated hosted state", result.Connection)
	}
	if result.Connection.Credentials != nil || result.Connection.CredentialJSON() != "" {
		t.Fatalf("returned connection still carries the old credential: %q", result.Connection.CredentialJSON())
	}
}
