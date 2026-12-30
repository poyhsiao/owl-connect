package runtime

import (
	"context"
	"net/http"
	"strings"
	"unicode/utf8"

	"go.laravel.com/db"
	"go.laravel.com/model"

	"app/models"
	"app/services/contract"
)

const (
	maxPolicyRules     = 128
	maxPolicyRuleBytes = 256
)

// PolicyInput is one complete replacement of a workspace policy or a token's
// grant lists. Nil slices clear the corresponding list.
type PolicyInput struct {
	AllowedActions     []string `json:"allowedActions"`
	BlockedActions     []string `json:"blockedActions"`
	AllowedProxies     []string `json:"allowedProxies"`
	BlockedProxies     []string `json:"blockedProxies"`
	AllowedTriggers    []string `json:"allowedTriggers"`
	BlockedTriggers    []string `json:"blockedTriggers"`
	AllowedConnections []string `json:"allowedConnections"`
	BlockedConnections []string `json:"blockedConnections"`
}

// TokenGrantInput is the editable subset of a runtime token's policy grants.
type TokenGrantInput struct {
	AllowedActions     []string `json:"allowedActions"`
	BlockedActions     []string `json:"blockedActions"`
	AllowedProxies     []string `json:"allowedProxies"`
	AllowedTriggers    []string `json:"allowedTriggers"`
	AllowedConnections []string `json:"allowedConnections"`
}

// ValidatePolicyInput validates every rule list before it is persisted.
func ValidatePolicyInput(in PolicyInput) error {
	for _, list := range []struct {
		kind  string
		rules []string
	}{
		{"action", in.AllowedActions}, {"action", in.BlockedActions},
		{"proxy", in.AllowedProxies}, {"proxy", in.BlockedProxies},
		{"trigger", in.AllowedTriggers}, {"trigger", in.BlockedTriggers},
		{"connection", in.AllowedConnections}, {"connection", in.BlockedConnections},
	} {
		if err := ValidatePolicyRules(list.kind, list.rules); err != nil {
			return err
		}
	}

	return nil
}

// ValidateTokenGrantInput validates a runtime token's grant lists.
func ValidateTokenGrantInput(in TokenGrantInput) error {
	return ValidatePolicyInput(PolicyInput{
		AllowedActions:     in.AllowedActions,
		BlockedActions:     in.BlockedActions,
		AllowedProxies:     in.AllowedProxies,
		AllowedTriggers:    in.AllowedTriggers,
		AllowedConnections: in.AllowedConnections,
	})
}

// ValidatePolicyRules checks rule count, bytes, whitespace, duplicates and
// shape for one kind of policy rule.
func ValidatePolicyRules(kind string, rules []string) error {
	policyKind, ok := policyKinds[kind]
	if !ok {
		return invalidPolicyInput("unknown policy rule kind " + kind)
	}
	if len(rules) > maxPolicyRules {
		return invalidPolicyInput("too many rules (max 128)")
	}
	seen := make(map[string]bool, len(rules))
	for _, raw := range rules {
		rule := strings.TrimSpace(raw)
		if rule == "" || rule != raw || len(rule) > maxPolicyRuleBytes || !utf8.ValidString(rule) {
			return invalidPolicyInput("policy rules must be non-empty, at most 256 bytes and contain no surrounding whitespace")
		}
		if seen[rule] {
			return invalidPolicyInput("duplicate policy rule " + rule)
		}
		seen[rule] = true
		if strings.ContainsAny(rule, " \t\r\n") {
			return invalidPolicyInput("policy rules cannot contain whitespace")
		}
		if err := policyKind.validateShape(rule); err != nil {
			return err
		}
	}

	return nil
}

func validateActionRuleShape(rule string) error {
	if rule == "*" {
		return nil
	}
	parts := strings.Split(rule, ".")
	if len(parts) < 2 {
		return invalidPolicyInput("action rules must be * or dot-separated segments with * only as the final segment")
	}
	for i, part := range parts {
		if part == "" || (strings.Contains(part, "*") && !(i == len(parts)-1 && part == "*")) {
			return invalidPolicyInput("action rules must be * or dot-separated segments with * only as the final segment")
		}
	}

	return nil
}

func validateServiceRuleShape(kind string) func(string) error {
	return func(rule string) error {
		if rule == "*" || (strings.HasSuffix(rule, ".*") && !strings.Contains(strings.TrimSuffix(rule, ".*"), "*")) {
			return nil
		}
		if strings.Contains(rule, "*") {
			return invalidPolicyInput(kind + " rules only allow * or <service>.* wildcards")
		}

		return nil
	}
}

func validateConnectionRuleShape(rule string) error {
	if rule != "*" && !validConnectionName(rule) {
		return invalidPolicyInput("connection rules must be * or a valid connection name")
	}

	return nil
}

func validConnectionName(name string) bool {
	if name == "" || len(name) > 64 {
		return false
	}
	for i, r := range name {
		letter := (r >= 'a' && r <= 'z') || (r >= 'A' && r <= 'Z')
		digit := r >= '0' && r <= '9'
		if i == 0 && !letter && !digit {
			return false
		}
		if !letter && !digit && r != '_' && r != '-' {
			return false
		}
	}
	return true
}

