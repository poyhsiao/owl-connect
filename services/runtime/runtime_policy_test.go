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

func TestRuntimeSyntheticJWTScopeRequiresExplicitAllowlist(t *testing.T) {
	scope := newScope(&models.RuntimePolicy{}, &models.RuntimeToken{})
	scope.synthetic = true

	if err := scope.CheckAction("example.echo"); !policyDenied(err) {
		t.Fatalf("CheckAction = %v, want policy_denied without an explicit allowlist", err)
	}
	if err := scope.CheckConnection("default"); !policyDenied(err) {
		t.Fatalf("CheckConnection = %v, want policy_denied without an explicit allowlist", err)
	}
	if d := scope.DecideConnection("default"); d.Allowed || d.Code != "connection_not_allowed" {
		t.Fatalf("DecideConnection = %+v, want connection_not_allowed", d)
	}

	scope.workspace.allowedActions = []string{"example.*"}
	scope.workspace.allowedConnections = []string{"default"}
	if err := scope.CheckAction("example.echo"); err != nil {
		t.Fatalf("CheckAction = %v, want explicitly allowed action", err)
	}
	if err := scope.CheckConnection("default"); err != nil {
		t.Fatalf("CheckConnection = %v, want explicitly allowed connection", err)
	}
	if err := scope.CheckAction("other.action"); !policyDenied(err) {
		t.Fatalf("CheckAction = %v, want policy_denied for an unlisted action", err)
	}
}

func TestScopeCheckAndDecideAgree(t *testing.T) {
	cases := []struct {
		name    string
		scope   *Scope
		action  string
		proxy   string
		trigger string
		conn    string
	}{
		{
			name:    "empty token grants",
			scope:   newScope(&models.RuntimePolicy{}, &models.RuntimeToken{}),
			action:  "example.echo",
			proxy:   "github",
			trigger: "example.event",
			conn:    "default",
		},
		{
			name: "token grants with workspace allowlists",
			scope: newScope(
				&models.RuntimePolicy{
					AllowedActions:     db.NewJSON([]string{"example.*"}),
					AllowedProxies:     db.NewJSON([]string{"github.*"}),
					AllowedTriggers:    db.NewJSON([]string{"example.*"}),
					AllowedConnections: db.NewJSON([]string{"default"}),
				},
				&models.RuntimeToken{
					AllowedActions:     db.NewJSON([]string{"*"}),
					AllowedProxies:     db.NewJSON([]string{"github"}),
					AllowedTriggers:    db.NewJSON([]string{"*"}),
					AllowedConnections: db.NewJSON([]string{"*"}),
				},
			),
			action: "example.echo", proxy: "github", trigger: "example.event", conn: "default",
		},
		{
			name: "workspace block beats token grant",
			scope: newScope(
				&models.RuntimePolicy{BlockedProxies: db.NewJSON([]string{"github"}), BlockedTriggers: db.NewJSON([]string{"example.event"})},
				&models.RuntimeToken{AllowedProxies: db.NewJSON([]string{"*"}), AllowedTriggers: db.NewJSON([]string{"*"})},
			),
			action: "example.echo", proxy: "github", trigger: "example.event", conn: "default",
		},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			if got, want := policyDenied(tc.scope.CheckAction(tc.action)), !tc.scope.DecideAction(tc.action).Allowed; got != want {
				t.Errorf("CheckAction/DecideAction disagree: %v vs %v", got, want)
			}
			if got, want := policyDenied(tc.scope.CheckProxy(tc.proxy)), !tc.scope.DecideProxy(tc.proxy).Allowed; got != want {
				t.Errorf("CheckProxy/DecideProxy disagree: %v vs %v", got, want)
			}
			if got, want := policyDenied(tc.scope.CheckTrigger(tc.trigger)), !tc.scope.DecideTrigger(tc.trigger).Allowed; got != want {
				t.Errorf("CheckTrigger/DecideTrigger disagree: %v vs %v", got, want)
			}
			if got, want := policyDenied(tc.scope.CheckConnection(tc.conn)), !tc.scope.DecideConnection(tc.conn).Allowed; got != want {
				t.Errorf("CheckConnection/DecideConnection disagree: %v vs %v", got, want)
			}
		})
	}
}

func TestValidatePolicyRulesRejectsUnknownKind(t *testing.T) {
	if err := ValidatePolicyRules("unknown", []string{"example"}); err == nil {
		t.Fatal("ValidatePolicyRules(unknown) = nil, want invalid")
	}
}

func TestValidatePolicyRulesAcceptsMultiSegmentActions(t *testing.T) {
	for _, rule := range []string{"*", "example.*", "googledrive.files.*", "googledrive.files.get", "googledrive.about.get"} {
		if err := ValidatePolicyRules("action", []string{rule}); err != nil {
			t.Fatalf("ValidatePolicyRules(%q) = %v, want valid", rule, err)
		}
	}
	for _, rule := range []string{"example", "googledrive..get", "googledrive.*.get", "*.*"} {
		if err := ValidatePolicyRules("action", []string{rule}); err == nil {
			t.Fatalf("ValidatePolicyRules(%q) = nil, want invalid", rule)
		}
	}
}
