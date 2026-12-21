package seeders

import (
	"context"
	"log"
	"time"

	"app/database/factories"
	"app/models"

	"go.laravel.com"
	"go.laravel.com/db"
	"go.laravel.com/hash"
	"go.laravel.com/model"
)

var All = []laravel.Seeder{
	{Name: "database", Run: database},
}

// database seeds permissions, the Test User, and its personal workspace
// with an Owner membership (idempotent).
func database(ctx context.Context) error {
	for _, p := range models.AllPermissions() {
		if _, _, err := model.FirstOrCreate[models.Permission](ctx, db.Values{"key": p.Key}, db.Values{"key": p.Key, "label": p.Label, "group": p.Group}); err != nil {
			log.Printf("seed permission %s: %v", p.Key, err)
		}
	}

	password, err := hash.Make(ctx, "password")
	if err != nil {
		return err
	}

	now := time.Now().UTC()
	user, _, err := model.FirstOrCreate[models.User](ctx, db.Values{"email": "test@example.com"}, db.Values{
		"name":              "Test User",
		"email":             "test@example.com",
		"password":          password,
		"status":            "active",
		"email_verified_at": now,
	})
	if err != nil {
		return err
	}

	if err := ensureTestWorkspace(ctx, &user); err != nil {
		log.Printf("seed workspace: %v", err)
	}

	return nil
}

func ensureTestWorkspace(ctx context.Context, user *models.User) error {
	members, err := model.Query[models.WorkspaceMember]().
		WhereEq("user_id", user.ID).Limit(1).Get(ctx)
	if err != nil {
		return err
	}
	if len(members) > 0 {
		return nil
	}

	ws := &models.Workspace{Name: user.Name + " Workspace", Slug: "test-user", Timezone: "UTC"}
	if err := model.Create(ctx, ws); err != nil {
		return err
	}

	if err := createTemplateRole(ctx, ws.ID, "Owner", true, nil); err != nil {
		return err
	}

	ownerRole, err := model.Query[models.Role]().Scope(models.ForWorkspace(ws.ID)).WhereEq("name", "Owner").First(ctx)
	if err != nil {
		return err
	}

	m := &models.WorkspaceMember{WorkspaceID: ws.ID, UserID: user.ID, RoleID: ownerRole.ID}
	return model.Create(ctx, m)
}

func createTemplateRole(ctx context.Context, workspaceID int64, name string, all bool, keys []string) error {
	role := &models.Role{WorkspaceID: workspaceID, Name: name, IsTemplate: all}
	if err := model.Create(ctx, role); err != nil {
		return err
	}

	perms, err := model.Query[models.Permission]().Get(ctx)
	if err != nil {
		return err
	}
	var ids []int64
	for _, p := range perms {
		if all {
			ids = append(ids, p.ID)
			continue
		}
		for _, k := range keys {
			if p.Key == k {
				ids = append(ids, p.ID)
				break
			}
		}
	}
	if len(ids) > 0 {
		if err := model.AttachTo(ctx, role, "permissions", ids...); err != nil {
			return err
		}
	}
	return nil
}

var _ = factories.User
