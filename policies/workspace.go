package policies

import (
	"context"

	"go.laravel.com/auth"

	"app/models"
	"app/services/workspace"
)

// HasPermissionInWorkspace allows user when their membership role in
// workspaceID grants permission key. Non-members — including platform
// SuperAdmins — are denied (ADR-0006: SuperAdmin never sees workspace
// data without a membership).
func HasPermissionInWorkspace(workspaceID int64, key string) auth.Ability[models.User] {
	return func(ctx context.Context, user *models.User) error {
		access, ok, err := workspace.AccessFor(ctx, user, workspaceID)
		if err != nil {
			return err
		}
		if !ok {
			return auth.Allow(false)
		}
		return auth.Allow(access.HasPermission(key))
	}
}

// IsMemberOfWorkspace allows user when they belong to workspaceID at all
// (any role). Used to gate workspace-scoped reads that then apply
// finer permission checks inside handlers.
func IsMemberOfWorkspace(workspaceID int64) auth.Ability[models.User] {
	return func(ctx context.Context, user *models.User) error {
		_, ok, err := workspace.AccessFor(ctx, user, workspaceID)
		if err != nil {
			return err
		}
		return auth.Allow(ok)
	}
}
