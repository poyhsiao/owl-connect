package runtime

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
	scope := newScope(&models.RuntimePolicy{}, &models.RuntimeToken{})

	if err := scope.CheckProxy("github"); !policyDenied(err) {
		t.Fatalf("err = %v, want policy_denied without a token grant", err)
	}

	scope.token.allowedProxies = []string{"github"}
	if err := scope.CheckProxy("github"); err != nil {
		t.Fatalf("err = %v, want granted proxy allowed", err)
	}
	if err := scope.CheckProxy("slack"); !policyDenied(err) {
		t.Fatalf("err = %v, want policy_denied for an ungranted proxy", err)
	}

	scope.workspace.blockedProxies = []string{"github"}
	if err := scope.CheckProxy("github"); !policyDenied(err) {
		t.Fatalf("err = %v, want workspace block to win over the token grant", err)
	}
}

// BDD runtime-access.feature scenarios 7
func TestRuntimeProxyWildcardRulesCoverBareService(t *testing.T) {
	scope := newScope(&models.RuntimePolicy{}, &models.RuntimeToken{
		AllowedProxies: db.NewJSON([]string{"example.*"}),
	})
	if err := scope.CheckProxy("example"); err != nil {
		t.Fatalf("err = %v, want wildcard token grant to allow the bare service", err)
	}
	scope.workspace.blockedProxies = []string{"example.*"}
	if err := scope.CheckProxy("example"); !policyDenied(err) {
		t.Fatalf("err = %v, want wildcard workspace block to deny the bare service", err)
	}
	if d := scope.DecideProxy("example"); d.Allowed || d.Code != "proxy_blocked" {
		t.Fatalf("DecideProxy = %+v, want proxy_blocked", d)
	}
}

func TestRuntimeDeploymentLayerIsEvaluatedFirst(t *testing.T) {
	t.Setenv(EnvRuntimeBlockedActions, "example.echo, secret.*")
	scope := newScope(
		&models.RuntimePolicy{AllowedActions: db.NewJSON([]string{"example.*"})},
		&models.RuntimeToken{AllowedActions: db.NewJSON([]string{"example.*"})},
	)

	if err := scope.CheckAction("example.echo"); !policyDenied(err) {
		t.Fatalf("err = %v, want deployment block to win over workspace and token grants", err)
	}
	if err := scope.CheckAction("secret.read"); !policyDenied(err) {
		t.Fatalf("err = %v, want prefix rule to block", err)
	}
	if err := scope.CheckAction("example.other"); err != nil {
		t.Fatalf("err = %v, want unrelated action allowed", err)
	}
}

func TestRuntimeTriggerScopeLayers(t *testing.T) {
	scope := newScope(&models.RuntimePolicy{}, &models.RuntimeToken{})

	if err := scope.CheckTrigger("example.event"); !policyDenied(err) {
		t.Fatalf("err = %v, want policy_denied without a token trigger grant", err)
	}

	scope.token.allowedTriggers = []string{"example.*"}
	if err := scope.CheckTrigger("example.event"); err != nil {
		t.Fatalf("err = %v, want granted trigger allowed", err)
	}

	scope.workspace.blockedTriggers = []string{"example.event"}
	if err := scope.CheckTrigger("example.event"); !policyDenied(err) {
		t.Fatalf("err = %v, want workspace block to win over the token grant", err)
	}
}

func TestDecisionsExposeTokenGrantEvidence(t *testing.T) {
	scope := newScope(&models.RuntimePolicy{}, &models.RuntimeToken{})

	for _, decision := range []contract.PolicyDecision{scope.DecideProxy("example"), scope.DecideTrigger("example.event")} {
		if decision.Allowed || decision.Code != "proxy_not_allowed" && decision.Code != "trigger_not_allowed" {
			t.Fatalf("decision = %+v, want token grant denial", decision)
		}
		foundTokenCheck := false
		for _, check := range decision.Checks {
			if check.Source == "runtime token" && check.Outcome == "allow_miss" {
				foundTokenCheck = true
			}
		}
		if !foundTokenCheck {
			t.Fatalf("decision checks = %+v, want runtime token allow_miss", decision.Checks)
		}
	}

	scope.token.allowedProxies = []string{"example"}
	scope.token.allowedTriggers = []string{"example.*"}
	if d := scope.DecideProxy("example"); !d.Allowed {
		t.Fatalf("DecideProxy = %+v, want allowed", d)
	}
	if d := scope.DecideTrigger("example.event"); !d.Allowed {
		t.Fatalf("DecideTrigger = %+v, want allowed", d)
	}
}
