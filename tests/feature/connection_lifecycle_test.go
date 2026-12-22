package feature_test

import (
	"strings"
	"testing"
	"time"

	"app/database/factories"
	"app/jobs"
	"app/models"
	"app/services/catalog"
	"app/services/connections"
	"app/services/credentials"
	"app/services/runtime"
	"app/tests"

	"go.laravel.com/db"
	"go.laravel.com/laraveltest"
	"go.laravel.com/model"
)

// connectionLifecycle is the fixture for connection-lifecycle.feature's
// Background: Workspace 甲 with one api_key Connection, an Owner, and a
// Member holding only connections.read.
type connectionLifecycle struct {
	client     *laraveltest.Client
	workspace  models.Workspace
	connection models.Connection
	owner      models.User
	reader     models.User
}

func newConnectionLifecycle(t *testing.T) *connectionLifecycle {
	t.Helper()

	client := tests.New(t)
	client.Seed("database")

	workspace := client.Create(factories.Workspace)
	connection := client.Create(factories.Connection, func(c *models.Connection) {
		c.WorkspaceID = workspace.ID
		c.Provider = "example"
		c.Name = "default"
		c.Revision = 1
	})

	owner := client.Create(factories.User)
	memberWithRole(t, client, workspace.ID, owner.ID, allPermissions(t, client))

	reader := client.Create(factories.User)
	memberWithRole(t, client, workspace.ID, reader.ID, []string{models.PermissionConnectionsRead})

	return &connectionLifecycle{client: client, workspace: workspace, connection: connection, owner: owner, reader: reader}
}

// memberWithRole creates a workspace role granting keys and joins user to it.
func memberWithRole(t *testing.T, client *laraveltest.Client, workspaceID, userID int64, keys []string) {
	t.Helper()

	role := client.Create(factories.Role, func(r *models.Role) { r.WorkspaceID = workspaceID })
	permissions, err := model.Query[models.Permission]().WhereIn("key", keys).Get(client.Context())
	if err != nil {
		t.Fatalf("permissions: %v", err)
	}
	ids := make([]int64, 0, len(permissions))
	for _, p := range permissions {
		ids = append(ids, p.ID)
	}
	if err := model.AttachTo(client.Context(), &role, "permissions", ids...); err != nil {
		t.Fatalf("attach permissions: %v", err)
	}
	if err := model.Create(client.Context(), &models.WorkspaceMember{WorkspaceID: workspaceID, UserID: userID, RoleID: role.ID}); err != nil {
		t.Fatalf("membership: %v", err)
	}
}

func allPermissions(t *testing.T, client *laraveltest.Client) []string {
	t.Helper()

	permissions, err := model.Query[models.Permission]().Get(client.Context())
	if err != nil {
		t.Fatalf("permissions: %v", err)
	}
	keys := make([]string, 0, len(permissions))
	for _, p := range permissions {
		keys = append(keys, p.Key)
	}

	return keys
}

// Scenario: Connection 具備 revision，更新後遞增
func TestConnectionRevisionIncrementsAndRunKeepsOldRevision(t *testing.T) {
	fixture := newConnectionLifecycle(t)
	ctx := fixture.client.Context()
	service := connections.NewConnectionService(credentials.NewCatalogCredentialValidator(catalog.DefaultCatalog()))

	updated, err := service.UpdateConnection(ctx, fixture.workspace.ID, fixture.connection.ID, 1, "rotated")
	if err != nil {
		t.Fatalf("update: %v", err)
	}
	if updated.Revision != 2 {
		t.Fatalf("revision = %d, want 2", updated.Revision)
	}

	run := models.Run{WorkspaceID: fixture.workspace.ID, Provider: "example", Action: "example.echo", Kind: models.RunKindAction, Caller: models.CallerHTTP, Status: models.RunSuccess}
	if err := model.Create(ctx, &run); err != nil {
		t.Fatalf("create run: %v", err)
	}
	if err := service.ReferenceRunRevision(ctx, run.ID, fixture.connection.ID, 1); err != nil {
		t.Fatalf("reference: %v", err)
	}
	reference, err := model.Query[models.RunConnectionReference]().WhereEq("run_id", run.ID).First(ctx)
	if err != nil {
		t.Fatalf("read reference: %v", err)
	}
	if reference.Revision != 1 {
		t.Fatalf("run revision = %d, want the old revision 1", reference.Revision)
	}

	current, err := model.Query[models.Connection]().WhereEq("id", fixture.connection.ID).First(ctx)
	if err != nil {
		t.Fatalf("read connection: %v", err)
	}
	if current.Revision != 2 {
		t.Fatalf("stored revision = %d, want 2", current.Revision)
	}

	if _, err := service.UpdateConnection(ctx, fixture.workspace.ID, fixture.connection.ID, 1, "stale"); err != connections.ErrConnectionStaleRevision {
		t.Fatalf("stale update err = %v, want ErrConnectionStaleRevision", err)
	}
}

