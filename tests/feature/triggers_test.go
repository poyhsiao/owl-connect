package feature_test

import (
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
	"app/tests"
)

func triggerToken(t *testing.T, client *laraveltest.Client, ws models.Workspace, allowed []string) (*models.RuntimeToken, string) {
	t.Helper()
	token, plain, err := services.IssueRuntimeToken(client.Context(), ws.ID, services.IssueRuntimeTokenInput{
		Name:            "trigger-agent",
		AllowedTriggers: allowed,
	})
	if err != nil {
		t.Fatalf("issue token: %v", err)
	}
	return token, plain
}

func subscribeExample(t *testing.T, client *laraveltest.Client, token *models.RuntimeToken, op models.TriggerOperation, config map[string]any) *models.Trigger {
	t.Helper()
	trigger, err := services.DefaultTriggerService().Subscribe(client.Context(), token, services.SubscribeTriggerInput{
		TriggerID:  "example.event",
		Operation:  op,
		Connection: "default",
		Secret:     "topsecret",
		Config:     config,
	})
	if err != nil {
		t.Fatalf("subscribe: %v", err)
	}
	return trigger
}

func triggerRuns(t *testing.T, client *laraveltest.Client, wsID int64) []models.Run {
	t.Helper()
	runs, err := model.Query[models.Run]().WhereEq("workspace_id", wsID).Get(client.Context())
	if err != nil {
		t.Fatalf("runs: %v", err)
	}
	return runs
}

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

func TestTriggerDisallowedTokenCannotSubscribe(t *testing.T) {
	client := tests.New(t)
	ws := client.Create(factories.Workspace)
	token, _ := triggerToken(t, client, ws, []string{"other.*"})
	_, err := services.DefaultTriggerService().Subscribe(client.Context(), token, services.SubscribeTriggerInput{TriggerID: "example.event"})
	var re *services.RuntimeError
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
