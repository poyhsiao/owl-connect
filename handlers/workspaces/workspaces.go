package workspaces

import (
	"go.laravel.com/inertia"
	"go.laravel.com/model"
	"go.laravel.com/web"

	"app/models"
	"app/services/workspace"
)

// Switch sets the session's current workspace. Only member workspaces may
// be selected; anything else is a 404 so existence never leaks (ADR-0006).
func Switch(r *web.Request) *web.Response {
	ws, err := model.FromRoute[models.Workspace](r, "workspace")
	if err != nil {
		return web.Fail(err)
	}

	user := models.CurrentUser(r.Context())
	if _, ok, err := workspace.AccessFor(r, user, ws.ID); err != nil {
		return web.Fail(err)
	} else if !ok {
		return web.Abort(404)
	}

	r.Session().Put(models.CurrentWorkspaceSessionKey, ws.ID)

	inertia.Flash(r, "status", "Workspace switched.")

	return web.Back()
}