// Scenario: Connection Request 歸屬 Workspace 並可完成
func TestConnectionRequestBelongsToWorkspaceAndCompletes(t *testing.T) {
	fixture := newConnectionLifecycle(t)
	ctx := fixture.client.Context()
	service := connections.NewConnectionService(credentials.NewCatalogCredentialValidator(catalog.DefaultCatalog()))

	value := "secret"
	request, err := service.StartRequest(ctx, connections.RequestInput{
		WorkspaceID: fixture.workspace.ID,
		Provider:    "example",
		Name:        "second",
		Value:       &value,
	})
	if err != nil {
		t.Fatalf("start: %v", err)
	}
	if request.Status != models.ConnectionRequestInitiated || request.WorkspaceID != fixture.workspace.ID {
		t.Fatalf("request = %+v, want initiated in workspace %d", request, fixture.workspace.ID)
	}

	connection, completed, err := service.CompleteRequest(ctx, fixture.workspace.ID, request.State)
	if err != nil {
		t.Fatalf("complete: %v", err)
	}
	if completed.Status != models.ConnectionRequestConnected {
		t.Fatalf("status = %s, want connected", completed.Status)
	}
	if connection.Revision != 1 || completed.Value != nil {
		t.Fatalf("connection revision = %d, request value = %v; want 1 and cleared", connection.Revision, completed.Value)
	}

	other := fixture.client.Create(factories.Workspace)
	if _, err := service.GetRequest(ctx, other.ID, request.State); err != connections.ErrConnectionRecordNotFound {
		t.Fatalf("cross-workspace read err = %v, want not found", err)
	}
}

// The Connection Request credential is a secret: it is stored encrypted and
// round-trips through the model.
// BDD credential-security.feature scenario 2: a Connection Request value is
// ciphertext at rest and round-trips.
func TestConnectionRequestValueIsCiphertextAtRest(t *testing.T) {
	fixture := newConnectionLifecycle(t)
	ctx := fixture.client.Context()

	value := "request-credential-value"
	request, err := connections.NewConnectionService(credentials.NewCatalogCredentialValidator(catalog.DefaultCatalog())).StartRequest(ctx, connections.RequestInput{
		WorkspaceID: fixture.workspace.ID,
		Provider:    "example",
		Name:        "encrypted",
		Value:       &value,
	})
	if err != nil {
		t.Fatalf("start: %v", err)
	}

	raw, err := db.From(ctx).SelectOne[*string](ctx, "SELECT value FROM connection_requests WHERE id = ?", request.ID)
	if err != nil {
		t.Fatalf("raw select: %v", err)
	}
	if raw == nil || *raw == "" {
		t.Fatal("connection_requests.value is empty")
	}
	if strings.Contains(*raw, value) {
		t.Fatal("plaintext credential found in connection_requests.value")
	}

	reloaded, err := model.Find[models.ConnectionRequest](ctx, request.ID)
	if err != nil {
		t.Fatalf("reload: %v", err)
	}
	if reloaded.ValuePlain() != value {
		t.Fatal("Connection Request credential does not round-trip")
	}
}

// The scheduled expiry job clears the credential of an abandoned request.
//
// BDD connection-lifecycle.feature scenario 4: 排程工作結清過期 Request.
func TestExpireConnectionRequestsClearsValue(t *testing.T) {
	fixture := newConnectionLifecycle(t)
	ctx := fixture.client.Context()
	fixture.client.Freeze()

	value := "abandoned-secret"
	request, err := connections.NewConnectionService(credentials.NewCatalogCredentialValidator(catalog.DefaultCatalog())).StartRequest(ctx, connections.RequestInput{
		WorkspaceID: fixture.workspace.ID,
		Provider:    "example",
		Name:        "abandoned",
		Value:       &value,
	})
	if err != nil {
		t.Fatalf("start: %v", err)
	}

	fixture.client.Travel(16 * time.Minute)
	fixture.client.Attempt(jobs.ExpireConnectionRequests{}).AssertSucceeded()

	stored, err := model.Find[models.ConnectionRequest](ctx, request.ID)
	if err != nil {
		t.Fatalf("reload: %v", err)
	}
	if stored.Status != models.ConnectionRequestExpired || stored.Value != nil {
		t.Fatalf("request = %+v, want expired with a cleared value", stored)
	}
	raw, err := db.From(ctx).SelectOne[*string](ctx, "SELECT value FROM connection_requests WHERE id = ?", request.ID)
	if err != nil {
		t.Fatalf("raw select: %v", err)
	}
	if raw != nil {
		t.Fatalf("connection_requests.value = %q, want NULL", *raw)
	}
}

