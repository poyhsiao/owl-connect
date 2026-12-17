package workspacetokens

import (
	"go.laravel.com/auth"
	"go.laravel.com/inertia"
	"go.laravel.com/model"
	"go.laravel.com/web"

	"app/models"
	"app/policies"
	"app/services"
)

// Index lists the workspace's runtime tokens (hashes only — plaintexts are
// never stored, ADR-0005). Requires tokens.read in the target workspace.
func Index(r *web.Request) *web.Response {
	workspace, err := model.FromRoute[models.Workspace](r, "workspace")
	if err != nil {
		return web.Fail(err)
	}

	if err := auth.Authorize(r, policies.HasPermissionInWorkspace(workspace.ID, models.PermissionTokensRead)); err != nil {
		return web.Fail(err)
	}

	tokens, err := model.Query[models.RuntimeToken]().
		Scope(models.TokenForWorkspace(workspace.ID)).
		OrderBy("id").
		Get(r)
	if err != nil {
		return web.Fail(err)
	}

	return inertia.Render("workspaces/Tokens", inertia.Props{
		"workspace": workspace, "tokens": tokens, "newToken": nil,
	})
}

type issueInput struct {
	Name               string   `json:"name"`
	AllowedActions     []string `json:"allowed_actions"`
	AllowedProxies     []string `json:"allowed_proxies"`
	AllowedTriggers    []string `json:"allowed_triggers"`
	AllowedConnections []string `json:"allowed_connections"`
}

// Store issues a new runtime token for the workspace. The plaintext is
// rendered exactly once in this response (ADR-0005); afterwards only its
// SHA-256 hash exists. Requires tokens.manage.
func Store(r *web.Request) *web.Response {
	workspace, err := model.FromRoute[models.Workspace](r, "workspace")
	if err != nil {
		return web.Fail(err)
	}

	if err := auth.Authorize(r, policies.HasPermissionInWorkspace(workspace.ID, models.PermissionTokensManage)); err != nil {
		return web.Fail(err)
	}

	input, err := r.Validate[issueInput]()
	if err != nil {
		return web.Fail(err)
	}

	token, plaintext, err := services.IssueRuntimeToken(r, workspace.ID, services.IssueRuntimeTokenInput{
		Name:               input.Name,
		AllowedActions:     input.AllowedActions,
		AllowedProxies:     input.AllowedProxies,
		AllowedTriggers:    input.AllowedTriggers,
		AllowedConnections: input.AllowedConnections,
	})
	if err != nil {
		return web.Fail(err)
	}

	tokens, err := model.Query[models.RuntimeToken]().
		Scope(models.TokenForWorkspace(workspace.ID)).
		OrderBy("id").
		Get(r)
	if err != nil {
		return web.Fail(err)
	}

	inertia.Flash(r, "status", "Runtime token created. Copy it now — it will not be shown again.")

	return inertia.Render("workspaces/Tokens", inertia.Props{
		"workspace": workspace, "tokens": tokens, "newToken": plaintext, "tokenId": token.ID,
	})
}

// Revoke marks one workspace token revoked. Requires tokens.manage.
func Revoke(r *web.Request) *web.Response {
	workspace, err := model.FromRoute[models.Workspace](r, "workspace")
	if err != nil {
		return web.Fail(err)
	}

	if err := auth.Authorize(r, policies.HasPermissionInWorkspace(workspace.ID, models.PermissionTokensManage)); err != nil {
		return web.Fail(err)
	}

	token, err := model.FromRoute[models.RuntimeToken](r, "token")
	if err != nil {
		return web.Fail(err)
	}

	if token.WorkspaceID != workspace.ID {
		return web.Abort(404)
	}

	if err := services.RevokeRuntimeToken(r, workspace.ID, token.ID); err != nil {
		return web.Fail(err)
	}

	inertia.Flash(r, "status", "Runtime token revoked.")

	return web.Back()
}
