package runtime

import (
	"context"
	"os"
	"strings"

	"app/models"
	"app/services/contract"
)

// Deployment policy environment variables. ADR-0003 requires configuration to
// arrive through the environment, so the outermost policy layer is deployed
// configuration rather than a database row. Values are comma-separated and
// support exact names, `service.*` prefixes and `*` (matchesRule).
const (
	EnvRuntimeAllowedActions  = "OWL_RUNTIME_ALLOWED_ACTIONS"
	EnvRuntimeBlockedActions  = "OWL_RUNTIME_BLOCKED_ACTIONS"
	EnvRuntimeAllowedProxies  = "OWL_RUNTIME_ALLOWED_PROXIES"
	EnvRuntimeBlockedProxies  = "OWL_RUNTIME_BLOCKED_PROXIES"
	EnvRuntimeAllowedTriggers = "OWL_RUNTIME_ALLOWED_TRIGGERS"
	EnvRuntimeBlockedTriggers = "OWL_RUNTIME_BLOCKED_TRIGGERS"
)

// scopeLayer is one layer's rules. Layers are evaluated in the documented
// order deployment → workspace policy → runtime token grant (GLOSSARY.md:
// Runtime Policy); any layer that blocks or fails its allowlist denies.
type scopeLayer struct {
	source             string
	allowedActions     []string
	blockedActions     []string
	allowedProxies     []string
	blockedProxies     []string
	allowedTriggers    []string
	blockedTriggers    []string
	allowedConnections []string
	blockedConnections []string
}

// Scope is one request's policy view, built from deployment, workspace
// and token rules.
type Scope struct {
	deployment scopeLayer
	workspace  scopeLayer
	token      scopeLayer
}

func envRules(name string) []string {
	return normalizeList(strings.Split(os.Getenv(name), ","))
}

// RuntimePolicyForWorkspace returns the workspace policy, or an empty policy
// when the workspace has not configured one.
func RuntimePolicyForWorkspace(ctx context.Context, workspaceID int64) (*models.RuntimePolicy, error) {
	return loadPolicy(ctx, workspaceID)
}

// ScopeFor loads the workspace policy and builds the token's policy scope. It
// is the policy API for packages above runtime (triggers, mcp).
func ScopeFor(ctx context.Context, token *models.RuntimeToken) (*Scope, error) {
	policy, err := loadPolicy(ctx, token.WorkspaceID)
	if err != nil {
		return nil, err
	}

	return newScope(policy, token), nil
}

func newScope(policy *models.RuntimePolicy, token *models.RuntimeToken) *Scope {
	return &Scope{
		deployment: scopeLayer{
			source:          "deployment policy",
			allowedActions:  envRules(EnvRuntimeAllowedActions),
			blockedActions:  envRules(EnvRuntimeBlockedActions),
			allowedProxies:  envRules(EnvRuntimeAllowedProxies),
			blockedProxies:  envRules(EnvRuntimeBlockedProxies),
			allowedTriggers: envRules(EnvRuntimeAllowedTriggers),
			blockedTriggers: envRules(EnvRuntimeBlockedTriggers),
		},
		workspace: scopeLayer{
			source:             "workspace policy",
			allowedActions:     policy.AllowedActions.V,
			blockedActions:     policy.BlockedActions.V,
			allowedProxies:     policy.AllowedProxies.V,
			blockedProxies:     policy.BlockedProxies.V,
			allowedTriggers:    policy.AllowedTriggers.V,
			blockedTriggers:    policy.BlockedTriggers.V,
			blockedConnections: policy.BlockedConnections.V,
		},
		token: scopeLayer{
			source:             "runtime token",
			allowedActions:     token.AllowedActions.V,
			allowedProxies:     token.AllowedProxies.V,
			allowedTriggers:    token.AllowedTriggers.V,
			allowedConnections: token.AllowedConnections.V,
		},
	}
}

func (s *Scope) allLayers() [3]scopeLayer {
	return [3]scopeLayer{s.deployment, s.workspace, s.token}
}

func (s *Scope) policyLayers() [2]scopeLayer {
	return [2]scopeLayer{s.deployment, s.workspace}
}

func (s *Scope) CheckAction(id string) error {
	for _, l := range s.allLayers() {
		if matchesRule(l.blockedActions, id) {
			return contract.Errorf(contract.ErrPolicyDenied, "Action %s is blocked by %s.", id, l.source)
		}
		if !allowedPass(l.allowedActions, id) {
			return contract.Errorf(contract.ErrPolicyDenied, "Action %s is not allowed by %s.", id, l.source)
		}
	}

	return nil
}

func (s *Scope) CheckProxy(service string) error {
	for _, l := range s.policyLayers() {
		if matchesRule(l.blockedProxies, service) {
			return contract.Errorf(contract.ErrPolicyDenied, "Proxy to %s is blocked by %s.", service, l.source)
		}
		if !allowedPass(l.allowedProxies, service) {
			return contract.Errorf(contract.ErrPolicyDenied, "Proxy to %s is not allowed by %s.", service, l.source)
		}
	}
	// A token without proxy grants cannot proxy anything (runtime-access BDD).
	if len(s.token.allowedProxies) == 0 || !matchesRule(s.token.allowedProxies, service) {
		return contract.Errorf(contract.ErrPolicyDenied, "Proxy to %s is not allowed for this token.", service)
	}

	return nil
}

func (s *Scope) CheckTrigger(id string) error {
	for _, l := range s.policyLayers() {
		if matchesRule(l.blockedTriggers, id) {
			return contract.Errorf(contract.ErrPolicyDenied, "Trigger %s is blocked by %s.", id, l.source)
		}
		if !allowedPass(l.allowedTriggers, id) {
			return contract.Errorf(contract.ErrPolicyDenied, "Trigger %s is not allowed by %s.", id, l.source)
		}
	}
	if len(s.token.allowedTriggers) == 0 {
		return contract.Errorf(contract.ErrPolicyDenied, "Token is not allowed to manage any trigger.")
	}
	if !matchesRule(s.token.allowedTriggers, id) {
		return contract.Errorf(contract.ErrPolicyDenied, "Trigger %s is not allowed for this token.", id)
	}

	return nil
}

func (s *Scope) CheckConnection(name string) error {
	for _, l := range s.allLayers() {
		if matchesRule(l.blockedConnections, name) {
			return contract.Errorf(contract.ErrPolicyDenied, "Connection %q is blocked by %s.", name, l.source)
		}
		if !allowedPass(l.allowedConnections, name) {
			return contract.Errorf(contract.ErrPolicyDenied, "Connection %q is not allowed by %s.", name, l.source)
		}
	}

	return nil
}