// Scenario: 過期或失敗的 Connection Request 不可再使用
func TestExpiredConnectionRequestCannotComplete(t *testing.T) {
	fixture := newConnectionLifecycle(t)
	ctx := fixture.client.Context()
	service := connections.NewConnectionService(credentials.NewCatalogCredentialValidator(catalog.DefaultCatalog()))

	value := "secret"
	request, err := service.StartRequest(ctx, connections.RequestInput{
		WorkspaceID: fixture.workspace.ID,
		Provider:    "example",
		Name:        "expired",
		Value:       &value,
	})
	if err != nil {
		t.Fatalf("start: %v", err)
	}

	if _, err := model.Query[models.ConnectionRequest]().WhereEq("id", request.ID).
		Update(ctx, db.Values{"expires_at": time.Now().Add(-time.Minute)}); err != nil {
		t.Fatalf("expire request: %v", err)
	}

	if _, _, err := service.CompleteRequest(ctx, fixture.workspace.ID, request.State); err != connections.ErrConnectionRequestExpired {
		t.Fatalf("complete err = %v, want ErrConnectionRequestExpired", err)
	}

	stored, err := model.Query[models.ConnectionRequest]().WhereEq("id", request.ID).First(ctx)
	if err != nil {
		t.Fatalf("read request: %v", err)
	}
	if stored.Status != models.ConnectionRequestExpired {
		t.Fatalf("status = %s, want expired", stored.Status)
	}

	count, err := model.Query[models.Connection]().
		Scope(models.ConnectionForWorkspace(fixture.workspace.ID)).
		WhereEq("name", "expired").Count(ctx)
	if err != nil {
		t.Fatalf("count: %v", err)
	}
	if count != 0 {
		t.Fatalf("connections named expired = %d, want none", count)
	}
}

// Scenario: 退役後憑證不可再用但稽核保留
func TestRetiredConnectionIsInactiveAndKeepsAudit(t *testing.T) {
	fixture := newConnectionLifecycle(t)
	ctx := fixture.client.Context()

	_, plain, err := runtime.IssueRuntimeToken(ctx, fixture.workspace.ID, runtime.IssueRuntimeTokenInput{Name: "agent"})
	if err != nil {
		t.Fatalf("issue token: %v", err)
	}
	fixture.client.Create(factories.Connection, func(c *models.Connection) {
		c.WorkspaceID = fixture.workspace.ID
		c.Provider = "example"
		c.Name = "runtime"
		c.AuthType = models.AuthNoAuth
	})

	retirement, err := connections.NewConnectionService(credentials.NewCatalogCredentialValidator(catalog.DefaultCatalog())).RetireConnection(ctx, fixture.workspace.ID, fixture.connection.ID, fixture.owner.ID, "rotated")
	if err != nil {
		t.Fatalf("retire: %v", err)
	}
	if retirement.Generation != 1 {
		t.Fatalf("generation = %d, want 1", retirement.Generation)
	}

	retired, err := model.Query[models.Connection]().WhereEq("id", fixture.connection.ID).First(ctx)
	if err != nil {
		t.Fatalf("read connection: %v", err)
	}
	if retired.Status != models.ConnectionRetired {
		t.Fatalf("status = %s, want retired", retired.Status)
	}

	resp := fixture.client.WithToken(plain).PostJSON("/v1/actions/example.echo", map[string]any{"connection": "default"})
	resp.AssertStatus(403)
	if !strings.Contains(resp.Body, "connection_inactive") {
		t.Fatalf("body = %s, want connection_inactive", resp.Body)
	}

	fixture.client.AssertDatabaseHas("connection_retirements", map[string]any{"id": retirement.ID, "retired_by": fixture.owner.ID})
}

