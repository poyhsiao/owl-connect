package feature_test

import (
	"context"
	"errors"
	"strings"
	"testing"
	"time"

	"app/database/factories"
	"app/models"
	"app/services/runs"
	"app/services/runtime"
	"app/services/workspace"
	"app/tests"

	"go.laravel.com/laraveltest"
	"go.laravel.com/model"
)

// BDD run-audit.feature scenarios 1-5 (tests/bdd/features/run-audit.feature).

// runAuditWorkspace provisions a workspace with one runtime token and one
// ready example connection, like the feature Background.
func runAuditWorkspace(t *testing.T, client *laraveltest.Client) (int64, string) {
	t.Helper()

	ws := client.Create(factories.Workspace)
	_, plain, err := runtime.IssueRuntimeToken(client.Context(), ws.ID, runtime.IssueRuntimeTokenInput{Name: "agent"})
	if err != nil {
		t.Fatalf("issue: %v", err)
	}
	client.Create(factories.Connection, func(c *models.Connection) {
		c.WorkspaceID = ws.ID
		c.Provider = "example"
		c.Name = "default"
		c.AuthType = models.AuthNoAuth
		c.Status = models.ConnectionActive
	})

	return ws.ID, plain
}

func runAuditRecord(t *testing.T, client *laraveltest.Client, workspaceID int64, createdAt time.Time) {
	t.Helper()

	run := &models.Run{WorkspaceID: workspaceID, Provider: "example", Service: "example", Action: "example.echo", Kind: models.RunKindAction, Caller: models.CallerHTTP, Status: models.RunSuccess, CreatedAt: createdAt, UpdatedAt: createdAt}
	if err := model.Create(client.Context(), run); err != nil {
		t.Fatalf("run: %v", err)
	}
}

func runAuditRuns(t *testing.T, client *laraveltest.Client, workspaceID int64) []models.Run {
	t.Helper()

	runs, err := model.Query[models.Run]().WhereEq("workspace_id", workspaceID).OrderBy("id").Get(client.Context())
	if err != nil {
		t.Fatalf("runs: %v", err)
	}

	return runs
}

// Scenario 1: a run records the caller and service that produced it.
func TestRunAuditRecordsCallerAndService(t *testing.T) {
	client := tests.New(t)
	wsID, plain := runAuditWorkspace(t, client)

	client.WithToken(plain).PostJSON("/v1/actions/example.echo", map[string]any{
		"input": map[string]any{"hello": "world"},
	}).AssertStatus(200)

	runs := runAuditRuns(t, client, wsID)
	if len(runs) != 1 || runs[0].Caller != models.CallerHTTP || runs[0].Service != "example" {
		t.Fatalf("runs = %+v, want one http run of service example", runs)
	}
}

// Scenario 2: a failed call still leaves a Run without plaintext credentials.
func TestRunAuditKeepsFailedCallWithoutCredentials(t *testing.T) {
	client := tests.New(t)
	wsID, plain := runAuditWorkspace(t, client)
	client.Create(factories.Connection, func(c *models.Connection) {
		c.WorkspaceID = wsID
		c.Provider = "example"
		c.Name = "broken"
		c.AuthType = models.AuthNoAuth
		c.Status = models.ConnectionDisabled
	})

	client.WithToken(plain).PostJSON("/v1/actions/example.echo", map[string]any{
		"connection": "broken",
		"input":      map[string]any{"password": "hunter2"},
	}).AssertStatus(403)

	runs := runAuditRuns(t, client, wsID)
	if len(runs) != 1 || runs[0].Status != models.RunFailed {
		t.Fatalf("runs = %+v, want one failed run", runs)
	}
	if runs[0].InputSummary != nil && strings.Contains(*runs[0].InputSummary, "hunter2") {
		t.Fatalf("input summary = %s, leaks the credential", *runs[0].InputSummary)
	}
}

// Scenario 3: replaying an idempotency key returns the first result and does
// not execute or audit again.
func TestRunAuditReplaysIdempotencyKey(t *testing.T) {
	client := tests.New(t)
	wsID, plain := runAuditWorkspace(t, client)
	body := map[string]any{"input": map[string]any{"hello": "world"}}

	first := client.WithToken(plain).WithHeader("Idempotency-Key", "k1").PostJSON("/v1/actions/example.echo", body)
	first.AssertStatus(200)
	second := client.WithToken(plain).WithHeader("Idempotency-Key", "k1").PostJSON("/v1/actions/example.echo", body)
	second.AssertStatus(200)
	if first.Body != second.Body {
		t.Fatalf("replay body = %s, want %s", second.Body, first.Body)
	}
	if runs := runAuditRuns(t, client, wsID); len(runs) != 1 {
		t.Fatalf("runs = %d, want exactly one", len(runs))
	}
}

