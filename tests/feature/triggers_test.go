package feature_test

import (
	"context"
	"crypto/hmac"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"strings"
	"testing"

	"go.laravel.com/db"
	"go.laravel.com/laraveltest"
	"go.laravel.com/model"

	"app/database/factories"
	"app/jobs"
	"app/models"
	"app/services"
	"app/services/catalog"
	"app/services/contract"
	"app/services/providers"
	"app/services/runtime"
	"app/services/triggers"
	"app/tests"
)

func triggerToken(t *testing.T, client *laraveltest.Client, ws models.Workspace, allowed []string) (*models.RuntimeToken, string) {
	t.Helper()
	token, plain, err := runtime.IssueRuntimeToken(client.Context(), ws.ID, runtime.IssueRuntimeTokenInput{
		Name:            "trigger-agent",
		AllowedTriggers: allowed,
	})
	if err != nil {
		t.Fatalf("issue token: %v", err)
	}
	return token, plain
}

func subscribeTrigger(t *testing.T, client *laraveltest.Client, token *models.RuntimeToken, op models.TriggerOperation, secret string, config map[string]any) *models.Trigger {
	t.Helper()
	trigger, err := services.From(client.Context()).Triggers.Subscribe(client.Context(), token, triggers.SubscribeTriggerInput{
		TriggerID:  "example.event",
		Operation:  op,
		Connection: "default",
		Secret:     secret,
		Config:     config,
	})
	if err != nil {
		t.Fatalf("subscribe: %v", err)
	}
	return trigger
}

func subscribeExample(t *testing.T, client *laraveltest.Client, token *models.RuntimeToken, op models.TriggerOperation, config map[string]any) *models.Trigger {
	t.Helper()
	return subscribeTrigger(t, client, token, op, "topsecret", config)
}

func signWebhook(secret string, body []byte) string {
	mac := hmac.New(sha256.New, []byte(secret))
	mac.Write(body)
	return "sha256=" + hex.EncodeToString(mac.Sum(nil))
}

func triggerRuns(t *testing.T, client *laraveltest.Client, wsID int64) []models.Run {
	t.Helper()
	runs, err := model.Query[models.Run]().WhereEq("workspace_id", wsID).Get(client.Context())
	if err != nil {
		t.Fatalf("runs: %v", err)
	}
	return runs
}

// BDD triggers-files-mcp.feature scenarios 1-2: webhook receive authenticates
// by HMAC signature (not a Runtime Token); a wrong signature is rejected.
func TestTriggerWebhookSignatureAcceptedAndRejected(t *testing.T) {
	client := tests.New(t)
	ws := client.Create(factories.Workspace)
	token, _ := triggerToken(t, client, ws, []string{"*"})
	trigger := subscribeExample(t, client, token, models.TriggerReceive, nil)
	client.Create(factories.Connection, func(c *models.Connection) {
		c.WorkspaceID = ws.ID
		c.Provider = "example"
		c.Name = "default"
		c.AuthType = models.AuthNoAuth
		c.Status = models.ConnectionActive
	})

	raw := []byte(`{"id":"evt-1"}`)
	mac := hmac.New(sha256.New, []byte("topsecret"))
	mac.Write(raw)
	sig := "sha256=" + hex.EncodeToString(mac.Sum(nil))
	path := fmt.Sprintf("/v1/triggers/%d/webhook", trigger.ID)

	client.WithHeader("X-Owl-Signature", sig).PostBody(path, "application/json", raw).AssertStatus(200)
	runs := triggerRuns(t, client, ws.ID)
	if len(runs) != 1 || runs[0].Kind != models.RunKindTrigger || runs[0].Caller != models.CallerWeb || runs[0].Status != models.RunSuccess {
		t.Fatalf("runs = %+v, want one successful trigger/web run", runs)
	}
	if runs[0].ConnectionID == nil {
		t.Fatal("run is missing the workspace connection")
	}

	bad := client.WithHeader("X-Owl-Signature", "sha256=deadbeef").PostBody(path, "application/json", raw)
	bad.AssertStatus(401)
	if !strings.Contains(bad.Body, "webhook_signature_invalid") {
		t.Fatalf("body = %s, want webhook_signature_invalid", bad.Body)
	}
	if got := len(triggerRuns(t, client, ws.ID)); got != 1 {
		t.Fatalf("runs = %d, want no run for an invalid signature", got)
	}
}

