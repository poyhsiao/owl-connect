package middleware

import (
	"go.laravel.com/auth"
	"go.laravel.com/web"

	"app/models"
	"app/policies"
	"app/services/workspace"
)

// WorkspaceScope is the request-scoped Workspace boundary of one web request.
// A guard resolves it once and every handler shares it instead of resolving
// the workspace and permission again.
type WorkspaceScope struct {
	Access *workspace.WorkspaceAccess
}

// WorkspaceID returns the scoped Workspace id, or 0 when there is no
// Workspace.
func (s *WorkspaceScope) WorkspaceID() int64 {
	if s == nil || s.Access == nil || s.Access.Workspace == nil {
		return 0
	}
	return s.Access.Workspace.ID
}

// GuardCurrent resolves the session's current Workspace and enforces
// permission on it. Landing pages pass requireWorkspace=false so a user who
// belongs to no Workspace still renders; writes pass true and a request
// without a Workspace is rejected with 404.
func GuardCurrent(r *web.Request, permission string, requireWorkspace bool) (*WorkspaceScope, *web.Response) {
	user := models.CurrentUser(r.Context())
	sessionWorkspaceID, _ := r.Session().Value[int64](models.CurrentWorkspaceSessionKey)
	access, err := workspace.CurrentAccess(r, sessionWorkspaceID, user)
	if err != nil {
		return nil, web.Fail(err)
	}
	if access == nil {
		if requireWorkspace {
			return nil, web.Abort(404)
		}
		return &WorkspaceScope{}, nil
	}
	if !access.HasPermission(permission) {
		return nil, web.Abort(403)
	}
	return &WorkspaceScope{Access: access}, nil
}

// GuardWorkspace resolves access to the Workspace named by the route and
// enforces permission on it through the workspace policy. Non-members are
// denied, never given implicit access by SuperAdmin status (ADR-0006/0007).
func GuardWorkspace(r *web.Request, workspaceID int64, permission string) (*WorkspaceScope, *web.Response) {
	user := models.CurrentUser(r.Context())
	if err := auth.AuthorizeFor(r, user, policies.HasPermissionInWorkspace(workspaceID, permission)); err != nil {
		return nil, web.Fail(err)
	}
	access, ok, err := workspace.AccessFor(r, user, workspaceID)
	if err != nil {
		return nil, web.Fail(err)
	}
	if !ok {
		return nil, web.Abort(403)
	}
	return &WorkspaceScope{Access: access}, nil
}
