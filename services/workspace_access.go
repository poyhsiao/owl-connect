package services

import (
	"context"
	"errors"

	"go.laravel.com/db"
	"go.laravel.com/model"

	"app/models"
)

// WorkspaceAccess is the per-request view of what a user may do inside one
// workspace. It is built from the user's membership in that workspace;
// platform SuperAdmin status grants nothing here (ADR-0006/0007).
type WorkspaceAccess struct {
	User       *models.User
	Workspace  *models.Workspace
	Membership *models.WorkspaceMember
	Role       *models.Role
}

// PermissionKeys returns the permission keys granted by the member's role.
func (a *WorkspaceAccess) PermissionKeys() []string {
	if a == nil || a.Role == nil {
		return nil
	}
	keys := make([]string, 0, len(a.Role.Permissions))
	for _, p := range a.Role.Permissions {
		keys = append(keys, p.Key)
	}
	return keys
}

// HasPermission reports whether the member's role grants key. Authorization
// is by permission, never by role name (BDD rbac.feature).
func (a *WorkspaceAccess) HasPermission(key string) bool {
	if a == nil || a.Role == nil {
		return false
	}
	return a.Role.HasPermission(key)
}

// LoadAccess loads the membership (with role + permissions and workspace)
// for user in workspaceID. ok is false when the user is not a member —
// including platform SuperAdmins (no implicit access).
func LoadAccess(ctx context.Context, user *models.User, workspaceID int64) (*WorkspaceAccess, bool, error) {
	if user == nil || workspaceID == 0 {
		return nil, false, nil
	}

	exists, err := model.Query[models.WorkspaceMember]().
		WhereEq("workspace_id", workspaceID).
		WhereEq("user_id", user.ID).
		Exists(ctx)
	if err != nil {
		return nil, false, err
	}
	if !exists {
		return nil, false, nil
	}

	member, err := model.Query[models.WorkspaceMember]().
		WhereEq("workspace_id", workspaceID).
		WhereEq("user_id", user.ID).
		With("role", "role.permissions", "workspace").
		First(ctx)
	if err != nil {
		if isNotFound(err) {
			return nil, false, nil
		}
		return nil, false, err
	}

	return &WorkspaceAccess{User: user, Workspace: member.Workspace, Membership: &member, Role: member.Role}, true, nil
}

// CurrentWorkspaceID resolves the workspace the session is acting in:
// the session choice when the user is still a member, else the user's
// earliest membership (personal workspace first by creation order).
// Returns 0 when the user belongs to no workspace.
func CurrentWorkspaceID(ctx context.Context, sessionWorkspaceID int64, user *models.User) (int64, error) {
	if user == nil {
		return 0, nil
	}

	if sessionWorkspaceID != 0 {
		if _, ok, err := LoadAccess(ctx, user, sessionWorkspaceID); err != nil {
			return 0, err
		} else if ok {
			return sessionWorkspaceID, nil
		}
	}

	member, err := model.Query[models.WorkspaceMember]().
		WhereEq("user_id", user.ID).
		OrderBy("id").
		First(ctx)
	if err != nil {
		if isNotFound(err) {
			return 0, nil
		}
		return 0, err
	}
	return member.WorkspaceID, nil
}

// ListWorkspaces returns every workspace the user belongs to (for the
// switcher), ordered by membership creation.
func ListWorkspaces(ctx context.Context, user *models.User) ([]models.Workspace, error) {
	if user == nil {
		return nil, nil
	}

	members, err := model.Query[models.WorkspaceMember]().
		WhereEq("user_id", user.ID).
		With("workspace").
		OrderBy("id").
		Get(ctx)
	if err != nil {
		return nil, err
	}

	workspaces := make([]models.Workspace, 0, len(members))
	for _, m := range members {
		if m.Workspace != nil {
			workspaces = append(workspaces, *m.Workspace)
		}
	}
	return workspaces, nil
}

func isNotFound(err error) bool {
	var notFound *db.NotFoundError
	return errors.As(err, &notFound)
}