// BDD triggers-files-mcp.feature scenario 5.
// A Connection that is retired or awaiting re-authentication must not run a
// trigger with its stale credential.
func TestTriggerRejectsInactiveConnection(t *testing.T) {
	client := tests.New(t)
	ws := client.Create(factories.Workspace)
	token, _ := triggerToken(t, client, ws, []string{"*"})
	connection := client.Create(factories.Connection, func(c *models.Connection) {
		c.WorkspaceID = ws.ID
		c.Provider = "example"
		c.Name = "default"
		c.AuthType = models.AuthNoAuth
		c.Status = models.ConnectionActive
	})
	trigger := subscribeExample(t, client, token, models.TriggerReceive, nil)
	if trigger.ConnectionID == nil {
		t.Fatal("subscription did not bind the connection")
	}

	raw := []byte(`{"id":"evt-1"}`)
	path := fmt.Sprintf("/v1/triggers/%d/webhook", trigger.ID)
	for _, status := range []models.ConnectionStatus{models.ConnectionRetired, models.ConnectionReauthRequired} {
		if err := model.Update(client.Context(), &connection, db.Values{"status": status}); err != nil {
			t.Fatalf("update status: %v", err)
		}
		response := client.WithHeader("X-Owl-Signature", signWebhook("topsecret", raw)).PostBody(path, "application/json", raw)
		response.AssertStatus(403)
		if !strings.Contains(response.Body, "connection_inactive") {
			t.Fatalf("status %s body = %s, want connection_inactive", status, response.Body)
		}
	}
}

// BDD triggers-files-mcp.feature scenario 3: the scheduled poll job advances
// the persisted checkpoint.
func TestTriggerPollAdvancesCheckpoint(t *testing.T) {
	client := tests.New(t)
	ws := client.Create(factories.Workspace)
	token, _ := triggerToken(t, client, ws, []string{"example.*"})
	trigger := subscribeExample(t, client, token, models.TriggerRead, map[string]any{"count": float64(3)})
	start := "cursor-0"
	if err := model.Update(client.Context(), trigger, db.Values{"checkpoint": &start}); err != nil {
		t.Fatalf("checkpoint: %v", err)
	}

	client.Attempt(jobs.PollTriggers{TriggerID: trigger.ID}).AssertSucceeded()
	updated, err := model.Find[models.Trigger](client.Context(), trigger.ID)
	if err != nil {
		t.Fatalf("reload: %v", err)
	}
	if updated.Checkpoint == nil || *updated.Checkpoint != "cursor-3" {
		t.Fatalf("checkpoint = %v, want cursor-3", updated.Checkpoint)
	}
	runs := triggerRuns(t, client, ws.ID)
	if len(runs) != 1 || runs[0].Caller != models.CallerWeb || runs[0].Kind != models.RunKindTrigger {
		t.Fatalf("runs = %+v, want one trigger/web run", runs)
	}
}

// BDD trigger-subscriptions.feature scenario 2: an unauthorized Trigger
// subscription is denied.
func TestTriggerDisallowedTokenCannotSubscribe(t *testing.T) {
	client := tests.New(t)
	ws := client.Create(factories.Workspace)
	token, _ := triggerToken(t, client, ws, []string{})
	_, err := services.From(client.Context()).Triggers.Subscribe(client.Context(), token, triggers.SubscribeTriggerInput{TriggerID: "example.event"})
	var re *contract.RuntimeError
	if !errors.As(err, &re) || re.Code != "policy_denied" {
		t.Fatalf("err = %v, want policy_denied", err)
	}
	all, err := model.Query[models.Trigger]().WhereEq("workspace_id", ws.ID).Get(client.Context())
	if err != nil {
		t.Fatalf("triggers: %v", err)
	}
	if len(all) != 0 {
		t.Fatalf("triggers = %+v, want none", all)
	}
}

