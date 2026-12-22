package services

import (
	"errors"
	"testing"

	"go.laravel.com/db"

	"app/models"
	"app/services/contract"
)

// BDD runtime-access.feature scenario 4 (proxy): the scope unit test. The
// HTTP execution path is bound in tests/feature/proxy_files_test.go.

func policyDenied(err error) bool {
	var re *contract.RuntimeError

	return errors.As(err, &re) && re.Code == contract.ErrPolicyDenied.Code
}

func TestRuntimeProxyScopeRequiresTokenGrant(t *testing.T) {
	scope := newRuntimeScope(&models.RuntimePolicy{}, &models.RuntimeToken{})

	if err := scope.checkProxy("github"); !policyDenied(err) {
		t.Fatalf("err = %v, want policy_denied without a token grant", err)
	}

	scope.token.allowedProxies = []string{"github"}
	if err := scope.checkProxy("github"); err != nil {
		t.Fatalf("err = %v, want granted proxy allowed", err)
	}
	if err := scope.checkProxy("slack"); !policyDenied(err) {
		t.Fatalf("err = %v, want policy_denied for an ungranted proxy", err)
	}

	scope.workspace.blockedProxies = []string{"github"}
	if err := scope.checkProxy("github"); !policyDenied(err) {
		t.Fatalf("err = %v, want workspace block to win over the token grant", err)
	}
}

func TestRuntimeDeploymentLayerIsEvaluatedFirst(t *testing.T) {
	t.Setenv(EnvRuntimeBlockedActions, "example.echo, secret.*")
	scope := newRuntimeScope(
		&models.RuntimePolicy{AllowedActions: db.NewJSON([]string{"example.*"})},
		&models.RuntimeToken{AllowedActions: db.NewJSON([]string{"example.*"})},
	)

	if err := scope.checkAction("example.echo"); !policyDenied(err) {
		t.Fatalf("err = %v, want deployment block to win over workspace and token grants", err)
	}
	if err := scope.checkAction("secret.read"); !policyDenied(err) {
		t.Fatalf("err = %v, want prefix rule to block", err)
	}
	if err := scope.checkAction("example.other"); err != nil {
		t.Fatalf("err = %v, want unrelated action allowed", err)
	}
}

func TestRuntimeTriggerScopeLayers(t *testing.T) {
	scope := newRuntimeScope(&models.RuntimePolicy{}, &models.RuntimeToken{})

	if err := scope.checkTrigger("example.event"); !policyDenied(err) {
		t.Fatalf("err = %v, want policy_denied without a token trigger grant", err)
	}

	scope.token.allowedTriggers = []string{"example.*"}
	if err := scope.checkTrigger("example.event"); err != nil {
		t.Fatalf("err = %v, want granted trigger allowed", err)
	}

	scope.workspace.blockedTriggers = []string{"example.event"}
	if err := scope.checkTrigger("example.event"); !policyDenied(err) {
		t.Fatalf("err = %v, want workspace block to win over the token grant", err)
	}
}
