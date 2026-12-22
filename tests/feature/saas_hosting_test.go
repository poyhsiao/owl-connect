package feature_test

import (
	"encoding/json"
	"strings"
	"testing"
	"time"

	"app/database/factories"
	"app/models"
	"app/services/catalog"
	"app/services/connections"
	"app/services/credentials"
	"app/tests"

	"go.laravel.com/db"
	"go.laravel.com/laraveltest"
	"go.laravel.com/model"
)

func createSaasConnection(t *testing.T, client *laraveltest.Client, workspaceID int64, externalUserID string) models.Connection {
	t.Helper()

	connection := &models.Connection{
		WorkspaceID:      workspaceID,
		Provider:         "example",
		Name:             "hosted-" + externalUserID,
		AuthType:         models.AuthOAuth2,
		Source:           models.ConnectionSourceSaas,
		ManagedProjectID: new("mp_1"),
		ProviderConfigID: new("pc_1"),
		ExternalUserID:   &externalUserID,
		RemoteAccountID:  new("account-" + externalUserID),
		LocalRequestID:   new("request-" + externalUserID),
		Revision:         1,
	}
	if err := model.Create(client.Context(), connection); err != nil {
		t.Fatalf("create saas connection: %v", err)
	}

	return *connection
}

func createSaasRequest(t *testing.T, client *laraveltest.Client, workspaceID int64, state string) models.ConnectionRequest {
	t.Helper()

	request := &models.ConnectionRequest{
		WorkspaceID:      workspaceID,
		Provider:         "example",
		Name:             "hosted",
		Kind:             models.ConnectionRequestSaas,
		State:            state,
		Status:           models.ConnectionRequestInitiated,
		ManagedProjectID: new("mp_1"),
		ProviderConfigID: new("pc_1"),
		ExternalUserID:   new("external-" + state),
		RemoteRequestID:  new("remote-" + state),
		ExpiresAt:        time.Now().Add(time.Hour),
	}
	if err := model.Create(client.Context(), request); err != nil {
		t.Fatalf("create saas request: %v", err)
	}

	return *request
}

// Scenario: 未啟用託管來源時維持 self-hosted
//
// BDD hosted-source-reserved.feature scenario 1.
func TestConnectionStaysSelfHostedWithoutManagedProject(t *testing.T) {
	client := tests.New(t)
	client.Seed("database")
	ctx := client.Context()

	configured, err := model.Query[models.ManagedProject]().Exists(ctx)
	if err != nil {
		t.Fatalf("managed project: %v", err)
	}
	if configured {
		t.Fatal("managed_project exists before anything configured it")
	}

	workspace := client.Create(factories.Workspace)
	connection := &models.Connection{
		WorkspaceID: workspace.ID,
		Provider:    "example",
		Name:        "oauth",
		AuthType:    models.AuthOAuth2,
		Revision:    1,
	}
	connection.SetCredentials(`{"access_token":"workspace-owned-secret"}`)
	if err := model.Create(ctx, connection); err != nil {
		t.Fatalf("create connection: %v", err)
	}

	if connection.Source != models.ConnectionSourceSelfHosted {
		t.Fatalf("source = %q, want self-hosted", connection.Source)
	}
	if connection.UsesHostedCredentials() {
		t.Fatal("connection claims hosted credentials without a managed project")
	}
	if connection.CredentialJSON() != `{"access_token":"workspace-owned-secret"}` {
		t.Fatalf("credential = %q, want the workspace-owned value", connection.CredentialJSON())
	}

	raw, err := db.From(ctx).SelectOne[string](ctx, "SELECT credentials FROM connections WHERE id = ?", connection.ID)
	if err != nil {
		t.Fatalf("raw credential: %v", err)
	}
	if strings.Contains(raw, "workspace-owned-secret") {
		t.Fatal("plaintext credential stored in connections.credentials")
	}
}