// BDD trigger-subscriptions.feature scenario 1: a subscription requires the
// Trigger in allowedTriggers and stays inside its Workspace.
func TestTriggerSubscriptionRequiresAllowedTriggers(t *testing.T) {
	client := tests.New(t)
	wsA := client.Create(factories.Workspace)
	wsB := client.Create(factories.Workspace)
	tokenA, _ := triggerToken(t, client, wsA, []string{"example.*"})

	trigger := subscribeExample(t, client, tokenA, models.TriggerReceive, nil)
	if trigger.TokenID == nil || *trigger.TokenID != tokenA.ID {
		t.Fatalf("token_id = %v, want %d", trigger.TokenID, tokenA.ID)
	}

	owned, err := model.Query[models.Trigger]().
		Scope(models.TriggerForWorkspace(wsA.ID)).
		WhereEq("id", trigger.ID).First(client.Context())
	if err != nil || owned.ID != trigger.ID {
		t.Fatalf("workspace A subscription = %+v, err = %v", owned, err)
	}
	foreign, err := model.Query[models.Trigger]().
		Scope(models.TriggerForWorkspace(wsB.ID)).
		WhereEq("id", trigger.ID).First(client.Context())
	if err == nil || foreign.ID != 0 {
		t.Fatalf("workspace B saw workspace A subscription: %+v", foreign)
	}
}

// BDD trigger-subscriptions.feature scenario 3: a Workspace Policy block wins
// over the Token's allowedTriggers.
func TestTriggerWorkspacePolicyBlockedSubscription(t *testing.T) {
	client := tests.New(t)
	ws := client.Create(factories.Workspace)
	token, _ := triggerToken(t, client, ws, []string{"*"})
	policy := models.RuntimePolicy{
		WorkspaceID:     ws.ID,
		BlockedTriggers: db.NewJSON([]string{"example.event"}),
	}
	if err := model.Create(client.Context(), &policy); err != nil {
		t.Fatalf("policy: %v", err)
	}

	_, err := services.From(client.Context()).Triggers.Subscribe(client.Context(), token, triggers.SubscribeTriggerInput{TriggerID: "example.event"})
	var re *contract.RuntimeError
	if !errors.As(err, &re) || re.Code != "policy_denied" {
		t.Fatalf("err = %v, want policy_denied", err)
	}
	all, err := model.Query[models.Trigger]().WhereEq("workspace_id", ws.ID).Get(client.Context())
	if err != nil {
		t.Fatalf("triggers: %v", err)
	}
	if len(all) != 0 {
		t.Fatalf("triggers = %+v, want none", all)
	}
}

// BDD trigger-subscriptions.feature scenario 13
func TestTriggerSubscriptionBelongsToSubscribingToken(t *testing.T) {
	client := tests.New(t)
	ws := client.Create(factories.Workspace)
	tokenA, _ := triggerToken(t, client, ws, []string{"*"})
	_, plainB := triggerToken(t, client, ws, []string{"*"})
	trigger := subscribeExample(t, client, tokenA, models.TriggerReceive, nil)

	resp := client.WithToken(plainB).PostJSON(fmt.Sprintf("/v1/triggers/%d/execute", trigger.ID), map[string]any{})
	resp.AssertStatus(404)
	if !strings.Contains(resp.Body, "trigger_not_found") {
		t.Fatalf("body = %s, want trigger_not_found", resp.Body)
	}
	if got := len(triggerRuns(t, client, ws.ID)); got != 0 {
		t.Fatalf("runs = %d, want no execution by another token", got)
	}
}

