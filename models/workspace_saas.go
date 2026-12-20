package models

import (
	"context"

	"go.laravel.com/model"
)

// WorkspaceSaas is the workspace-scoped view of hosted connections: only the
// Workspace's own SaaS Connections and Connection Requests. Deployment
// singletons (instance identity, managed project, OAuth sources) are
// deliberately absent, so a member of one Workspace can never observe them
// through this view (ADR-0012).
type WorkspaceSaas struct {
	Connections []Connection        `json:"connections"`
	Requests    []ConnectionRequest `json:"requests"`
}

// SaasForWorkspace reads the SaaS Connections and Connection Requests owned by
// one Workspace. Both queries are scoped by workspace_id; nothing from another
// Workspace or from the deployment-level tables can appear in the result.
func SaasForWorkspace(ctx context.Context, workspaceID int64) (WorkspaceSaas, error) {
	connections, err := model.Query[Connection]().
		Scope(ConnectionForWorkspace(workspaceID)).
		WhereEq("source", ConnectionSourceSaas).
		OrderBy("id").
		Get(ctx)
	if err != nil {
		return WorkspaceSaas{}, err
	}

	requests, err := model.Query[ConnectionRequest]().
		Scope(ConnectionRequestForWorkspace(workspaceID)).
		WhereEq("kind", ConnectionRequestSaas).
		OrderBy("id").
		Get(ctx)
	if err != nil {
		return WorkspaceSaas{}, err
	}

	return WorkspaceSaas{Connections: connections, Requests: requests}, nil
}
