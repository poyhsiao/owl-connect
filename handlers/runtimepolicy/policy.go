package runtimepolicy

import (
	"errors"
	"net/http"
	"strconv"

	"go.laravel.com/db"
	"go.laravel.com/model"
	"go.laravel.com/web"

	"app/middleware"
	"app/models"
	"app/services/contract"
	runtimesvc "app/services/runtime"
)

// Update handles POST /workspaces/{workspace}/policy. Runtime tokens cannot
// edit policy; this route requires a signed-in user with tokens.manage.
func Update(r *web.Request) *web.Response {
	workspace, err := model.FromRoute[models.Workspace](r, "workspace")
	if err != nil {
		return policyFail(err)
	}
	scope, failure := middleware.GuardWorkspace(r, workspace.ID, models.PermissionTokensManage)
	if failure != nil {
		return failure
	}
	var input runtimesvc.PolicyInput
	if err := r.JSONInto(&input); err != nil {
		return policyFail(&contract.RuntimeError{Code: "invalid_input", Status: http.StatusUnprocessableEntity, Message: "Invalid JSON body."})
	}
	policy, err := runtimesvc.UpdateWorkspacePolicy(r, scope.WorkspaceID(), input)
	if err != nil {
		return policyFail(err)
	}

	return web.JSON(runtimesvc.PolicyRulesFromModel(policy))
}

// UpdateTokenGrants handles POST /workspaces/{workspace}/tokens/{token}/grants.
func UpdateTokenGrants(r *web.Request) *web.Response {
	workspace, err := model.FromRoute[models.Workspace](r, "workspace")
	if err != nil {
		return policyFail(err)
	}
	scope, failure := middleware.GuardWorkspace(r, workspace.ID, models.PermissionTokensManage)
	if failure != nil {
		return failure
	}
	tokenID, err := strconv.ParseInt(r.PathValue("token"), 10, 64)
	if err != nil {
		return policyFail(&contract.RuntimeError{Code: "invalid_input", Status: http.StatusNotFound, Message: "Token not found."})
	}
	var input runtimesvc.TokenGrantInput
	if err := r.JSONInto(&input); err != nil {
		return policyFail(&contract.RuntimeError{Code: "invalid_input", Status: http.StatusUnprocessableEntity, Message: "Invalid JSON body."})
	}
	token, err := runtimesvc.UpdateTokenGrants(r, scope.WorkspaceID(), tokenID, input)
	if err != nil {
		return policyFail(err)
	}

	return web.JSON(map[string]any{
		"id":                 token.ID,
		"name":               token.Name,
		"allowedActions":     token.AllowedActions.V,
		"blockedActions":     token.BlockedActions.V,
		"allowedProxies":     token.AllowedProxies.V,
		"allowedTriggers":    token.AllowedTriggers.V,
		"allowedConnections": token.AllowedConnections.V,
	})
}

// ReadAPI handles GET /api/runtime-policy with a runtime token (read-only).
func ReadAPI(r *web.Request) *web.Response {
	token := r.User[models.RuntimeToken]()
	policy, err := runtimesvc.RuntimePolicyForWorkspace(r, token.WorkspaceID)
	if err != nil {
		return policyFail(err)
	}

	return web.JSON(map[string]any{
		"allowedActions":     policy.AllowedActions.V,
		"blockedActions":     policy.BlockedActions.V,
		"allowedProxies":     policy.AllowedProxies.V,
		"blockedProxies":     policy.BlockedProxies.V,
		"allowedTriggers":    policy.AllowedTriggers.V,
		"blockedTriggers":    policy.BlockedTriggers.V,
		"blockedConnections": policy.BlockedConnections.V,
	})
}

func policyFail(err error) *web.Response {
	var re *contract.RuntimeError
	if errors.As(err, &re) {
		resp := web.JSON(map[string]any{"errorCode": re.Code, "error": re.Message})
		resp.Status = re.Status
		return resp
	}
	var notFound *db.NotFoundError
	if errors.As(err, &notFound) {
		return web.Abort(http.StatusNotFound)
	}

	return web.Fail(err)
}