// Scenario: 啟用託管來源後 OAuth 流程走 SaaS (schema and data-model part;
// the OAuth exchange itself is #26)
func TestSaasConnectionRequestCarriesManagedProjectReference(t *testing.T) {
	client := tests.New(t)
	client.Seed("database")
	ctx := client.Context()

	project := &models.ManagedProject{
		ID:               1,
		ManagedProjectID: "mp_1",
		ProjectID:        "project_1",
		BaseURL:          "https://saas.example",
	}
	project.SetValue("project-api-key")
	if err := model.Create(ctx, project); err != nil {
		t.Fatalf("create managed project: %v", err)
	}

	source := &models.OAuthSource{ID: "example", ManagedProjectID: "mp_1", ProviderConfigID: "pc_1"}
	if err := model.Create(ctx, source); err != nil {
		t.Fatalf("create oauth source: %v", err)
	}

	workspace := client.Create(factories.Workspace)
	request, err := connections.NewConnectionService(credentials.NewCatalogCredentialValidator(catalog.DefaultCatalog())).StartRequest(ctx, connections.RequestInput{
		WorkspaceID:      workspace.ID,
		Provider:         "example",
		Name:             "hosted",
		Kind:             models.ConnectionRequestSaas,
		ManagedProjectID: new("mp_1"),
		ProviderConfigID: new("pc_1"),
	})
	if err != nil {
		t.Fatalf("start saas request: %v", err)
	}

	stored, err := model.Query[models.ConnectionRequest]().
		Scope(models.ConnectionRequestForWorkspace(workspace.ID)).
		WhereEq("id", request.ID).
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

	// The remaining SaaS poll columns round-trip through the model.
	stored.ExternalUserID = new("external_1")
	stored.RemoteRequestID = new("remote_1")
	stored.RemoteAccountID = new("account_1")
	stored.LeaseID = new("lease_1")
	stored.LeaseUntil = new(time.Now().Add(time.Minute).UnixMilli())
	stored.NextPollAt = time.Now().Add(30 * time.Second).UnixMilli()
	stored.SaasPhase = new(models.SaasPhasePending)
	stored.ReturnURI = new("https://console.example/oauth/callback")
	stored.PollAttempts = 2
	if err := model.Save(ctx, &stored); err != nil {
		t.Fatalf("save request: %v", err)
	}

	reloaded, err := model.Query[models.ConnectionRequest]().WhereEq("id", stored.ID).First(ctx)
	if err != nil {
		t.Fatalf("reload request: %v", err)
	}
	if reloaded.RemoteRequestID == nil || *reloaded.RemoteRequestID != "remote_1" ||
		reloaded.SaasPhase == nil || *reloaded.SaasPhase != models.SaasPhasePending ||
		reloaded.NextPollAt == 0 || reloaded.PollAttempts != 2 {
		t.Fatalf("saas request did not round-trip: %+v", reloaded)
	}
}

// Scenario: 輪詢完成後建立 saas Connection (schema part: a SaaS connection
// keeps only remote references and never a local plaintext credential)
func TestSaasConnectionStoresNoLocalCredential(t *testing.T) {
	client := tests.New(t)
	client.Seed("database")
	ctx := client.Context()
	workspace := client.Create(factories.Workspace)

	connection := createSaasConnection(t, client, workspace.ID, "external_1")

	if connection.Credentials != nil || connection.CredentialJSON() != "" {
		t.Fatalf("saas connection stored a local credential: %q", connection.CredentialJSON())
	}
	if !connection.UsesHostedCredentials() {
		t.Fatal("saas connection does not report hosted credentials")
	}
	if connection.ManagedProjectID == nil || connection.ExternalUserID == nil {
		t.Fatal("saas connection lost its remote reference")
	}

	raw, err := db.From(ctx).SelectOne[*string](ctx, "SELECT credentials FROM connections WHERE id = ?", connection.ID)
	if err != nil {
		t.Fatalf("raw credential: %v", err)
	}
	if raw != nil && *raw != "" {
		t.Fatalf("saas connection credentials = %q, want NULL", *raw)
	}
}

func TestManagedProjectSecretIsCiphertextAtRest(t *testing.T) {
	client := tests.New(t)
	client.Seed("database")
	ctx := client.Context()

	project := &models.ManagedProject{ID: 1, ManagedProjectID: "mp_1", ProjectID: "project_1", BaseURL: "https://saas.example"}
	project.SetValue("managed-project-secret")
	if err := model.Create(ctx, project); err != nil {
		t.Fatalf("create managed project: %v", err)
	}
	rawProject, err := db.From(ctx).SelectOne[string](ctx, "SELECT value FROM managed_project WHERE id = 1")
	if err != nil {
		t.Fatalf("raw managed project value: %v", err)
	}
	if rawProject == "" || strings.Contains(rawProject, "managed-project-secret") {
		t.Fatalf("managed_project.value = %q, want ciphertext", rawProject)
	}
}

