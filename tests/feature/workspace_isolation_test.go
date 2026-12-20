package feature_test

import (
	"testing"

	"app/database/factories"
	"app/models"
	"app/services"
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

	if _, _, err := services.IssueRuntimeToken(ctx, wsA.ID, services.IssueRuntimeTokenInput{Name: "agent"}); err != nil {
		t.Fatalf("runtime token: %v", err)
	}

	run := &models.Run{WorkspaceID: wsA.ID, Provider: "example", Action: "example.echo", Kind: models.RunKindAction, Caller: models.CallerHTTP, Status: models.RunSuccess}
	if err := model.Create(ctx, run); err != nil {
		t.Fatalf("run: %v", err)
	}

	if err := model.Create(ctx, &models.RuntimePolicy{WorkspaceID: wsA.ID}); err != nil {
		t.Fatalf("runtime policy: %v", err)
	}

	if err := services.SetProviderPreference(ctx, wsA.ID, "example", false); err != nil {
		t.Fatalf("provider preference: %v", err)
	}

	value := "secret"
	if _, err := services.NewConnectionService().StartRequest(ctx, services.RequestInput{WorkspaceID: wsA.ID, Provider: "example", Name: "isolation", Value: &value}); err != nil {
		t.Fatalf("connection request: %v", err)
	}

	if _, err := services.NewConnectionService().RetireConnection(ctx, wsA.ID, connection.ID, owner.ID, "isolation"); err != nil {
		t.Fatalf("retire connection: %v", err)
	}

	if err := services.NewConnectionService().ReferenceRunRevision(ctx, run.ID, connection.ID, 1); err != nil {
		t.Fatalf("reference run revision: %v", err)
	}

	transit := &models.FileRecord{WorkspaceID: wsA.ID, Disk: "local", Path: "workspaces/" + itoa(wsA.ID) + "/note.txt", Filename: "note.txt", Size: 4, Status: "stored"}
	if err := model.Create(ctx, transit); err != nil {
		t.Fatalf("transit file: %v", err)
	}

	resources := []struct {
		name  string
		count func(workspaceID int64) (int, error)
	}{
		{"Connection", func(id int64) (int, error) {
			return model.Query[models.Connection]().Scope(models.ConnectionForWorkspace(id)).Count(ctx)
		}},
		{"OAuth App", func(id int64) (int, error) {
			return model.Query[models.OAuthApp]().WhereEq("workspace_id", id).Count(ctx)
		}},
		{"Runtime Token", func(id int64) (int, error) {
			return model.Query[models.RuntimeToken]().Scope(models.TokenForWorkspace(id)).Count(ctx)
		}},
		{"Run", func(id int64) (int, error) {
			return model.Query[models.Run]().Scope(models.RunForWorkspace(id)).Count(ctx)
		}},
		{"Runtime Policy", func(id int64) (int, error) {
			return models.ScopeWorkspace(model.Query[models.RuntimePolicy](), id).Count(ctx)
		}},
		{"Provider Preference", func(id int64) (int, error) {
			return models.ScopeWorkspace(model.Query[models.ProviderPreference](), id).Count(ctx)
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
