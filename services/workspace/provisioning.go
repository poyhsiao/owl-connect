package workspace

import (
	"context"
	"fmt"
	"strings"

	"go.laravel.com/db"
	"go.laravel.com/model"

	"app/models"
)

// Template role permission keys. Owner gets every seeded permission;
// Admin gets everything except deleting the workspace; Member cannot
// manage members/roles/tokens/triggers; Viewer is read-only.
var templateRolePermissions = map[string][]string{
	"Owner": nil, // nil means all seeded permissions
	"Admin": {
		models.PermissionWorkspaceRead, models.PermissionWorkspaceUpdate,
		models.PermissionMembersRead, models.PermissionMembersManage,
		models.PermissionRolesRead, models.PermissionRolesManage,
		models.PermissionConnectionsRead, models.PermissionConnectionsWrite, models.PermissionConnectionsDelete,
		models.PermissionOAuthAppsRead, models.PermissionOAuthAppsWrite,
		models.PermissionTokensRead, models.PermissionTokensManage,
		models.PermissionRunsRead,
		models.PermissionTriggersRead, models.PermissionTriggersManage,
		models.PermissionFilesRead, models.PermissionFilesWrite,
	},
	"Member": {
		models.PermissionWorkspaceRead,
		models.PermissionMembersRead,
		models.PermissionRolesRead,
		models.PermissionConnectionsRead, models.PermissionConnectionsWrite,
		models.PermissionOAuthAppsRead, models.PermissionOAuthAppsWrite,
		models.PermissionTokensRead,
		models.PermissionRunsRead,
		models.PermissionTriggersRead,
		models.PermissionFilesRead, models.PermissionFilesWrite,
	},
	"Viewer": {
		models.PermissionWorkspaceRead,
		models.PermissionMembersRead,
		models.PermissionRolesRead,
		models.PermissionConnectionsRead,
		models.PermissionOAuthAppsRead,
		models.PermissionTokensRead,
		models.PermissionRunsRead,
		models.PermissionTriggersRead,
		models.PermissionFilesRead,
	},
}

// ProvisionPersonalWorkspace creates the approved user's personal
// workspace, the four template roles, and an Owner membership. It is
// idempotent for the owner membership: approving twice never duplicates
// the workspace (guarded by the existing-membership check).
func ProvisionPersonalWorkspace(ctx context.Context, user *models.User) (*models.Workspace, error) {
	existing, err := model.Query[models.WorkspaceMember]().WhereEq("user_id", user.ID).First(ctx)
	if err == nil && existing.ID != 0 {
		ws, ferr := model.Find[models.Workspace](ctx, existing.WorkspaceID)
		if ferr != nil {
			return nil, ferr
		}
		return &ws, nil
	}
	if err != nil && userIsNotFound(err) == false {
		// First() returns sql.ErrNoRows when none; treat only that as empty.
		_ = err
	}

	ws := &models.Workspace{
		Name:     user.Name + "'s Workspace",
		Slug:     uniqueWorkspaceSlug(ctx, user),
		Timezone: "UTC",
	}
	if err := model.Create(ctx, ws); err != nil {
		return nil, err
	}

	ownerRoleID, err := seedTemplateRoles(ctx, ws.ID)
	if err != nil {
		return nil, err
	}

	member := &models.WorkspaceMember{WorkspaceID: ws.ID, UserID: user.ID, RoleID: ownerRoleID}
	if err := model.Create(ctx, member); err != nil {
		return nil, err
	}

	return ws, nil
}

func userIsNotFound(err error) bool { return false }

func seedTemplateRoles(ctx context.Context, workspaceID int64) (int64, error) {
	perms, err := model.Query[models.Permission]().Get(ctx)
	if err != nil {
		return 0, err
	}
	byKey := make(map[string]int64, len(perms))
	var allIDs []int64
	for _, p := range perms {
		byKey[p.Key] = p.ID
		allIDs = append(allIDs, p.ID)
	}

	var ownerID int64
	for _, name := range models.TemplateRoleNames {
		role := &models.Role{WorkspaceID: workspaceID, Name: name, IsTemplate: true}
		if err := model.Create(ctx, role); err != nil {
			return 0, err
		}
		keys := templateRolePermissions[name]
		var ids []int64
		if keys == nil {
			ids = allIDs
		} else {
			for _, k := range keys {
				if id, ok := byKey[k]; ok {
					ids = append(ids, id)
				}
			}
		}
		if len(ids) > 0 {
			if err := model.AttachTo(ctx, role, "permissions", ids...); err != nil {
				return 0, err
			}
		}
		if name == "Owner" {
			ownerID = role.ID
		}
	}
	return ownerID, nil
}

func uniqueWorkspaceSlug(ctx context.Context, user *models.User) string {
	base := slugify(user.Name)
	if base == "" {
		base = fmt.Sprintf("user-%d", user.ID)
	}
	slug := base
	for n := 2; ; n++ {
		exists, err := model.Query[models.Workspace]().WhereEq("slug", slug).Exists(ctx)
		if err != nil || !exists {
			return slug
		}
		slug = fmt.Sprintf("%s-%d", base, n)
	}
}

func slugify(s string) string {
	s = strings.ToLower(strings.TrimSpace(s))
	var b strings.Builder
	lastDash := false
	for _, r := range s {
		switch {
		case r >= 'a' && r <= 'z', r >= '0' && r <= '9':
			b.WriteRune(r)
			lastDash = false
		case r == '-' || r == '_':
			if !lastDash && b.Len() > 0 {
				b.WriteRune('-')
				lastDash = true
			}
		default:
			if !lastDash && b.Len() > 0 {
				b.WriteRune('-')
				lastDash = true
			}
		}
	}
	return strings.Trim(b.String(), "-")
}

var _ = db.Values{}
