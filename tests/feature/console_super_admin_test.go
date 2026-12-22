package feature_test

import (
	"testing"

	"go.laravel.com/model"

	"app/database/factories"
	"app/models"
	"app/tests"

	"go.laravel.com/laraveltest"
)

func TestCreateSuperAdminCommandCreatesAnActiveSuperAdmin(t *testing.T) {
	client := tests.New(t)

	client.Command("user:create-super-admin --name=Root --email=Root@Example.com --password=secret-password").
		AssertSuccessful().
		AssertErrorOutputContains("Created SuperAdmin Root <root@example.com>")

	user, err := model.Query[models.User]().WhereEq("email", "root@example.com").First(client.Context())
	if err != nil {
		t.Fatalf("finding the created user: %v", err)
	}
	if !user.IsSuperAdmin {
		t.Fatal("the created user is not a SuperAdmin")
	}
	if user.Status != models.UserStatusActive {
		t.Fatalf("status = %q, want active", user.Status)
	}
}

func TestCreateSuperAdminCommandPromptsForMissingValues(t *testing.T) {
	client := tests.New(t)

	client.Command("user:create-super-admin",
		laraveltest.Answer("What is the SuperAdmin's name?", "Prompted"),
		laraveltest.Answer("What is their email address?", "prompted@example.com"),
		laraveltest.Answer("Choose a password", "another-secret"),
	).AssertSuccessful()

	exists, err := model.Query[models.User]().WhereEq("email", "prompted@example.com").Exists(client.Context())
	if err != nil {
		t.Fatalf("checking the created user: %v", err)
	}
	if !exists {
		t.Fatal("the prompted user was not created")
	}
}

func TestCreateSuperAdminCommandRefusesASecondSuperAdmin(t *testing.T) {
	client := tests.New(t)
	client.Create(factories.User, func(u *models.User) { u.IsSuperAdmin = true })

	client.Command("user:create-super-admin --name=Second --email=second@example.com --password=secret-password").
		AssertSuccessful().
		AssertErrorOutputContains("A SuperAdmin already exists")

	exists, err := model.Query[models.User]().WhereEq("email", "second@example.com").Exists(client.Context())
	if err != nil {
		t.Fatalf("checking the second user: %v", err)
	}
	if exists {
		t.Fatal("a second SuperAdmin was created without --force")
	}
}