func invalidPolicyInput(message string) error {
	return &contract.RuntimeError{Code: "invalid_input", Status: http.StatusUnprocessableEntity, Message: message}
}

// UpdateWorkspacePolicy replaces one workspace's runtime policy rules.
// Deployment-layer environment rules are untouched (ADR-0003).
func UpdateWorkspacePolicy(ctx context.Context, workspaceID int64, in PolicyInput) (*models.RuntimePolicy, error) {
	if err := ValidatePolicyInput(in); err != nil {
		return nil, err
	}
	values := db.Values{
		"allowed_actions":     db.NewJSON(nonNil(in.AllowedActions)),
		"blocked_actions":     db.NewJSON(nonNil(in.BlockedActions)),
		"allowed_proxies":     db.NewJSON(nonNil(in.AllowedProxies)),
		"blocked_proxies":     db.NewJSON(nonNil(in.BlockedProxies)),
		"allowed_triggers":    db.NewJSON(nonNil(in.AllowedTriggers)),
		"blocked_triggers":    db.NewJSON(nonNil(in.BlockedTriggers)),
		"allowed_connections": db.NewJSON(nonNil(in.AllowedConnections)),
		"blocked_connections": db.NewJSON(nonNil(in.BlockedConnections)),
	}
	var saved *models.RuntimePolicy
	err := db.Transaction(ctx, func(ctx context.Context) error {
		policy, err := model.Query[models.RuntimePolicy]().
			Scope(models.RuntimePolicyForWorkspace(workspaceID)).
			LockForUpdate().
			First(ctx)
		if err != nil {
			if !db.IsNotFound(err) {
				return err
			}
			created := &models.RuntimePolicy{
				WorkspaceID:        workspaceID,
				AllowedActions:     db.NewJSON(nonNil(in.AllowedActions)),
				BlockedActions:     db.NewJSON(nonNil(in.BlockedActions)),
				AllowedProxies:     db.NewJSON(nonNil(in.AllowedProxies)),
				BlockedProxies:     db.NewJSON(nonNil(in.BlockedProxies)),
				AllowedTriggers:    db.NewJSON(nonNil(in.AllowedTriggers)),
				BlockedTriggers:    db.NewJSON(nonNil(in.BlockedTriggers)),
				AllowedConnections: db.NewJSON(nonNil(in.AllowedConnections)),
				BlockedConnections: db.NewJSON(nonNil(in.BlockedConnections)),
			}
			if err := model.Create(ctx, created); err != nil {
				return err
			}
			saved = created

			return nil
		}
		if _, err := model.Query[models.RuntimePolicy]().
			Scope(models.RuntimePolicyForWorkspace(workspaceID)).
			WhereEq("id", policy.ID).
			Update(ctx, values); err != nil {
			return err
		}
		updated, err := model.Query[models.RuntimePolicy]().
			Scope(models.RuntimePolicyForWorkspace(workspaceID)).
			WhereEq("id", policy.ID).
			First(ctx)
		if err != nil {
			return err
		}
		saved = &updated

		return nil
	})
	if err != nil {
		return nil, err
	}

	return saved, nil
}

// UpdateTokenGrants replaces one runtime token's policy grant lists.
func UpdateTokenGrants(ctx context.Context, workspaceID, tokenID int64, in TokenGrantInput) (*models.RuntimeToken, error) {
	if err := ValidateTokenGrantInput(in); err != nil {
		return nil, err
	}
	values := db.Values{
		"allowed_actions":     db.NewJSON(nonNil(in.AllowedActions)),
		"blocked_actions":     db.NewJSON(nonNil(in.BlockedActions)),
		"allowed_proxies":     db.NewJSON(nonNil(in.AllowedProxies)),
		"allowed_triggers":    db.NewJSON(nonNil(in.AllowedTriggers)),
		"allowed_connections": db.NewJSON(nonNil(in.AllowedConnections)),
	}
	var saved *models.RuntimeToken
	err := db.Transaction(ctx, func(ctx context.Context) error {
		token, err := model.Query[models.RuntimeToken]().
			Scope(models.TokenForWorkspace(workspaceID)).
			WhereEq("id", tokenID).
			LockForUpdate().
			First(ctx)
		if err != nil {
			return err
		}
		if _, err := model.Query[models.RuntimeToken]().
			Scope(models.TokenForWorkspace(workspaceID)).
			WhereEq("id", token.ID).
			Update(ctx, values); err != nil {
			return err
		}
		updated, err := model.Query[models.RuntimeToken]().
			Scope(models.TokenForWorkspace(workspaceID)).
			WhereEq("id", token.ID).
			First(ctx)
		if err != nil {
			return err
		}
		saved = &updated

		return nil
	})
	if err != nil {
		return nil, err
	}

	return saved, nil
}

func nonNil(values []string) []string {
	if values == nil {
		return []string{}
	}
	return values
}
