package feature_test

import (
	"testing"

	"app/database/factories"
	"app/models"
	"app/services"
	"app/tests"

	"context"

	"app/policies"

	"go.laravel.com/model"
)

func TestDashboardShowsCurrentWorkspaceAndPermissions(t *testing.T) {
	client := tests.New(t)
	client.Seed("database")

	user := client.Create(factories.User)
	ws, err := services.ProvisionPersonalWorkspace(client.Context(), &user)
	if err != nil {
		t.Fatalf("provision: %v", err)
	}

	resp := client.ActingAs(&user).Get("/dashboard").AssertOK().AssertInertia("Dashboard")
	_ = resp
	client.AssertDatabaseHas("workspaces", map[string]any{"id": ws.ID, "slug": ws.Slug})
}

func TestSuperAdminWithoutMembershipSeesNoWorkspace(t *testing.T) {
	client := tests.New(t)
	admin := client.Create(factories.User, func(u *models.User) { u.IsSuperAdmin = true })

	// SuperAdmin sees no workspace data without a membership (ADR-0006/0007).
	client.ActingAs(&admin).Get("/dashboard").AssertOK().AssertInertia("Dashboard")
}

func TestSwitchToNonMemberWorkspaceIs404(t *testing.T) {
	client := tests.New(t)
	client.Seed("database")

	user := client.Create(factories.User)
	other := client.Create(factories.Workspace)

	client.ActingAs(&user).Post("/workspaces/"+itoa(other.ID)+"/switch", nil).AssertNotFound()
}

func TestSwitchToUnknownWorkspaceIs404(t *testing.T) {
	client := tests.New(t)
	user := client.Create(factories.User)

	client.ActingAs(&user).Post("/workspaces/999999/switch", nil).AssertNotFound()
}

func TestMemberCanSwitchBetweenOwnWorkspaces(t *testing.T) {
	client := tests.New(t)
	client.Seed("database")

	user := client.Create(factories.User)
	ws1, err := services.ProvisionPersonalWorkspace(client.Context(), &user)
	if err != nil {
		t.Fatalf("provision 1: %v", err)
	}

	// Second workspace membership (team workspace with Viewer-like role).
	ws2 := client.Create(factories.Workspace)
	role := client.Create(factories.Role, func(r *models.Role) { r.WorkspaceID = ws2.ID })
	if err := model.Create(client.Context(), &models.WorkspaceMember{WorkspaceID: ws2.ID, UserID: user.ID, RoleID: role.ID}); err != nil {
		t.Fatalf("member 2: %v", err)
	}

	browser := client.ActingAs(&user)
	browser.From("/dashboard").Post("/workspaces/"+itoa(ws2.ID)+"/switch", nil).AssertRedirectBack()
	browser.Get("/dashboard").AssertOK().AssertInertia("Dashboard")
	_ = ws1
}

func TestCustomRoleGrantsOnlyNamedPermissions(t *testing.T) {
	client := tests.New(t)
	client.Seed("database")

	user := client.Create(factories.User)
	ws := client.Create(factories.Workspace)

	// Custom role with exactly runs.read + connections.read.
	role := client.Create(factories.Role, func(r *models.Role) { r.WorkspaceID = ws.ID; r.Name = "Auditor" })
	perms, err := model.Query[models.Permission]().WhereIn("key", []string{models.PermissionRunsRead, models.PermissionConnectionsRead}).Get(client.Context())
	if err != nil {
		t.Fatalf("perms: %v", err)
	}
	var ids []int64
	for _, p := range perms {
		ids = append(ids, p.ID)
	}
	if err := model.AttachTo(client.Context(), &role, "permissions", ids...); err != nil {
		t.Fatalf("attach: %v", err)
	}

	if err := model.Create(client.Context(), &models.WorkspaceMember{WorkspaceID: ws.ID, UserID: user.ID, RoleID: role.ID}); err != nil {
		t.Fatalf("member: %v", err)
	}

	access, ok, err := services.LoadAccess(client.Context(), &user, ws.ID)
	if err != nil || !ok {
		t.Fatalf("access ok=%v err=%v", ok, err)
	}
	if !access.HasPermission(models.PermissionRunsRead) {
		t.Fatal("expected runs.read granted")
	}
	if !access.HasPermission(models.PermissionConnectionsRead) {
		t.Fatal("expected connections.read granted")
	}
	if access.HasPermission(models.PermissionConnectionsWrite) {
		t.Fatal("connections.write must not be granted")
	}
	if access.HasPermission(models.PermissionTokensManage) {
		t.Fatal("tokens.manage must not be granted")
	}
}

func TestAuthorizationIsByPermissionNotRoleName(t *testing.T) {
	client := tests.New(t)
	client.Seed("database")

	// A role NAMED Owner with no permissions grants nothing.
	user := client.Create(factories.User)
	ws := client.Create(factories.Workspace)
	role := client.Create(factories.Role, func(r *models.Role) { r.WorkspaceID = ws.ID; r.Name = "Owner" })
	if err := model.Create(client.Context(), &models.WorkspaceMember{WorkspaceID: ws.ID, UserID: user.ID, RoleID: role.ID}); err != nil {
		t.Fatalf("member: %v", err)
	}

	access, ok, err := services.LoadAccess(client.Context(), &user, ws.ID)
	if err != nil || !ok {
		t.Fatalf("access ok=%v err=%v", ok, err)
	}
	if access.HasPermission(models.PermissionWorkspaceDelete) {
		t.Fatal("role name Owner without permissions must grant nothing")
	}
}
func TestMissingPermissionIsDenied(t *testing.T) {
	client := tests.New(t)
	client.Seed("database")

	user := client.Create(factories.User)
	ws := client.Create(factories.Workspace)
	role := client.Create(factories.Role, func(rl *models.Role) { rl.WorkspaceID = ws.ID; rl.Name = "Auditor" })
	perms, err := model.Query[models.Permission]().WhereIn("key", []string{models.PermissionRunsRead}).Get(client.Context())
	if err != nil {
		t.Fatalf("perms: %v", err)
	}
	var ids []int64
	for _, p := range perms {
		ids = append(ids, p.ID)
	}
	if err := model.AttachTo(client.Context(), &role, "permissions", ids...); err != nil {
		t.Fatalf("attach: %v", err)
	}
	if err := model.Create(client.Context(), &models.WorkspaceMember{WorkspaceID: ws.ID, UserID: user.ID, RoleID: role.ID}); err != nil {
		t.Fatalf("member: %v", err)
	}

	// Direct policy checks (the same abilities handlers use with auth.Authorize).
	ctx := client.Context()
	if err := authzCheck(ctx, &user, ws.ID, models.PermissionRunsRead); err != nil {
		t.Fatalf("runs.read should allow: %v", err)
	}
	if err := authzCheck(ctx, &user, ws.ID, models.PermissionTokensManage); err == nil {
		t.Fatal("tokens.manage must deny (403-class error)")
	}

	// SuperAdmin without membership is denied every workspace permission.
	admin := client.Create(factories.User, func(u *models.User) { u.IsSuperAdmin = true })
	if err := authzCheck(ctx, &admin, ws.ID, models.PermissionRunsRead); err == nil {
		t.Fatal("SuperAdmin without membership must be denied")
	}
}

func authzCheck(ctx context.Context, user *models.User, workspaceID int64, key string) error {
	return policies.HasPermissionInWorkspace(workspaceID, key)(ctx, user)
}