// Scenario: instance_identity 不跨 Workspace 洩漏
func TestInstanceIdentityDoesNotLeakAcrossWorkspaces(t *testing.T) {
	client := tests.New(t)
	client.Seed("database")
	ctx := client.Context()

	identity := &models.InstanceIdentity{ID: 1, InstanceID: "instance-deployment-1"}
	if err := model.Create(ctx, identity); err != nil {
		t.Fatalf("create instance identity: %v", err)
	}

	workspaceA := client.Create(factories.Workspace)
	workspaceB := client.Create(factories.Workspace)
	connectionA := createSaasConnection(t, client, workspaceA.ID, "external_a")
	connectionB := createSaasConnection(t, client, workspaceB.ID, "external_b")
	requestA := createSaasRequest(t, client, workspaceA.ID, "state-a")
	requestB := createSaasRequest(t, client, workspaceB.ID, "state-b")

	connections, err := model.Query[models.Connection]().
		Scope(models.ConnectionForWorkspace(workspaceB.ID)).
		OrderBy("id").
		Get(ctx)
	if err != nil {
		t.Fatalf("workspace connections: %v", err)
	}
	if len(connections) != 1 || connections[0].ID != connectionB.ID {
		t.Fatalf("connections = %+v, want only workspace B's", connections)
	}
	requests, err := model.Query[models.ConnectionRequest]().
		Scope(models.ConnectionRequestForWorkspace(workspaceB.ID)).
		OrderBy("id").
		Get(ctx)
	if err != nil {
		t.Fatalf("workspace requests: %v", err)
	}
	if len(requests) != 1 || requests[0].ID != requestB.ID {
		t.Fatalf("requests = %+v, want only workspace B's", requests)
	}

	encoded, err := json.Marshal(struct {
		Connections []models.Connection
		Requests    []models.ConnectionRequest
	}{connections, requests})
	if err != nil {
		t.Fatalf("marshal view: %v", err)
	}
	for _, leaked := range []string{identity.InstanceID, *connectionA.ExternalUserID, requestA.State} {
		if strings.Contains(string(encoded), leaked) {
			t.Fatalf("workspace B view leaked %q: %s", leaked, encoded)
		}
	}

	// The identity is deployment-level data: it is read outside any workspace.
	stored, err := model.Query[models.InstanceIdentity]().First(ctx)
	if err != nil {
		t.Fatalf("read instance identity: %v", err)
	}
	if stored.InstanceID != identity.InstanceID {
		t.Fatalf("instance id = %q, want %q", stored.InstanceID, identity.InstanceID)
	}
}

func TestInstanceIdentityIsADeploymentSingleton(t *testing.T) {
	client := tests.New(t)
	ctx := client.Context()

	if err := model.Create(ctx, &models.InstanceIdentity{ID: 1, InstanceID: "instance-1"}); err != nil {
		t.Fatalf("create instance identity: %v", err)
	}
	if err := model.Create(ctx, &models.InstanceIdentity{ID: 2, InstanceID: "instance-2"}); err == nil {
		t.Fatal("a second instance_identity row was accepted")
	}
}

// Scenario: 清理工作處理孤兒資源 (schema part: a pending record and a manual
// failure are both representable; executing the cleanup job is #26)
func TestSaasCleanupRecordRepresentsPendingAndManualFailure(t *testing.T) {
	client := tests.New(t)
	ctx := client.Context()

	pending := &models.SaasCleanup{
		ID:               "request:1",
		ManagedProjectID: "mp_1",
		ProviderConfigID: "pc_1",
		ExternalUserID:   "external_1",
		RemoteRequestID:  new("remote_1"),
		CreatedAt:        time.Now().UnixMilli(),
	}
	if err := model.Create(ctx, pending); err != nil {
		t.Fatalf("create pending cleanup: %v", err)
	}
	stored, err := model.Query[models.SaasCleanup]().WhereEq("id", pending.ID).First(ctx)
	if err != nil {
		t.Fatalf("read cleanup: %v", err)
	}
	if stored.Status != models.SaasCleanupPending || stored.Attempts != 0 || stored.NextAttemptAt != 0 {
		t.Fatalf("cleanup defaults = %+v, want pending/0/0", stored)
	}

	manual := &models.SaasCleanup{
		ID:               "request:2",
		ManagedProjectID: "mp_1",
		ProviderConfigID: "pc_1",
		ExternalUserID:   "external_1",
		Status:           models.SaasCleanupManual,
		Attempts:         3,
		ErrorCode:        new("invalid_key"),
		CreatedAt:        time.Now().UnixMilli(),
	}
	if err := model.Create(ctx, manual); err != nil {
		t.Fatalf("create manual cleanup: %v", err)
	}
	stored, err = model.Query[models.SaasCleanup]().WhereEq("id", manual.ID).First(ctx)
	if err != nil {
		t.Fatalf("read manual cleanup: %v", err)
	}
	if stored.Status != models.SaasCleanupManual || stored.ErrorCode == nil || *stored.ErrorCode != "invalid_key" {
		t.Fatalf("manual cleanup = %+v, want manual with a reason", stored)
	}
}

// Hosted credentials require both the hosted source and the managed project
// that holds them: a bare source value is not enough.
func TestUsesHostedCredentialsRequiresManagedProject(t *testing.T) {
	connection := &models.Connection{Source: models.ConnectionSourceSaas}
	if connection.UsesHostedCredentials() {
		t.Fatal("connection without a managed project claims hosted credentials")
	}

	connection.ManagedProjectID = new("mp_1")
	if !connection.UsesHostedCredentials() {
		t.Fatal("hosted connection with a managed project does not report hosted credentials")
	}
}
