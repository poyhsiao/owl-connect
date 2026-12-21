// BDD console-i18n.feature scenario 5.
package feature_test

import (
	"testing"

	"app/database/factories"
	"app/models"
	"app/services"
	"app/tests"

	"go.laravel.com/model"
)

// The Settings page shows only the SaaS configuration this Workspace uses,
// and the instance identity only to a platform SuperAdmin.
func TestConsoleSettingsScopesSaasConfigurationToWorkspace(t *testing.T) {
	client := tests.New(t)
	client.Seed("database")
	ctx := client.Context()

	user := client.Create(factories.User)
	workspace, err := services.ProvisionPersonalWorkspace(ctx, &user)
	if err != nil {
		t.Fatalf("provision: %v", err)
	}
	other := client.Create(factories.Workspace)
	for _, connection := range []struct {
		workspaceID int64
		provider    string
		project     string
	}{
		{workspace.ID, "example", "mp-mine"},
		{other.ID, "other", "mp-other"},
	} {
		client.Create(factories.Connection, func(c *models.Connection) {
			c.WorkspaceID = connection.workspaceID
			c.Provider = connection.provider
			c.Name = "hosted"
			c.Source = models.ConnectionSourceSaas
			c.ManagedProjectID = new(connection.project)
		})
	}
	project := models.ManagedProject{ID: 1, ManagedProjectID: "mp-mine", ProjectID: "project-mine", BaseURL: "https://saas.example"}
	project.SetValue("project-key")
	if err := model.Create(ctx, &project); err != nil {
		t.Fatalf("create managed project: %v", err)
	}
	for _, source := range []models.OAuthSource{
		{ID: "example", ManagedProjectID: "mp-mine", ProviderConfigID: "pc-mine"},
		{ID: "other", ManagedProjectID: "mp-other", ProviderConfigID: "pc-other"},
	} {
		if err := model.Create(ctx, &source); err != nil {
			t.Fatalf("create oauth source: %v", err)
		}
	}
	if err := model.Create(ctx, &models.InstanceIdentity{ID: 1, InstanceID: "instance-1"}); err != nil {
		t.Fatalf("create instance identity: %v", err)
	}

	page := client.ActingAs(&user).Get("/console/settings").AssertOK().AssertInertia("console/Console")
	page.AssertPropCount("data.managedProjects", 1)
	page.AssertProp("data.managedProjects.0.managed_project_id", "mp-mine")
	page.AssertPropCount("data.oauthSources", 1)
	page.AssertProp("data.oauthSources.0.service", "example")
	page.AssertProp("data.isSuperAdmin", false)
	page.AssertPropMissing("data.instanceIdentity")

	// Workspace 乙 must not see 甲's managed project or OAuth source.
	otherUser := client.Create(factories.User)
	memberWithRole(t, client, other.ID, otherUser.ID, allPermissions(t, client))
	page = client.ActingAs(&otherUser).Get("/console/settings").AssertOK()
	page.AssertPropCount("data.managedProjects", 0)
	page.AssertPropCount("data.oauthSources", 1)
	page.AssertProp("data.oauthSources.0.service", "other")

	user.IsSuperAdmin = true
	if err := model.Save(ctx, &user); err != nil {
		t.Fatalf("save super admin: %v", err)
	}
	page = client.ActingAs(&user).Get("/console/settings").AssertOK()
	page.AssertProp("data.isSuperAdmin", true)
	page.AssertProp("data.instanceIdentity.instance_id", "instance-1")
}