// BDD connection-lifecycle.feature scenario 6: a Member without
// connections.write/connections.delete cannot update or retire.
func TestReaderMemberCannotUpdateOrRetire(t *testing.T) {
	fixture := newConnectionLifecycle(t)
	path := "/console/connections/" + itoa(fixture.connection.ID)

	fixture.client.ActingAs(&fixture.reader).
		PostJSON(path+"/credential", map[string]any{"revision": 1, "credentials": "x"}).AssertForbidden()
	fixture.client.ActingAs(&fixture.reader).Post(path+"/retire", nil).AssertForbidden()

	connection, err := model.Query[models.Connection]().WhereEq("id", fixture.connection.ID).First(fixture.client.Context())
	if err != nil {
		t.Fatalf("read connection: %v", err)
	}
	if connection.Revision != 1 || connection.Status != models.ConnectionActive {
		t.Fatalf("connection = %+v, want unchanged revision 1 active", connection)
	}
}

// BDD workspace-isolation.feature scenario 3: a non-member cannot reach a
// Workspace's Connections, and SuperAdmin status grants nothing.
func TestConnectionMutationsRequireWorkspaceMembership(t *testing.T) {
	fixture := newConnectionLifecycle(t)
	path := "/console/connections/" + itoa(fixture.connection.ID)

	stranger := fixture.client.Create(factories.User)
	admin := fixture.client.Create(factories.User, func(u *models.User) { u.IsSuperAdmin = true })

	for _, user := range []*models.User{&stranger, &admin} {
		browser := fixture.client.ActingAs(user)
		browser.Get("/console/connections").AssertNotFound()
		browser.PostJSON(path+"/credential", map[string]any{"revision": 1, "credentials": "x"}).AssertNotFound()
		browser.Post(path+"/retire", nil).AssertNotFound()
	}

	connection, err := model.Query[models.Connection]().WhereEq("id", fixture.connection.ID).First(fixture.client.Context())
	if err != nil {
		t.Fatalf("read connection: %v", err)
	}
	if connection.Revision != 1 || connection.Status != models.ConnectionActive {
		t.Fatalf("connection = %+v, want unchanged revision 1 active", connection)
	}
}

// Scenario Outline: 跨 Workspace 不可見
//
// BDD connection-lifecycle.feature scenario 7.
func TestConnectionResourcesAreIsolatedAcrossWorkspaces(t *testing.T) {
	fixture := newConnectionLifecycle(t)
	ctx := fixture.client.Context()
	service := connections.NewConnectionService(credentials.NewCatalogCredentialValidator(catalog.DefaultCatalog()))

	value := "secret"
	request, err := service.StartRequest(ctx, connections.RequestInput{WorkspaceID: fixture.workspace.ID, Provider: "example", Name: "isolation", Value: &value})
	if err != nil {
		t.Fatalf("start: %v", err)
	}
	if _, err := service.RetireConnection(ctx, fixture.workspace.ID, fixture.connection.ID, fixture.owner.ID, "isolation"); err != nil {
		t.Fatalf("retire: %v", err)
	}

	other := fixture.client.Create(factories.Workspace)
	if _, err := service.GetRequest(ctx, other.ID, request.State); err != connections.ErrConnectionRecordNotFound {
		t.Fatalf("request read err = %v, want not found", err)
	}
	if _, err := service.UpdateConnection(ctx, other.ID, fixture.connection.ID, 1, "x"); err != connections.ErrConnectionRecordNotFound {
		t.Fatalf("connection update err = %v, want not found", err)
	}
	retirements, err := service.ListRetirements(ctx, other.ID)
	if err != nil {
		t.Fatalf("list retirements: %v", err)
	}
	if len(retirements) != 0 {
		t.Fatalf("other workspace retirements = %d, want empty", len(retirements))
	}

	run := models.Run{WorkspaceID: fixture.workspace.ID, Provider: "example", Action: "example.echo", Kind: models.RunKindAction, Caller: models.CallerHTTP, Status: models.RunSuccess}
	if err := model.Create(ctx, &run); err != nil {
		t.Fatalf("create run: %v", err)
	}
	if err := service.ReferenceRunRevision(ctx, run.ID, fixture.connection.ID, 1); err != nil {
		t.Fatalf("reference revision: %v", err)
	}
	refs, err := model.Query[models.RunConnectionReference]().Scope(models.RunConnectionReferenceForWorkspace(other.ID)).Get(ctx)
	if err != nil {
		t.Fatalf("other references: %v", err)
	}
	if len(refs) != 0 {
		t.Fatalf("other workspace references = %d, want empty", len(refs))
	}
	own, err := model.Query[models.RunConnectionReference]().Scope(models.RunConnectionReferenceForWorkspace(fixture.workspace.ID)).Get(ctx)
	if err != nil {
		t.Fatalf("own references: %v", err)
	}
	if len(own) != 1 {
		t.Fatalf("own references = %d, want 1", len(own))
	}
}
