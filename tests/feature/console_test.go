package feature_test

import (
	"net/url"
	"strconv"
	"strings"
	"testing"
	"time"

	"app/database/factories"
	"app/models"
	"app/services/workspace"
	"app/tests"

	"go.laravel.com/db"
	"go.laravel.com/model"
)

// BDD console-i18n.feature scenarios 1-4: Console sections, timezone display,
// browser-suggested settings, and the i18n skeleton with English fallback.
func TestConsoleProvidesAllSectionsForMember(t *testing.T) {
	client := tests.New(t)
	client.Seed("database")

	user := client.Create(factories.User)
	ws, err := workspace.ProvisionPersonalWorkspace(client.Context(), &user)
	if err != nil {
		t.Fatalf("provision: %v", err)
	}

	browser := client.ActingAs(&user)
	for _, section := range []string{"overview", "providers", "oauth-apps", "actions", "runs", "access", "resources", "settings"} {
		page := browser.Get("/console/" + section).AssertOK().AssertInertia("console/Console")
		page.AssertProp("section", section)
		page.AssertProp("workspace.id", ws.ID)
	}

	// Approvals stays outside the Console and remains SuperAdmin-only.
	browser.Get("/admin/approvals").AssertForbidden()
}

func TestConsoleRendersRunTimeInWorkspaceTimezone(t *testing.T) {
	for _, tc := range []struct {
		name     string
		timezone string
		want     string
	}{
		{name: "taipei", timezone: "Asia/Taipei", want: "2026-01-02 11:04 CST"},
		{name: "utc", timezone: "", want: "2026-01-02 03:04 UTC"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			client := tests.New(t)
			client.Seed("database")

			user := client.Create(factories.User)
			ws, err := workspace.ProvisionPersonalWorkspace(client.Context(), &user)
			if err != nil {
				t.Fatalf("provision: %v", err)
			}
			if tc.timezone != "" {
				if err := model.Update(client.Context(), ws, db.Values{"timezone": tc.timezone}); err != nil {
					t.Fatalf("timezone: %v", err)
				}
			}

			created := time.Date(2026, 1, 2, 3, 4, 0, 0, time.UTC)
			run := &models.Run{WorkspaceID: ws.ID, Provider: "private-provider", Action: "private.action", Kind: models.RunKindAction, Caller: models.CallerHTTP, Status: models.RunSuccess, CreatedAt: created, UpdatedAt: created}
			if err := model.Create(client.Context(), run); err != nil {
				t.Fatalf("run: %v", err)
			}

			page := client.ActingAs(&user).Get("/console/runs").AssertOK().AssertInertia("console/Console")
			page.AssertProp("data.runs.0.createdAtLabel", tc.want)
		})

	}
}

func TestConsoleIsScopedToCurrentWorkspace(t *testing.T) {
	client := tests.New(t)
	client.Seed("database")

	user := client.Create(factories.User)
	_, err := workspace.ProvisionPersonalWorkspace(client.Context(), &user)
	if err != nil {
		t.Fatalf("provision: %v", err)
	}
	other := client.Create(factories.Workspace)
	created := time.Date(2026, 1, 2, 3, 4, 0, 0, time.UTC)
	run := &models.Run{WorkspaceID: other.ID, Provider: "secret-provider", Action: "secret.action", Kind: models.RunKindAction, Caller: models.CallerHTTP, Status: models.RunSuccess, CreatedAt: created, UpdatedAt: created}
	if err := model.Create(client.Context(), run); err != nil {
		t.Fatalf("run: %v", err)
	}

	page := client.ActingAs(&user).Get("/console/runs").AssertOK().AssertInertia("console/Console")
	page.AssertPropMissing("data.runs.0")

	admin := client.Create(factories.User, func(u *models.User) { u.IsSuperAdmin = true })
	page = client.ActingAs(&admin).Get("/console/runs").AssertOK().AssertInertia("console/Console")
	page.AssertProp("workspace", nil)
}

func TestConsoleI18nFallsBackToEnglish(t *testing.T) {
	client := tests.New(t)
	client.Seed("database")

	user := client.Create(factories.User)
	if _, err := workspace.ProvisionPersonalWorkspace(client.Context(), &user); err != nil {
		t.Fatalf("provision: %v", err)
	}

	english := client.ActingAs(&user).Get("/console/overview").AssertOK().AssertInertia("console/Console")
	english.AssertProp("locale", "en")
	if !strings.Contains(english.Body, "Overview") {
		t.Fatal("English strings are missing from the console page")
	}

	chinese := client.ActingAs(&user).Get("/console/overview?locale=zh-TW").AssertOK().AssertInertia("console/Console")
	chinese.AssertProp("locale", "zh-TW")
	if !strings.Contains(chinese.Body, "總覽") {
		t.Fatal("_translated strings are missing from the console page")
	}
	chinese.AssertPropMissing("unknown.translation.key")
}

