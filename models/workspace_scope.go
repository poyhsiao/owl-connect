package models

import (
	"context"

	"go.laravel.com/model"
)

// WorkspaceContext carries the active workspace for handler-side scoping.
type workspaceKey struct{}

// WithWorkspace stores the active workspace ID in ctx.
func WithWorkspace(ctx context.Context, workspaceID int64) context.Context {
	return context.WithValue(ctx, workspaceKey{}, workspaceID)
}

// WorkspaceIDFromContext returns the active workspace ID, or 0 when unset.
func WorkspaceIDFromContext(ctx context.Context) int64 {
	if v, ok := ctx.Value(workspaceKey{}).(int64); ok {
		return v
	}
	return 0
}

// ScopeWorkspace applies the workspace predicate to a typed query.
func ScopeWorkspace[T any](q *model.Builder[T], workspaceID int64) *model.Builder[T] {
	return q.WhereEq("workspace_id", workspaceID)
}
