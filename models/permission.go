package models

import (
	"time"

	"go.laravel.com/db"
	"go.laravel.com/model"
)

// Permission is a named capability (key) within a workspace (ADR-0007/GLOSSARY).
type Permission struct {
	model.Model

	ID        int64     `json:"id"`
	Key       string    `json:"key"`
	Label     string    `json:"label"`
	Group     string    `json:"group"`
	CreatedAt time.Time `json:"created_at"`
	UpdatedAt time.Time `json:"updated_at"`
}

// Permission keys (workspace-scoped capabilities).
const (
	PermissionWorkspaceRead     = "workspace.read"
	PermissionWorkspaceUpdate   = "workspace.update"
	PermissionWorkspaceDelete   = "workspace.delete"
	PermissionMembersRead       = "members.read"
	PermissionMembersManage     = "members.manage"
	PermissionRolesRead         = "roles.read"
	PermissionRolesManage       = "roles.manage"
	PermissionConnectionsRead   = "connections.read"
	PermissionConnectionsWrite  = "connections.write"
	PermissionConnectionsDelete = "connections.delete"
	PermissionOAuthAppsRead     = "oauth_apps.read"
	PermissionOAuthAppsWrite    = "oauth_apps.write"
	PermissionTokensRead        = "tokens.read"
	PermissionTokensManage      = "tokens.manage"
	PermissionRunsRead          = "runs.read"
	PermissionTriggersRead      = "triggers.read"
	PermissionTriggersManage    = "triggers.manage"
	PermissionFilesRead         = "files.read"
	PermissionFilesWrite        = "files.write"
)

// PermissionForWorkspace scopes the shared permission catalog to the
// permissions granted to roles in a workspace.
func PermissionForWorkspace(workspaceID int64) func(q *model.Builder[Permission]) *model.Builder[Permission] {
	return func(q *model.Builder[Permission]) *model.Builder[Permission] {
		return q.WhereIn("id", db.Table("role_permission").
			Join("roles", "roles.id", "=", "role_permission.role_id").
			WhereEq("roles.workspace_id", workspaceID).
			Select("role_permission.permission_id"))
	}
}

// AllPermissions returns the canonical permission catalog for seeding.
func AllPermissions() []Permission {
	return []Permission{
		{Key: PermissionWorkspaceRead, Label: "Read workspace", Group: "workspace"},
		{Key: PermissionWorkspaceUpdate, Label: "Update workspace", Group: "workspace"},
		{Key: PermissionWorkspaceDelete, Label: "Delete workspace", Group: "workspace"},
		{Key: PermissionMembersRead, Label: "Read members", Group: "members"},
		{Key: PermissionMembersManage, Label: "Manage members", Group: "members"},
		{Key: PermissionRolesRead, Label: "Read roles", Group: "roles"},
		{Key: PermissionRolesManage, Label: "Manage roles", Group: "roles"},
		{Key: PermissionConnectionsRead, Label: "Read connections", Group: "connections"},
		{Key: PermissionConnectionsWrite, Label: "Write connections", Group: "connections"},
		{Key: PermissionConnectionsDelete, Label: "Delete connections", Group: "connections"},
		{Key: PermissionOAuthAppsRead, Label: "Read OAuth apps", Group: "oauth_apps"},
		{Key: PermissionOAuthAppsWrite, Label: "Write OAuth apps", Group: "oauth_apps"},
		{Key: PermissionTokensRead, Label: "Read runtime tokens", Group: "tokens"},
		{Key: PermissionTokensManage, Label: "Manage runtime tokens", Group: "tokens"},
		{Key: PermissionRunsRead, Label: "Read runs", Group: "runs"},
		{Key: PermissionTriggersRead, Label: "Read triggers", Group: "triggers"},
		{Key: PermissionTriggersManage, Label: "Manage triggers", Group: "triggers"},
		{Key: PermissionFilesRead, Label: "Read files", Group: "files"},
		{Key: PermissionFilesWrite, Label: "Write files", Group: "files"},
	}
}

// TemplateRoleNames are the default role templates seeded per workspace.
var TemplateRoleNames = []string{"Owner", "Admin", "Member", "Viewer"}
