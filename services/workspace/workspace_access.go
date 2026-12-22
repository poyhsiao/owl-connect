package workspace

import (
	"context"
	"errors"
	"sync"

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
		Scope(models.WorkspaceMemberForWorkspace(workspaceID)).
		WhereEq("user_id", user.ID).
		Exists(ctx)
	if err != nil {
		return nil, false, err
	}
	if !exists {
		return nil, false, nil
	}

	member, err := model.Query[models.WorkspaceMember]().
		Scope(models.WorkspaceMemberForWorkspace(workspaceID)).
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

type accessEntry struct {
	access *WorkspaceAccess
	ok     bool
	err    error
}

type accessLoader func(ctx context.Context, user *models.User, workspaceID int64) (*WorkspaceAccess, bool, error)

// AccessResolver memoizes workspace access lookups for one request. It is
// request-scoped by construction: create it in middleware, put it in that
// request's context, and never store it in the process-wide Services.
type AccessResolver struct {
	ctx     context.Context
	load    accessLoader
	mu      sync.Mutex
	entries map[int64]accessEntry
}

func NewAccessResolver(ctx context.Context) *AccessResolver {
	return &AccessResolver{ctx: ctx, load: LoadAccess, entries: make(map[int64]accessEntry)}
}

// Access returns the access for workspaceID, loading it with the request's
// authenticated user on first use. ok and errors are memoized too, so a denied
// or failed lookup is not retried within the request.
func (r *AccessResolver) Access(workspaceID int64) (*WorkspaceAccess, bool, error) {
	return r.access(models.CurrentUser(r.ctx), workspaceID)
}

func (r *AccessResolver) access(user *models.User, workspaceID int64) (*WorkspaceAccess, bool, error) {
	if entry, ok := r.entry(workspaceID); ok {
		return entry.access, entry.ok, entry.err
	}

	access, ok, err := r.load(r.ctx, user, workspaceID)

	r.mu.Lock()
	defer r.mu.Unlock()
	if entry, ok := r.entries[workspaceID]; ok {
		return entry.access, entry.ok, entry.err
	}
	r.entries[workspaceID] = accessEntry{access: access, ok: ok, err: err}
	return access, ok, err
}

func (r *AccessResolver) entry(workspaceID int64) (accessEntry, bool) {
	r.mu.Lock()
	defer r.mu.Unlock()
	entry, ok := r.entries[workspaceID]
	return entry, ok
}

// Current resolves the session workspace when the user is still a member,
// else the user's earliest membership (personal workspace first by creation
// order). It returns nil access when the user belongs to no workspace.
func (r *AccessResolver) Current(sessionWorkspaceID int64, user *models.User) (*WorkspaceAccess, error) {
	if user == nil {
		return nil, nil
	}

	if sessionWorkspaceID != 0 {
		access, ok, err := r.access(user, sessionWorkspaceID)
		if err != nil {
			return nil, err
		}
		if ok {
			return access, nil
		}
	}

	member, err := model.Query[models.WorkspaceMember]().
		WhereEq("user_id", user.ID).
		OrderBy("id").
		First(r.ctx)
	if err != nil {
		if isNotFound(err) {
			return nil, nil
		}
		return nil, err
	}

	access, ok, err := r.access(user, member.WorkspaceID)
	if err != nil || !ok {
		return nil, err
	}
	return access, nil
}

type accessResolverKey struct{}

// WithAccessResolver puts resolver in ctx for the rest of the request.
func WithAccessResolver(ctx context.Context, resolver *AccessResolver) context.Context {
	return context.WithValue(ctx, accessResolverKey{}, resolver)
}

func resolverFrom(ctx context.Context) *AccessResolver {
	if resolver, ok := ctx.Value(accessResolverKey{}).(*AccessResolver); ok {
		return resolver
	}
	return NewAccessResolver(ctx)
}

// AccessFor resolves workspace access through ctx's AccessResolver when one is
// present, and loads it directly otherwise.
func AccessFor(ctx context.Context, user *models.User, workspaceID int64) (*WorkspaceAccess, bool, error) {
	if resolver, ok := ctx.Value(accessResolverKey{}).(*AccessResolver); ok {
		return resolver.access(user, workspaceID)
	}
	return LoadAccess(ctx, user, workspaceID)
}

// CurrentAccess resolves the Workspace access the session is acting in.
// It returns nil when the user belongs to no Workspace.
func CurrentAccess(ctx context.Context, sessionWorkspaceID int64, user *models.User) (*WorkspaceAccess, error) {
	return resolverFrom(ctx).Current(sessionWorkspaceID, user)
}

// CurrentWorkspaceID resolves the workspace the session is acting in:
// the session choice when the user is still a member, else the user's
// earliest membership (personal workspace first by creation order).
// Returns 0 when the user belongs to no workspace.
func CurrentWorkspaceID(ctx context.Context, sessionWorkspaceID int64, user *models.User) (int64, error) {
	access, err := CurrentAccess(ctx, sessionWorkspaceID, user)
	if err != nil || access == nil || access.Workspace == nil {
		return 0, err
	}
	return access.Workspace.ID, nil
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
