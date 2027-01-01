package runtime

import (
	"context"
	"time"

	"go.laravel.com/model"

	"app/models"
	"app/services/catalog"
)

// PolicyRulesView is the JSON shape of a policy layer or token grant shared
// by the Console editor, the policy write routes and the runtime API.
type PolicyRulesView struct {
	AllowedActions     []string `json:"allowedActions"`
	BlockedActions     []string `json:"blockedActions"`
	AllowedProxies     []string `json:"allowedProxies"`
	BlockedProxies     []string `json:"blockedProxies"`
	AllowedTriggers    []string `json:"allowedTriggers"`
	BlockedTriggers    []string `json:"blockedTriggers"`
	AllowedConnections []string `json:"allowedConnections"`
	BlockedConnections []string `json:"blockedConnections"`
}

// PolicyRulesFromModel renders a workspace policy for JSON clients.
func PolicyRulesFromModel(policy *models.RuntimePolicy) PolicyRulesView {
	return PolicyRulesView{
		AllowedActions:     nonNil(policy.AllowedActions.V),
		BlockedActions:     nonNil(policy.BlockedActions.V),
		AllowedProxies:     nonNil(policy.AllowedProxies.V),
		BlockedProxies:     nonNil(policy.BlockedProxies.V),
		AllowedTriggers:    nonNil(policy.AllowedTriggers.V),
		BlockedTriggers:    nonNil(policy.BlockedTriggers.V),
		AllowedConnections: nonNil(policy.AllowedConnections.V),
		BlockedConnections: nonNil(policy.BlockedConnections.V),
	}
}

// PolicyRulesFromInput renders policy rules for JSON clients.
func PolicyRulesFromInput(in PolicyInput) PolicyRulesView {
	return PolicyRulesView{
		AllowedActions:     nonNil(in.AllowedActions),
		BlockedActions:     nonNil(in.BlockedActions),
		AllowedProxies:     nonNil(in.AllowedProxies),
		BlockedProxies:     nonNil(in.BlockedProxies),
		AllowedTriggers:    nonNil(in.AllowedTriggers),
		BlockedTriggers:    nonNil(in.BlockedTriggers),
		AllowedConnections: nonNil(in.AllowedConnections),
		BlockedConnections: nonNil(in.BlockedConnections),
	}
}

// DeploymentPolicyRules returns the deployment-layer rules configured through
// environment variables.
func DeploymentPolicyRules() PolicyInput {
	return PolicyInput{
		AllowedActions:  envRules(EnvRuntimeAllowedActions),
		BlockedActions:  envRules(EnvRuntimeBlockedActions),
		AllowedProxies:  envRules(EnvRuntimeAllowedProxies),
		BlockedProxies:  envRules(EnvRuntimeBlockedProxies),
		AllowedTriggers: envRules(EnvRuntimeAllowedTriggers),
		BlockedTriggers: envRules(EnvRuntimeBlockedTriggers),
	}
}

// TokenScopeView is one runtime token with its editable grant lists.
type TokenScopeView struct {
	ID                 int64      `json:"id"`
	Name               string     `json:"name"`
	TokenPrefix        string     `json:"tokenPrefix"`
	Revoked            bool       `json:"revoked"`
	AllowedActions     []string   `json:"allowedActions"`
	BlockedActions     []string   `json:"blockedActions"`
	AllowedProxies     []string   `json:"allowedProxies"`
	AllowedTriggers    []string   `json:"allowedTriggers"`
	AllowedConnections []string   `json:"allowedConnections"`
	CreatedAt          time.Time  `json:"createdAt"`
	LastUsedAt         *time.Time `json:"lastUsedAt,omitempty"`
	RevokedAt          *time.Time `json:"revokedAt,omitempty"`
}

// TokenScopeViews lists a workspace's runtime tokens with their grant lists.
func TokenScopeViews(ctx context.Context, workspaceID int64) ([]TokenScopeView, error) {
	tokens, err := model.Query[models.RuntimeToken]().
		Scope(models.TokenForWorkspace(workspaceID)).
		OrderBy("id").
		Get(ctx)
	if err != nil {
		return nil, err
	}
	views := make([]TokenScopeView, 0, len(tokens))
	for _, token := range tokens {
		views = append(views, TokenScopeView{
			ID:                 token.ID,
			Name:               token.Name,
			TokenPrefix:        token.TokenPrefix,
			Revoked:            token.IsRevoked(),
			AllowedActions:     nonNil(token.AllowedActions.V),
			BlockedActions:     nonNil(token.BlockedActions.V),
			AllowedProxies:     nonNil(token.AllowedProxies.V),
			AllowedTriggers:    nonNil(token.AllowedTriggers.V),
			AllowedConnections: nonNil(token.AllowedConnections.V),
			CreatedAt:          token.CreatedAt,
			LastUsedAt:         token.LastUsedAt,
			RevokedAt:          token.RevokedAt,
		})
	}

	return views, nil
}

// PolicyProviderView is the compact provider shape used by Console policy
// editors and the policy tester (no schemas or credential metadata).
type PolicyProviderView struct {
	Service     string             `json:"service"`
	DisplayName string             `json:"displayName"`
	Actions     []PolicyActionView `json:"actions"`
}

// PolicyActionView is one action id offered as a policy rule candidate.
type PolicyActionView struct {
	ID   string `json:"id"`
	Name string `json:"name"`
}

// PolicyProviderViewsForWorkspace compacts the providers enabled for a
// workspace for policy UIs.
func PolicyProviderViewsForWorkspace(ctx context.Context, cat *catalog.Catalog, workspaceID int64) []PolicyProviderView {
	if cat == nil {
		return []PolicyProviderView{}
	}
	return PolicyProviderViews(cat, cat.EnabledProviders(ctx, workspaceID))
}

// PolicyProviderViews compacts the enabled catalog providers for policy UIs.
func PolicyProviderViews(cat *catalog.Catalog, enabled map[string]bool) []PolicyProviderView {
	if cat == nil {
		return []PolicyProviderView{}
	}
	all := cat.Providers()
	views := make([]PolicyProviderView, 0, len(enabled))
	for _, provider := range all {
		if enabled != nil && !enabled[provider.Service] {
			continue
		}
		actions := make([]PolicyActionView, 0, len(provider.Actions))
		for _, action := range provider.Actions {
			actions = append(actions, PolicyActionView{ID: action.ID, Name: action.Name})
		}
		views = append(views, PolicyProviderView{
			Service:     provider.Service,
			DisplayName: provider.DisplayName,
			Actions:     actions,
		})
	}

	return views
}

// ConnectionOptionView is one workspace connection name offered to token
// connection grants.
type ConnectionOptionView struct {
	Name     string `json:"name"`
	Provider string `json:"provider"`
	Status   string `json:"status"`
}

// ConnectionOptionViews lists the workspace's non-retired connection names.
func ConnectionOptionViews(ctx context.Context, workspaceID int64) ([]ConnectionOptionView, error) {
	rows, err := model.Query[models.Connection]().
		Scope(models.ConnectionForWorkspace(workspaceID)).
		OrderBy("id").
		Get(ctx)
	if err != nil {
		return nil, err
	}
	views := make([]ConnectionOptionView, 0, len(rows))
	for _, row := range rows {
		if row.Status == models.ConnectionRetired {
			continue
		}
		views = append(views, ConnectionOptionView{
			Name:     row.Name,
			Provider: row.Provider,
			Status:   string(row.Status),
		})
	}

	return views, nil
}
