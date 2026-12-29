package runtime

import (
	"context"
	"fmt"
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
	synthetic  bool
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
		synthetic: token.ID == 0,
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
			allowedConnections: policy.AllowedConnections.V,
			blockedConnections: policy.BlockedConnections.V,
		},
		token: scopeLayer{
			source:             "runtime token",
			allowedActions:     token.AllowedActions.V,
			blockedActions:     token.BlockedActions.V,
			allowedProxies:     token.AllowedProxies.V,
			allowedTriggers:    token.AllowedTriggers.V,
			allowedConnections: token.AllowedConnections.V,
		},
	}
}

func (s *Scope) allLayers() []scopeLayer {
	return []scopeLayer{s.deployment, s.workspace, s.token}
}

func (s *Scope) policyLayers() []scopeLayer {
	return []scopeLayer{s.deployment, s.workspace}
}

func (s *Scope) CheckAction(id string) error {
	d := s.decidePolicy("Action", id, id, s.allLayers(),
		func(l scopeLayer) []string { return l.allowedActions },
		func(l scopeLayer) []string { return l.blockedActions }, false, matchesRule)
	if !d.Allowed {
		return contract.Errorf(contract.ErrPolicyDenied, "%s", d.Message)
	}

	return nil
}

func (s *Scope) CheckProxy(service string) error {
	for _, l := range s.policyLayers() {
		if matchesProxyRule(l.blockedProxies, service) {
			return contract.Errorf(contract.ErrPolicyDenied, "Proxy to %s is blocked by %s.", service, l.source)
		}
		if len(l.allowedProxies) > 0 && !matchesProxyRule(l.allowedProxies, service) {
			return contract.Errorf(contract.ErrPolicyDenied, "Proxy to %s is not allowed by %s.", service, l.source)
		}
	}
	// A token without proxy grants cannot proxy anything (runtime-access BDD).
	if len(s.token.allowedProxies) == 0 || !matchesProxyRule(s.token.allowedProxies, service) {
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
	d := s.decidePolicy("Connection", fmt.Sprintf("%q", name), name, s.allLayers(),
		func(l scopeLayer) []string { return l.allowedConnections },
		func(l scopeLayer) []string { return l.blockedConnections }, false, matchesRule)
	if !d.Allowed {
		return contract.Errorf(contract.ErrPolicyDenied, "%s", d.Message)
	}

	return nil
}

// DecideAction evaluates an action id with layer-by-layer evidence and a
// specific denial code for discovery, guides and run audit.
func (s *Scope) DecideAction(id string) contract.PolicyDecision {
	return s.decidePolicy("Action", id, id, s.allLayers(),
		func(l scopeLayer) []string { return l.allowedActions },
		func(l scopeLayer) []string { return l.blockedActions }, false, matchesRule)
}

// DecideProxy evaluates proxy access to a service with evidence.
func (s *Scope) DecideProxy(service string) contract.PolicyDecision {
	return s.decidePolicy("Proxy", service, service, s.allLayers(),
		func(l scopeLayer) []string { return l.allowedProxies },
		func(l scopeLayer) []string { return l.blockedProxies }, true, matchesProxyRule)
}

// DecideTrigger evaluates trigger management access with evidence.
func (s *Scope) DecideTrigger(id string) contract.PolicyDecision {
	return s.decidePolicy("Trigger", id, id, s.allLayers(),
		func(l scopeLayer) []string { return l.allowedTriggers },
		func(l scopeLayer) []string { return l.blockedTriggers }, true, matchesRule)
}

// DecideConnection evaluates connection name access with evidence.
func (s *Scope) DecideConnection(name string) contract.PolicyDecision {
	return s.decidePolicy("Connection", name, name, s.allLayers(),
		func(l scopeLayer) []string { return l.allowedConnections },
		func(l scopeLayer) []string { return l.blockedConnections }, false, matchesRule)
}

// decidePolicy evaluates every layer in order. Synthetic JWT principals have
// no token grants, so deployment/workspace policy must explicitly allow the
// subject instead of defaulting to permit when no allowlist is configured.
func (s *Scope) decidePolicy(kind, label, subject string, layers []scopeLayer, allowed, blocked func(scopeLayer) []string, requireTokenGrant bool, match func([]string, string) bool) contract.PolicyDecision {
	checks := make([]contract.PolicyCheck, 0, len(layers))
	allowedByPolicy := false
	for _, l := range layers {
		if rule, ok := firstMatch(blocked(l), subject, match); ok {
			checks = append(checks, contract.PolicyCheck{Source: l.source, Outcome: "block_match", Rule: rule})
			return deniedDecision(strings.ToLower(kind)+"_blocked", fmt.Sprintf("%s %s is blocked by %s.", kind, label, l.source), checks)
		}
		rules := allowed(l)
		if rule, ok := firstMatch(rules, subject, match); ok {
			checks = append(checks, contract.PolicyCheck{Source: l.source, Outcome: "allow_match", Rule: rule})
			if l.source != s.token.source {
				allowedByPolicy = true
			}
		} else {
			checks = append(checks, contract.PolicyCheck{Source: l.source, Outcome: "allow_miss"})
			if s.synthetic && !requireTokenGrant && l.source != s.token.source && len(rules) == 0 {
				continue
			}
			if len(rules) > 0 || (requireTokenGrant && l.source == s.token.source) {
				return deniedDecision(strings.ToLower(kind)+"_not_allowed", fmt.Sprintf("%s %s is not allowed by %s.", kind, label, l.source), checks)
			}
		}
	}
	if s.synthetic && !requireTokenGrant && !allowedByPolicy {
		return deniedDecision(strings.ToLower(kind)+"_not_allowed", fmt.Sprintf("%s %s is not allowed by deployment or workspace policy.", kind, label), checks)
	}

	return contract.PolicyDecision{Allowed: true, Checks: checks}
}

func deniedDecision(code, message string, checks []contract.PolicyCheck) contract.PolicyDecision {
	return contract.PolicyDecision{Code: code, Message: message, Checks: checks}
}

func firstMatch(rules []string, subject string, match func([]string, string) bool) (string, bool) {
	for _, r := range rules {
		if match([]string{r}, subject) {
			return strings.TrimSpace(r), true
		}
	}
	return "", false
}
