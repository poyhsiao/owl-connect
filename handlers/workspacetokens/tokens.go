package workspacetokens

import (
	"errors"

	"go.laravel.com/inertia"
	"go.laravel.com/model"
	"go.laravel.com/web"

	"app/middleware"
	"app/models"
	"app/services"
	"app/services/contract"
	"app/services/runtime"
)

// Index lists the workspace's runtime tokens (hashes only — plaintexts are
// never stored, ADR-0005). Requires tokens.read in the target workspace.
func Index(r *web.Request) *web.Response {
	workspace, err := model.FromRoute[models.Workspace](r, "workspace")
	if err != nil {
		return web.Fail(err)
	}

	scope, failure := middleware.GuardWorkspace(r, workspace.ID, models.PermissionTokensRead)
	if failure != nil {
		return failure
	}

	tokens, err := runtime.TokenScopeViews(r, scope.WorkspaceID())
	if err != nil {
		return web.Fail(err)
	}
	props, err := tokensPageProps(r, workspace, scope, tokens, nil, nil)
	if err != nil {
		return web.Fail(err)
	}

	return inertia.Render("workspaces/Tokens", props)
}

func tokensPageProps(
	r *web.Request,
	workspace models.Workspace,
	scope *middleware.WorkspaceScope,
	tokens []runtime.TokenScopeView,
	newToken *string,
	tokenID *int64,
) (inertia.Props, error) {
	connections, err := runtime.ConnectionOptionViews(r, scope.WorkspaceID())
	if err != nil {
		return nil, err
	}
	props := inertia.Props{
		"workspace":   workspace,
		"tokens":      tokens,
		"newToken":    nil,
		"providers":   runtime.PolicyProviderViewsForWorkspace(r, services.From(r).Catalog, scope.WorkspaceID()),
		"connections": connections,
		"canManage":   scope.Access.HasPermission(models.PermissionTokensManage),
	}
	if newToken != nil {
		props["newToken"] = *newToken
	}
	if tokenID != nil {
		props["tokenId"] = *tokenID
	}

	return props, nil
}

type issueInput struct {
	Name               string   `json:"name"`
	AllowedActions     []string `json:"allowed_actions"`
	BlockedActions     []string `json:"blocked_actions"`
	AllowedProxies     []string `json:"allowed_proxies"`
	AllowedTriggers    []string `json:"allowed_triggers"`
	AllowedConnections []string `json:"allowed_connections"`
}

func (f *issueInput) policyInput() runtime.PolicyInput {
	return runtime.PolicyInput{
		AllowedActions:     f.AllowedActions,
		BlockedActions:     f.BlockedActions,
		AllowedProxies:     f.AllowedProxies,
		AllowedTriggers:    f.AllowedTriggers,
		AllowedConnections: f.AllowedConnections,
	}
}

// Store issues a new runtime token for the workspace. The plaintext is
// rendered exactly once in this response (ADR-0005); afterwards only its
// SHA-256 hash exists. Requires tokens.manage.
func Store(r *web.Request) *web.Response {
	workspace, err := model.FromRoute[models.Workspace](r, "workspace")
	if err != nil {
		return web.Fail(err)
	}

	scope, failure := middleware.GuardWorkspace(r, workspace.ID, models.PermissionTokensManage)
	if failure != nil {
		return failure
	}

	input, err := r.Validate[issueInput]()
	if err != nil {
		return web.Fail(err)
	}
	if err := runtime.ValidatePolicyInput(input.policyInput()); err != nil {
		var re *contract.RuntimeError
		if errors.As(err, &re) {
			return web.Invalid("policy", re.Message)
		}
		return web.Fail(err)
	}

	token, plaintext, err := runtime.IssueRuntimeToken(r, scope.WorkspaceID(), runtime.IssueRuntimeTokenInput{
		Name:               input.Name,
		AllowedActions:     input.AllowedActions,
		BlockedActions:     input.BlockedActions,
		AllowedProxies:     input.AllowedProxies,
		AllowedTriggers:    input.AllowedTriggers,
		AllowedConnections: input.AllowedConnections,
	})
	if err != nil {
		return web.Fail(err)
	}

	tokens, err := runtime.TokenScopeViews(r, scope.WorkspaceID())
	if err != nil {
		return web.Fail(err)
	}
	props, err := tokensPageProps(r, workspace, scope, tokens, &plaintext, &token.ID)
	if err != nil {
		return web.Fail(err)
	}

	inertia.Flash(r, "status", "Runtime token created. Copy it now — it will not be shown again.")

	return inertia.Render("workspaces/Tokens", props)
}

// Revoke marks one workspace token revoked. Requires tokens.manage.
func Revoke(r *web.Request) *web.Response {
	workspace, err := model.FromRoute[models.Workspace](r, "workspace")
	if err != nil {
		return web.Fail(err)
	}

	scope, failure := middleware.GuardWorkspace(r, workspace.ID, models.PermissionTokensManage)
	if failure != nil {
		return failure
	}

	tokenID, err := r.PathInt("token")
	if err != nil {
		return web.Fail(err)
	}

	if err := runtime.RevokeRuntimeToken(r, scope.WorkspaceID(), tokenID); err != nil {
		return web.Fail(err)
	}

	inertia.Flash(r, "status", "Runtime token revoked.")

	return web.Back()
}
