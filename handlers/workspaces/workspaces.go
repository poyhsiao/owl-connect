package workspaces

import (
	"go.laravel.com/inertia"
	"go.laravel.com/model"
	"go.laravel.com/web"

	"app/models"
	"app/services"
)

// Switch sets the session's current workspace. Only member workspaces may
// be selected; anything else is a 404 so existence never leaks (ADR-0006).
func Switch(r *web.Request) *web.Response {
	workspace, err := model.FromRoute[models.Workspace](r, "workspace")
	if err != nil {
		return web.Fail(err)
	}

	user := models.CurrentUser(r.Context())
	if _, ok, err := services.LoadAccess(r, user, workspace.ID); err != nil {
		return web.Fail(err)
	} else if !ok {
		return web.Abort(404)
	}

	r.Session().Put(models.CurrentWorkspaceSessionKey, workspace.ID)

	inertia.Flash(r, "status", "Workspace switched.")

	return web.Back()
}
