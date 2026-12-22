package feature_test

import (
	"net/url"
	"testing"

	"app/database/factories"
	"app/models"
	"app/tests"

	"go.laravel.com/model"
)

// BDD registration-approval.feature scenarios 2, 5: approval activates the
// user, creates the personal Workspace with an Owner membership, and the
// in-app pending list stands in for email when SMTP is unset.
func TestSuperAdminCanListAndApprovePendingUser(t *testing.T) {
	client := tests.New(t)
	client.Seed("database") // permissions catalog for template roles

	admin := client.Create(factories.User, func(u *models.User) { u.IsSuperAdmin = true })
	pending := client.Create(factories.User.State(factories.Pending))

	adminClient := client.ActingAs(&admin)
	page := adminClient.Get("/admin/approvals").AssertOK().AssertInertia("admin/Approvals")
	// No SMTP in the test environment: the in-app pending list is the
	// notification channel.
	page.AssertProp("pendingUsers.0.id", pending.ID)

	adminClient.From("/admin/approvals").Post("/admin/approvals/"+itoa(pending.ID)+"/decide", url.Values{"decision": {"approve"}}).
		AssertRedirectBack()

	client.AssertDatabaseHas("users", map[string]any{"id": pending.ID, "status": "active"})
	client.AssertDatabaseHas("workspaces", map[string]any{"slug": slugOf(pending.Name)})
	client.AssertDatabaseHas("workspace_members", map[string]any{"user_id": pending.ID})
	membership, err := model.Query[models.WorkspaceMember]().WhereEq("user_id", pending.ID).With("role").First(client.Context())
	if err != nil {
		t.Fatalf("membership: %v", err)
	}
	if membership.Role == nil || membership.Role.Name != "Owner" || !membership.Role.IsTemplate {
		t.Fatalf("role = %+v, want the Owner template", membership.Role)
	}
	client.AssertDatabaseHas("roles", map[string]any{"name": "Owner", "is_template": true})
	client.AssertDatabaseHas("roles", map[string]any{"name": "Admin", "is_template": true})
	client.AssertDatabaseHas("roles", map[string]any{"name": "Member", "is_template": true})
	client.AssertDatabaseHas("roles", map[string]any{"name": "Viewer", "is_template": true})

	// The approved user can now sign in (fresh browser proves session gate).
	client.NewBrowser().Post("/login", url.Values{"email": {pending.Email}, "password": {"password"}}).
		AssertRedirect("/dashboard")
}

// BDD registration-approval.feature scenarios 3-4: a non-SuperAdmin cannot
// see the approvals page or approve anyone.
func TestNonSuperAdminCannotViewApprovals(t *testing.T) {
	client := tests.New(t)
	user := client.Create(factories.User)
	pending := client.Create(factories.User.State(factories.Pending))

	client.ActingAs(&user).Get("/admin/approvals").AssertForbidden()
	client.ActingAs(&user).From("/admin/approvals").
		Post("/admin/approvals/"+itoa(pending.ID)+"/decide", url.Values{"decision": {"approve"}}).
		AssertForbidden()
	client.AssertDatabaseHas("users", map[string]any{"id": pending.ID, "status": "pending"})
}

func TestSuperAdminRejectSuspendsPendingUser(t *testing.T) {
	client := tests.New(t)
	admin := client.Create(factories.User, func(u *models.User) { u.IsSuperAdmin = true })
	pending := client.Create(factories.User.State(factories.Pending))

	client.ActingAs(&admin).From("/admin/approvals").Post("/admin/approvals/"+itoa(pending.ID)+"/decide", url.Values{"decision": {"reject"}}).
		AssertRedirectBack()

	client.AssertDatabaseHas("users", map[string]any{"id": pending.ID, "status": "suspended"})
	client.AssertDatabaseEmpty("workspaces")
}

func TestGuestsCannotSeeApprovals(t *testing.T) {
	client := tests.New(t)
	client.Get("/admin/approvals").AssertRedirect("/login")
}
