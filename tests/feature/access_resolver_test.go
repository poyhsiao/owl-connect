package feature_test

import (
	"testing"

	"go.laravel.com/model"

	"app/database/factories"
	"app/models"
	"app/services/workspace"
	"app/tests"
)

// The resolver memoizes one membership lookup per Workspace for the life of a
// request: a change in the database is invisible to it, while a fresh resolver
// sees the new state.
func TestAccessResolverMemoizesAccessPerWorkspace(t *testing.T) {
	client := tests.New(t)
	client.Seed("database")

	user := client.Create(factories.User)
	ws, err := workspace.ProvisionPersonalWorkspace(client.Context(), &user)
	if err != nil {
		t.Fatalf("provision: %v", err)
	}

	ctx := client.ActingAs(&user).Context()
	resolver := workspace.NewAccessResolver(ctx)

	first, ok, err := resolver.Access(ws.ID)
	if err != nil || !ok {
		t.Fatalf("first access ok=%v err=%v", ok, err)
	}

	member, err := model.Query[models.WorkspaceMember]().
		WhereEq("workspace_id", ws.ID).
		WhereEq("user_id", user.ID).
		First(ctx)
	if err != nil {
		t.Fatalf("membership: %v", err)
	}
	if err := model.Delete(ctx, &member); err != nil {
		t.Fatalf("delete membership: %v", err)
	}

	again, ok, err := resolver.Access(ws.ID)
	if err != nil || !ok {
		t.Fatalf("memoized access ok=%v err=%v", ok, err)
	}
	if again != first {
		t.Fatal("the same resolver must return the memoized access")
	}

	fresh := workspace.NewAccessResolver(ctx)
	if access, ok, err := fresh.Access(ws.ID); err != nil || ok || access != nil {
		t.Fatalf("fresh resolver access=%v ok=%v err=%v, want no access", access, ok, err)
	}
}

// AccessFor uses the request's resolver when present and otherwise loads
// directly, so code outside a request keeps working.
func TestAccessForWithoutResolverLoadsDirectly(t *testing.T) {
	client := tests.New(t)
	client.Seed("database")

	user := client.Create(factories.User)
	ws, err := workspace.ProvisionPersonalWorkspace(client.Context(), &user)
	if err != nil {
		t.Fatalf("provision: %v", err)
	}

	access, ok, err := workspace.AccessFor(client.Context(), &user, ws.ID)
	if err != nil || !ok {
		t.Fatalf("access ok=%v err=%v", ok, err)
	}
	if access.Workspace == nil || access.Workspace.ID != ws.ID {
		t.Fatalf("workspace = %v, want %d", access.Workspace, ws.ID)
	}
}