// Scenario 4: the cleanup job deletes Runs past the retention period and
// keeps the rest.
func TestRunAuditPrunesExpiredRuns(t *testing.T) {
	client := tests.New(t)
	wsID, _ := runAuditWorkspace(t, client)
	client.Freeze()
	now := client.Now()
	runAuditRecord(t, client, wsID, now.AddDate(0, 0, -models.DefaultRunRetentionDays-1))
	runAuditRecord(t, client, wsID, now)

	client.Command("runs:prune").AssertSuccessful()

	if runs := runAuditRuns(t, client, wsID); len(runs) != 1 {
		t.Fatalf("runs = %d, want the unexpired run only", len(runs))
	}
}

// fakeRunPruner stands in for Run retention so the recorder's use of it is
// observable without depending on the real pruning schedule.
type fakeRunPruner struct {
	calls int
	err   error
}

func (f *fakeRunPruner) PruneIfDue(context.Context) (bool, error) {
	f.calls++

	return true, f.err
}

// RunRecorder asks its injected retention collaborator to prune after it
// persists the Run.
func TestRunRecorderPrunesThroughInjectedCollaborator(t *testing.T) {
	client := tests.New(t)
	wsID, _ := runAuditWorkspace(t, client)
	pruner := &fakeRunPruner{}

	err := runs.NewRunRecorder(pruner, nil).Record(client.Context(), runs.RunOutcome{
		WorkspaceID: wsID,
		Provider:    "example",
		Action:      "example.echo",
	})
	if err != nil {
		t.Fatalf("Record: %v", err)
	}
	if pruner.calls != 1 {
		t.Fatalf("prune calls = %d, want 1", pruner.calls)
	}
	if runs := runAuditRuns(t, client, wsID); len(runs) != 1 {
		t.Fatalf("runs = %d, want the recorded run", len(runs))
	}
}

// A retention failure is maintenance noise: the Run stays recorded and the
// execution is not reported as failed because of it.
func TestRunRecorderKeepsRunWhenRetentionFails(t *testing.T) {
	client := tests.New(t)
	wsID, _ := runAuditWorkspace(t, client)
	pruner := &fakeRunPruner{err: errors.New("retention store down")}

	err := runs.NewRunRecorder(pruner, nil).Record(client.Context(), runs.RunOutcome{
		WorkspaceID: wsID,
		Provider:    "example",
		Action:      "example.echo",
	})
	if err != nil {
		t.Fatalf("Record() = %v, want nil when only retention fails", err)
	}
	if pruner.calls != 1 {
		t.Fatalf("prune calls = %d, want 1", pruner.calls)
	}
	if runs := runAuditRuns(t, client, wsID); len(runs) != 1 {
		t.Fatalf("runs = %d, want the recorded run", len(runs))
	}
}

// Scenario 5: Runs of another workspace are not readable from the console.
func TestRunAuditIsNotReadableAcrossWorkspaces(t *testing.T) {
	client := tests.New(t)
	client.Seed("database")

	member := client.Create(factories.User)
	ws, err := workspace.ProvisionPersonalWorkspace(client.Context(), &member)
	if err != nil {
		t.Fatalf("provision: %v", err)
	}
	other := client.Create(factories.Workspace)
	now := time.Now()
	ownRun := &models.Run{WorkspaceID: ws.ID, Provider: "own-provider", Service: "own-provider", Action: "own.action", Kind: models.RunKindAction, Caller: models.CallerHTTP, Status: models.RunSuccess, CreatedAt: now, UpdatedAt: now}
	foreignRun := &models.Run{WorkspaceID: other.ID, Provider: "foreign-provider", Service: "foreign-provider", Action: "foreign.action", Kind: models.RunKindAction, Caller: models.CallerHTTP, Status: models.RunSuccess, CreatedAt: now, UpdatedAt: now}
	for _, run := range []*models.Run{ownRun, foreignRun} {
		if err := model.Create(client.Context(), run); err != nil {
			t.Fatalf("run: %v", err)
		}
	}

	page := client.ActingAs(&member).Get("/console/runs").AssertOK().AssertInertia("console/Console")
	page.AssertProp("data.runs.0.provider", "own-provider")
	if strings.Contains(page.Body, "foreign-provider") {
		t.Fatal("console leaked a run from another workspace")
	}
}
