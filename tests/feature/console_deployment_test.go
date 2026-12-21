// BDD console-i18n.feature scenario 5.
package feature_test

import (
	"testing"

	"app/database/factories"
	"app/models"
	"app/tests"

	"go.laravel.com/model"
)

// Instance Identity is deployment-level data: only a platform SuperAdmin sees
// it on the Deployment page, and it is gone from Workspace settings.
func TestConsoleDeploymentShowsInstanceIdentityOnlyToSuperAdmin(t *testing.T) {
	client := tests.New(t)
	client.Seed("database")
	ctx := client.Context()

	if err := model.Create(ctx, &models.InstanceIdentity{ID: 1, InstanceID: "instance-1"}); err != nil {
		t.Fatalf("create instance identity: %v", err)
	}

	admin := client.Create(factories.User, func(u *models.User) { u.IsSuperAdmin = true })
	page := client.ActingAs(&admin).Get("/console/deployment").AssertOK().AssertInertia("console/Console")
	page.AssertProp("section", "deployment")
	page.AssertProp("isSuperAdmin", true)
	page.AssertProp("data.instanceIdentity.instance_id", "instance-1")

	user := client.Create(factories.User)
	client.ActingAs(&user).Get("/console/deployment").AssertForbidden()
}