// BDD trigger-subscriptions.feature scenario 4: a webhook event reaches only
// the matching subscription.
func TestTriggerWebhookDeliveredOnlyToMatchingSubscription(t *testing.T) {
	client := tests.New(t)
	wsA := client.Create(factories.Workspace)
	wsB := client.Create(factories.Workspace)
	connA := client.Create(factories.Connection, func(c *models.Connection) {
		c.WorkspaceID = wsA.ID
		c.Provider = "example"
		c.Name = "default"
		c.AuthType = models.AuthNoAuth
		c.Status = models.ConnectionActive
	})
	client.Create(factories.Connection, func(c *models.Connection) {
		c.WorkspaceID = wsB.ID
		c.Provider = "example"
		c.Name = "default"
		c.AuthType = models.AuthNoAuth
		c.Status = models.ConnectionActive
	})
	tokenA, _ := triggerToken(t, client, wsA, []string{"*"})
	tokenB, _ := triggerToken(t, client, wsB, []string{"*"})
	triggerA := subscribeTrigger(t, client, tokenA, models.TriggerReceive, "secret-a", nil)
	triggerB := subscribeTrigger(t, client, tokenB, models.TriggerReceive, "secret-b", nil)

	raw := []byte(`{"id":"evt-a"}`)
	pathA := fmt.Sprintf("/v1/triggers/%d/webhook", triggerA.ID)
	client.WithHeader("X-Owl-Signature", signWebhook("secret-a", raw)).
		PostBody(pathA, "application/json", raw).AssertStatus(200)

	runsA := triggerRuns(t, client, wsA.ID)
	if len(runsA) != 1 || runsA[0].ConnectionID == nil || *runsA[0].ConnectionID != connA.ID {
		t.Fatalf("workspace A runs = %+v, want one run on connection %d", runsA, connA.ID)
	}
	if runsB := triggerRuns(t, client, wsB.ID); len(runsB) != 0 {
		t.Fatalf("workspace B runs = %+v, want none", runsB)
	}

	pathB := fmt.Sprintf("/v1/triggers/%d/webhook", triggerB.ID)
	bad := client.WithHeader("X-Owl-Signature", signWebhook("secret-a", raw)).
		PostBody(pathB, "application/json", raw)
	bad.AssertStatus(401)
	if runsB := triggerRuns(t, client, wsB.ID); len(runsB) != 0 {
		t.Fatalf("workspace B runs after foreign signature = %+v, want none", runsB)
	}
	if runsA := triggerRuns(t, client, wsA.ID); len(runsA) != 1 {
		t.Fatalf("workspace A runs = %+v, want still one", runsA)
	}

}

// BDD trigger-subscriptions.feature scenario 6: checkpoints persist per
// Trigger and are isolated by Workspace.
func TestTriggerCheckpointIsolatedToWorkspace(t *testing.T) {
	client := tests.New(t)
	wsA := client.Create(factories.Workspace)
	wsB := client.Create(factories.Workspace)
	tokenA, _ := triggerToken(t, client, wsA, []string{"*"})
	tokenB, _ := triggerToken(t, client, wsB, []string{"*"})
	triggerA := subscribeTrigger(t, client, tokenA, models.TriggerRead, "secret-a", map[string]any{"count": float64(2)})
	triggerB := subscribeTrigger(t, client, tokenB, models.TriggerRead, "secret-b", map[string]any{"count": float64(5)})
	start := "cursor-0"
	for _, trigger := range []*models.Trigger{triggerA, triggerB} {
		if err := model.Update(client.Context(), trigger, db.Values{"checkpoint": &start}); err != nil {
			t.Fatalf("checkpoint: %v", err)
		}
	}

	client.Attempt(jobs.PollTriggers{TriggerID: triggerA.ID}).AssertSucceeded()

	updatedA, err := model.Find[models.Trigger](client.Context(), triggerA.ID)
	if err != nil {
		t.Fatalf("reload A: %v", err)
	}
	if updatedA.Checkpoint == nil || *updatedA.Checkpoint != "cursor-2" {
		t.Fatalf("workspace A checkpoint = %v, want cursor-2", updatedA.Checkpoint)
	}
	updatedB, err := model.Find[models.Trigger](client.Context(), triggerB.ID)
	if err != nil {
		t.Fatalf("reload B: %v", err)
	}
	if updatedB.Checkpoint == nil || *updatedB.Checkpoint != "cursor-0" {
		t.Fatalf("workspace B checkpoint = %v, want cursor-0", updatedB.Checkpoint)
	}
	foreign, err := model.Query[models.Trigger]().
		Scope(models.TriggerForWorkspace(wsB.ID)).
		WhereEq("id", triggerA.ID).First(client.Context())
	if err == nil || foreign.ID != 0 {
		t.Fatalf("workspace B saw workspace A checkpoint: %+v", foreign)
	}
	if runsA := triggerRuns(t, client, wsA.ID); len(runsA) != 1 {
		t.Fatalf("workspace A runs = %+v, want one", runsA)
	}
	if runsB := triggerRuns(t, client, wsB.ID); len(runsB) != 0 {
		t.Fatalf("workspace B runs = %+v, want none", runsB)
	}
}