func TestConsoleAccessManagementWritesThroughPermissions(t *testing.T) {
	client := tests.New(t)
	client.Seed("database")

	owner := client.Create(factories.User)
	ws, err := workspace.ProvisionPersonalWorkspace(client.Context(), &owner)
	if err != nil {
		t.Fatalf("provision: %v", err)
	}
	ownerRole, err := model.Query[models.Role]().WhereEq("workspace_id", ws.ID).WhereEq("name", "Owner").First(client.Context())
	if err != nil {
		t.Fatalf("owner role: %v", err)
	}

	invitee := client.Create(factories.User)
	browser := client.ActingAs(&owner)
	browser.Post("/console/members", url.Values{
		"email":   {invitee.Email},
		"role_id": {strconv.FormatInt(ownerRole.ID, 10)},
	}).AssertRedirect("/console/access")

	access, ok, err := workspace.LoadAccess(client.Context(), &invitee, ws.ID)
	if err != nil || !ok {
		t.Fatalf("invitee access ok=%v err=%v", ok, err)
	}
	if !access.HasPermission(models.PermissionRunsRead) {
		t.Fatal("invitee did not inherit the assigned role permissions")
	}

	runPerm, err := model.Query[models.Permission]().WhereEq("key", models.PermissionRunsRead).First(client.Context())
	if err != nil {
		t.Fatalf("permission: %v", err)
	}
	browser.Post("/console/roles", url.Values{
		"name":          {"Auditor"},
		"permissions[]": {strconv.FormatInt(runPerm.ID, 10)},
	}).AssertRedirect("/console/access")

	role, err := model.Query[models.Role]().WhereEq("workspace_id", ws.ID).WhereEq("name", "Auditor").With("permissions").First(client.Context())
	if err != nil {
		t.Fatalf("created role: %v", err)
	}
	if !role.HasPermission(models.PermissionRunsRead) || len(role.Permissions) != 1 {
		t.Fatalf("role permissions = %+v, want only runs.read", role.Permissions)
	}

	page := browser.Get("/console/access").AssertOK().AssertInertia("console/Console")
	if !strings.Contains(page.Body, "Auditor") {
		t.Fatal("created role is missing from the access page")
	}
}

func TestConsoleManagementRequiresNamedPermission(t *testing.T) {
	client := tests.New(t)
	client.Seed("database")

	user := client.Create(factories.User)
	ws := client.Create(factories.Workspace)
	role := client.Create(factories.Role, func(r *models.Role) { r.WorkspaceID = ws.ID })
	perm, err := model.Query[models.Permission]().WhereEq("key", models.PermissionRunsRead).First(client.Context())
	if err != nil {
		t.Fatalf("permission: %v", err)
	}
	if err := model.AttachTo(client.Context(), &role, "permissions", perm.ID); err != nil {
		t.Fatalf("attach: %v", err)
	}
	if err := model.Create(client.Context(), &models.WorkspaceMember{WorkspaceID: ws.ID, UserID: user.ID, RoleID: role.ID}); err != nil {
		t.Fatalf("member: %v", err)
	}

	browser := client.ActingAs(&user)
	browser.Get("/console/runs").AssertOK().AssertInertia("console/Console")
	browser.Get("/console/access").AssertForbidden()
	browser.Post("/console/members", url.Values{"email": {user.Email}, "role_id": {strconv.FormatInt(role.ID, 10)}}).AssertForbidden()
	browser.Post("/console/roles", url.Values{"name": {"Auditor"}, "permissions[]": {strconv.FormatInt(perm.ID, 10)}}).AssertForbidden()
	browser.Get("/console/settings").AssertForbidden()
}

func TestConsoleSettingsAdoptsBrowserSuggestionOnlyOnSubmit(t *testing.T) {
	client := tests.New(t)
	client.Seed("database")

	user := client.Create(factories.User)
	ws, err := workspace.ProvisionPersonalWorkspace(client.Context(), &user)
	if err != nil {
		t.Fatalf("provision: %v", err)
	}

	page := client.ActingAs(&user).Get("/console/settings").AssertOK().AssertInertia("console/Console")
	page.AssertProp("workspace.timezone", "UTC")

	client.ActingAs(&user).Post("/console/settings", url.Values{
		"timezone": {"Asia/Taipei"},
		"locale":   {"zh-TW"},
	}).AssertRedirect("/console/settings")

	client.AssertDatabaseHas("workspaces", map[string]any{"id": ws.ID, "timezone": "Asia/Taipei"})
	page = client.ActingAs(&user).Get("/console/settings?locale=zh-TW").AssertOK().AssertInertia("console/Console")
	page.AssertProp("workspace.timezone", "Asia/Taipei")
	if !strings.Contains(page.Body, "設定") {
		t.Fatal("settings page did not use the selected locale")
	}
}
