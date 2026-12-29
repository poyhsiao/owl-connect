package feature_test

import (
	"testing"
	"time"

	"app/database/factories"
	"app/models"
	"app/services/catalog"
	"app/services/connections"
	"app/services/credentials"
	"app/services/runtime"
	"app/tests"

	"go.laravel.com/model"
)

// BDD workspace-isolation.feature scenario 1 (all Examples rows): every
// workspace-owned resource is invisible through another Workspace's scope.
func TestWorkspaceScopedQueriesHideOtherWorkspaceData(t *testing.T) {
	client := tests.New(t)
	client.Seed("database")
	ctx := client.Context()

	wsA := client.Create(factories.Workspace)
	wsB := client.Create(factories.Workspace)
	owner := client.Create(factories.User)

	connection := client.Create(factories.Connection, func(c *models.Connection) { c.WorkspaceID = wsA.ID })

	oauthApp := &models.OAuthApp{WorkspaceID: wsA.ID, Provider: "example", Name: "own"}
	oauthApp.SetSecret("oauth-secret")
	if err := model.Create(ctx, oauthApp); err != nil {
		t.Fatalf("oauth app: %v", err)
	}

	oauthState := &models.OAuthState{ID: "isolation-state", WorkspaceID: wsA.ID, Provider: "example", ConnectionName: "default", ConnectionRequestState: "isolation-state", ExpiresAt: time.Now().Add(time.Minute)}
	if err := model.Create(ctx, oauthState); err != nil {
		t.Fatalf("oauth state: %v", err)
	}

	if _, _, err := runtime.IssueRuntimeToken(ctx, wsA.ID, runtime.IssueRuntimeTokenInput{Name: "agent"}); err != nil {
		t.Fatalf("runtime token: %v", err)
	}

	run := &models.Run{WorkspaceID: wsA.ID, Provider: "example", Action: "example.echo", Kind: models.RunKindAction, Caller: models.CallerHTTP, Status: models.RunSuccess}
	if err := model.Create(ctx, run); err != nil {
		t.Fatalf("run: %v", err)
	}

	if err := model.Create(ctx, &models.RuntimePolicy{WorkspaceID: wsA.ID}); err != nil {
		t.Fatalf("runtime policy: %v", err)
	}

	if err := catalog.SetProviderPreference(ctx, wsA.ID, "example", false); err != nil {
		t.Fatalf("provider preference: %v", err)
	}

	value := "secret"
	if _, err := connections.NewConnectionService(credentials.NewCatalogCredentialValidator(catalog.DefaultCatalog())).StartRequest(ctx, connections.RequestInput{WorkspaceID: wsA.ID, Provider: "example", Name: "isolation", Value: &value}); err != nil {
		t.Fatalf("connection request: %v", err)
	}

	if _, err := connections.NewConnectionService(credentials.NewCatalogCredentialValidator(catalog.DefaultCatalog())).RetireConnection(ctx, wsA.ID, connection.ID, owner.ID, "isolation"); err != nil {
		t.Fatalf("retire connection: %v", err)
	}

	if err := connections.NewConnectionService(credentials.NewCatalogCredentialValidator(catalog.DefaultCatalog())).ReferenceRunRevision(ctx, run.ID, connection.ID, 1); err != nil {
		t.Fatalf("reference run revision: %v", err)
	}

	transit := &models.FileRecord{WorkspaceID: wsA.ID, Disk: "local", Path: "workspaces/" + itoa(wsA.ID) + "/note.txt", Filename: "note.txt", Size: 4, Status: "stored"}
	if err := model.Create(ctx, transit); err != nil {
		t.Fatalf("transit file: %v", err)
	}

	idempotency := &models.IdempotencyRecord{WorkspaceID: wsA.ID, Scope: "isolation", Key: "key", ExpiresAt: time.Now().Add(time.Hour)}
	if err := model.Create(ctx, idempotency); err != nil {
		t.Fatalf("idempotency record: %v", err)
	}

	role := &models.Role{WorkspaceID: wsA.ID, Name: "Isolation Role"}
	if err := model.Create(ctx, role); err != nil {
		t.Fatalf("role: %v", err)
	}
	permission, err := model.Query[models.Permission]().First(ctx)
	if err != nil {
		t.Fatalf("permission: %v", err)
	}
	if err := model.AttachTo(ctx, role, "permissions", permission.ID); err != nil {
		t.Fatalf("attach permission: %v", err)
	}

	member := &models.WorkspaceMember{WorkspaceID: wsA.ID, UserID: owner.ID, RoleID: role.ID}
	if err := model.Create(ctx, member); err != nil {
		t.Fatalf("workspace member: %v", err)
	}

	trigger := &models.Trigger{WorkspaceID: wsA.ID, Provider: "example", TriggerID: "isolation", Operation: models.TriggerRead, Status: models.TriggerActive}
	if err := model.Create(ctx, trigger); err != nil {
		t.Fatalf("trigger: %v", err)
	}

	resources := []struct {
		name  string
		count func(workspaceID int64) (int, error)
	}{
		{"Connection", func(id int64) (int, error) {
			return model.Query[models.Connection]().Scope(models.ConnectionForWorkspace(id)).Count(ctx)
		}},
		{"OAuth App", func(id int64) (int, error) {
			return model.Query[models.OAuthApp]().Scope(models.OAuthAppForWorkspace(id)).Count(ctx)
		}},
		{"OAuth State", func(id int64) (int, error) {
			return model.Query[models.OAuthState]().Scope(models.OAuthStateForWorkspace(id)).Count(ctx)
		}},
		{"Runtime Token", func(id int64) (int, error) {
			return model.Query[models.RuntimeToken]().Scope(models.TokenForWorkspace(id)).Count(ctx)
		}},
		{"Run", func(id int64) (int, error) {
			return model.Query[models.Run]().Scope(models.RunForWorkspace(id)).Count(ctx)
		}},
		{"Runtime Policy", func(id int64) (int, error) {
			return model.Query[models.RuntimePolicy]().Scope(models.RuntimePolicyForWorkspace(id)).Count(ctx)
		}},
		{"Provider Preference", func(id int64) (int, error) {
			return model.Query[models.ProviderPreference]().Scope(models.ProviderPreferenceForWorkspace(id)).Count(ctx)
		}},
		{"Idempotency Record", func(id int64) (int, error) {
			return model.Query[models.IdempotencyRecord]().Scope(models.IdempotencyRecordForWorkspace(id)).Count(ctx)
		}},
		{"Role", func(id int64) (int, error) {
			return model.Query[models.Role]().Scope(models.ForWorkspace(id)).Count(ctx)
		}},
		{"Permission", func(id int64) (int, error) {
			return model.Query[models.Permission]().Scope(models.PermissionForWorkspace(id)).Count(ctx)
		}},
		{"Workspace Member", func(id int64) (int, error) {
			return model.Query[models.WorkspaceMember]().Scope(models.WorkspaceMemberForWorkspace(id)).Count(ctx)
		}},
		{"Trigger", func(id int64) (int, error) {
			return model.Query[models.Trigger]().Scope(models.TriggerForWorkspace(id)).Count(ctx)
		}},
		{"Connection Request", func(id int64) (int, error) {
			return model.Query[models.ConnectionRequest]().Scope(models.ConnectionRequestForWorkspace(id)).Count(ctx)
		}},
		{"Connection Retirement", func(id int64) (int, error) {
			return model.Query[models.ConnectionRetirement]().Scope(models.ConnectionRetirementForWorkspace(id)).Count(ctx)
		}},
		{"Run Connection Reference", func(id int64) (int, error) {
			return model.Query[models.RunConnectionReference]().Scope(models.RunConnectionReferenceForWorkspace(id)).Count(ctx)
		}},
		{"Transit File", func(id int64) (int, error) {
			return model.Query[models.FileRecord]().Scope(models.FileForWorkspace(id)).Count(ctx)
		}},
	}

	for _, resource := range resources {
		t.Run(resource.name, func(t *testing.T) {
			own, err := resource.count(wsA.ID)
			if err != nil {
				t.Fatalf("count in owning workspace: %v", err)
			}
			if own == 0 {
				t.Fatalf("%s fixture missing from its own Workspace", resource.name)
			}
			foreign, err := resource.count(wsB.ID)
			if err != nil {
				t.Fatalf("count in other workspace: %v", err)
			}
			if foreign != 0 {
				t.Fatalf("%s visible from another Workspace: %d row(s)", resource.name, foreign)
			}
		})
	}
}
