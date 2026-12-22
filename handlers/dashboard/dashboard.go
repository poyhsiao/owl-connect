package dashboard

import (
	"go.laravel.com/inertia"
	"go.laravel.com/web"

	"app/models"
	"app/services/workspace"
)

// Show renders the authenticated home (route name: dashboard) with the
// current workspace, the user's workspace list (switcher), and the
// member's permission keys. A user with no workspace sees an empty state
// (e.g. a SuperAdmin who was never a member — by design, ADR-0007).
func Show(r *web.Request) *web.Response {
	user := models.CurrentUser(r.Context())

	var sessionWorkspaceID int64
	if id, ok := r.Session().Value[int64](models.CurrentWorkspaceSessionKey); ok {
		sessionWorkspaceID = id
	}

	workspaceID, err := workspace.CurrentWorkspaceID(r, sessionWorkspaceID, user)
	if err != nil {
		return web.Fail(err)
	}

	workspaces, err := workspace.ListWorkspaces(r, user)
	if err != nil {
		return web.Fail(err)
	}

	var current *models.Workspace
	var permissions []string
	if workspaceID != 0 {
		access, ok, err := workspace.AccessFor(r, user, workspaceID)
		if err != nil {
			return web.Fail(err)
		}
		if ok {
			current = access.Workspace
			permissions = access.PermissionKeys()
		}
	}

	return inertia.Render("Dashboard", inertia.Props{
		"user": user, "workspace": current, "workspaces": workspaces, "permissions": permissions,
	})
}