// leakingTriggerExecutor returns the kind of provider error that must never
// reach the audit trail verbatim.
type leakingTriggerExecutor struct{}

func (leakingTriggerExecutor) Execute(context.Context, contract.TriggerExecuteRequest) (any, error) {
	return nil, errors.New("provider rejected token=trigger-secret-value")
}

// BDD trigger-subscriptions.feature scenario 5: Trigger runs record the
// Provider as Service and never persist credential-shaped input or errors.
func TestTriggerRunDoesNotPersistCredentialShapedData(t *testing.T) {
	client := tests.New(t)
	ws := client.Create(factories.Workspace)
	token, _ := triggerToken(t, client, ws, []string{"*"})
	trigger := subscribeExample(t, client, token, models.TriggerReceive, nil)

	provider := providers.ExampleProvider()
	provider.TriggerExecutor = leakingTriggerExecutor{}
	svc := triggers.NewTriggerService(catalog.NewCatalog(provider), services.From(client.Context()).Runtime.Runs, services.From(client.Context()).Connections)
	if _, err := svc.Execute(client.Context(), trigger, models.TriggerReceive, map[string]any{
		"password": "trigger-secret-value",
	}, token.ID); err == nil {
		t.Fatal("expected the leaking executor to fail")
	}

	raw := []byte(`{"password":"trigger-secret-value","apiKey":"sk-live-abc"}`)
	client.WithHeader("X-Owl-Signature", signWebhook("topsecret", raw)).
		PostBody(fmt.Sprintf("/v1/triggers/%d/webhook", trigger.ID), "application/json", raw).AssertStatus(200)

	runs := triggerRuns(t, client, ws.ID)
	if len(runs) != 2 {
		t.Fatalf("runs = %d, want one failed and one successful trigger run", len(runs))
	}
	for _, run := range runs {
		if run.Service != "example" {
			t.Fatalf("run = %+v, want the service column set", run)
		}
		for _, field := range []*string{run.InputSummary, run.OutputSummary, run.ErrorMessage} {
			if field != nil && strings.Contains(*field, "trigger-secret-value") {
				t.Fatalf("run %d persisted the secret in %q", run.ID, *field)
			}
		}
	}
}

func TestTriggerWorkspaceIsolationForTriggerID(t *testing.T) {
	client := tests.New(t)
	wsA := client.Create(factories.Workspace)
	wsB := client.Create(factories.Workspace)
	tokenA, _ := triggerToken(t, client, wsA, []string{"*"})
	trigger := subscribeExample(t, client, tokenA, models.TriggerReceive, nil)
	_, plainB := triggerToken(t, client, wsB, []string{"*"})

	owned, err := model.Query[models.Trigger]().
		Scope(models.TriggerForWorkspace(wsB.ID)).
		WhereEq("id", trigger.ID).First(client.Context())
	if err == nil || owned.ID != 0 {
		t.Fatalf("workspace B saw workspace A trigger: %+v", owned)
	}

	resp := client.WithToken(plainB).PostJSON(fmt.Sprintf("/v1/triggers/%d/execute", trigger.ID), map[string]any{})
	resp.AssertStatus(404)
	if !strings.Contains(resp.Body, "trigger_not_found") {
		t.Fatalf("body = %s, want trigger_not_found", resp.Body)
	}
	if got := len(triggerRuns(t, client, wsA.ID)); got != 0 {
		t.Fatalf("runs = %d, want no cross-workspace execution", got)
	}
}
