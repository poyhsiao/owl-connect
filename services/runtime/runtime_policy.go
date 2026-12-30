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

// policyKind is the single vocabulary for one rule kind: its name, rule
// accessors, matcher, grant requirement and write-time shape grammar.
type policyKind struct {
	name              string
	allowed           func(scopeLayer) []string
	blocked           func(scopeLayer) []string
	match             func([]string, string) bool
	requireTokenGrant bool
	validateShape     func(string) error
}

var policyKinds = map[string]policyKind{
	"action": {
		name:          "Action",
		allowed:       func(l scopeLayer) []string { return l.allowedActions },
		blocked:       func(l scopeLayer) []string { return l.blockedActions },
		match:         matchesRule,
		validateShape: validateActionRuleShape,
	},
	"proxy": {
		name:              "Proxy",
		allowed:           func(l scopeLayer) []string { return l.allowedProxies },
		blocked:           func(l scopeLayer) []string { return l.blockedProxies },
		match:             matchesProxyRule,
		requireTokenGrant: true,
		validateShape:     validateServiceRuleShape("proxy"),
	},
	"trigger": {
		name:              "Trigger",
		allowed:           func(l scopeLayer) []string { return l.allowedTriggers },
		blocked:           func(l scopeLayer) []string { return l.blockedTriggers },
		match:             matchesRule,
		requireTokenGrant: true,
		validateShape:     validateServiceRuleShape("trigger"),
	},
	"connection": {
		name:          "Connection",
		allowed:       func(l scopeLayer) []string { return l.allowedConnections },
		blocked:       func(l scopeLayer) []string { return l.blockedConnections },
		match:         matchesRule,
		validateShape: validateConnectionRuleShape,
	},
}

func (s *Scope) allLayers() []scopeLayer {
	return []scopeLayer{s.deployment, s.workspace, s.token}
}

func (s *Scope) check(kind string, label, subject string) error {
	d := s.decide(kind, label, subject)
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
	return s.decide("connection", name, name)
}

// decide evaluates every layer in order. Synthetic JWT principals have no
// token grants, so deployment/workspace policy must explicitly allow the
// subject instead of defaulting to permit when no allowlist is configured.
func (s *Scope) decide(kind, label, subject string) contract.PolicyDecision {
	pk := policyKinds[kind]
	layers := s.allLayers()
	checks := make([]contract.PolicyCheck, 0, len(layers))
	allowedByPolicy := false
	for _, l := range layers {
		if rule, ok := firstMatch(pk.blocked(l), subject, pk.match); ok {
			checks = append(checks, contract.PolicyCheck{Source: l.source, Outcome: "block_match", Rule: rule})
			return deniedDecision(kind+"_blocked", fmt.Sprintf("%s %s is blocked by %s.", pk.name, label, l.source), checks)
		}
		rules := pk.allowed(l)
		if rule, ok := firstMatch(rules, subject, pk.match); ok {
			checks = append(checks, contract.PolicyCheck{Source: l.source, Outcome: "allow_match", Rule: rule})
			if l.source != s.token.source {
				allowedByPolicy = true
			}
		} else {
			checks = append(checks, contract.PolicyCheck{Source: l.source, Outcome: "allow_miss"})
			if s.synthetic && !pk.requireTokenGrant && l.source != s.token.source && len(rules) == 0 {
				continue
			}
			if len(rules) > 0 || (pk.requireTokenGrant && l.source == s.token.source) {
				return deniedDecision(kind+"_not_allowed", fmt.Sprintf("%s %s is not allowed by %s.", pk.name, label, l.source), checks)
			}
		}
	}
	if s.synthetic && !pk.requireTokenGrant && !allowedByPolicy {
		return deniedDecision(kind+"_not_allowed", fmt.Sprintf("%s %s is not allowed by deployment or workspace policy.", pk.name, label), checks)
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
