package services

import (
	"bytes"
	"context"
	"log/slog"
	"strings"
	"testing"

	"app/models"
)

func TestRunOutcomeNormalizesIntoRun(t *testing.T) {
	tokenID := int64(7)
	connection := &models.Connection{ID: 11, Revision: 3}
	outcome := RunOutcome{
		WorkspaceID:    5,
		RuntimeTokenID: &tokenID,
		Provider:       "example",
		Action:         "example.echo",
		Connection:     connection,
		Input:          map[string]any{"hello": "world", "password": "hunter2"},
		Output:         map[string]any{"ok": true},
		DurationMs:     42,
	}

	run := outcome.run()

	if run.WorkspaceID != 5 || run.Provider != "example" || run.Service != "example" || run.Action != "example.echo" {
		t.Fatalf("run = %+v, want the outcome's workspace, provider and action", run)
	}
	if run.Kind != models.RunKindAction || run.Caller != models.CallerHTTP {
		t.Fatalf("kind, caller = %s, %s, want action, http defaults", run.Kind, run.Caller)
	}
	if run.Status != models.RunSuccess || run.DurationMs == nil || *run.DurationMs != 42 {
		t.Fatalf("run = %+v, want a successful run of 42ms", run)
	}
	if run.ConnectionID == nil || *run.ConnectionID != 11 {
		t.Fatalf("connection = %v, want 11", run.ConnectionID)
	}
	if run.RuntimeTokenID == nil || *run.RuntimeTokenID != 7 {
		t.Fatalf("runtime token = %v, want 7", run.RuntimeTokenID)
	}
	if run.InputSummary == nil || strings.Contains(*run.InputSummary, "hunter2") {
		t.Fatalf("input summary = %v, leaks the credential", run.InputSummary)
	}
	if run.OutputSummary == nil || !strings.Contains(*run.OutputSummary, `"ok":true`) {
		t.Fatalf("output summary = %v, want the redacted output", run.OutputSummary)
	}
}

func TestRunOutcomeKeepsFailureAuditWithoutErrorText(t *testing.T) {
	outcome := RunOutcome{
		Action: "example.echo",
		Err:    &RuntimeError{Code: "policy_denied", Status: 403, Message: "token hunter2 was denied"},
	}

	run := outcome.run()

	if run.Status != models.RunFailed {
		t.Fatalf("status = %s, want failed", run.Status)
	}
	if run.ErrorMessage == nil || !strings.Contains(*run.ErrorMessage, "policy_denied") {
		t.Fatalf("error message = %v, want the policy_denied code", run.ErrorMessage)
	}
	if run.ErrorMessage != nil && strings.Contains(*run.ErrorMessage, "hunter2") {
		t.Fatalf("error message = %s, leaks the original error text", *run.ErrorMessage)
	}
	if run.InputSummary != nil || run.OutputSummary != nil {
		t.Fatalf("summaries = %v, %v, want none for a failure", run.InputSummary, run.OutputSummary)
	}
}

func TestRunOutcomeHTTPStatus(t *testing.T) {
	tests := []struct {
		name   string
		status int
		err    error
		want   int
	}{
		{name: "success", status: 200, want: 200},
		{name: "success without a status", want: 200},
		{name: "runtime error", status: 200, err: &RuntimeError{Code: "policy_denied", Status: 403}, want: 403},
		{name: "executor error", err: errString("boom"), want: 502},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			outcome := RunOutcome{Status: tt.status, Err: tt.err}
			if got := outcome.HTTPStatus(); got != tt.want {
				t.Fatalf("HTTPStatus() = %d, want %d", got, tt.want)
			}
		})
	}
}

type errString string

func (e errString) Error() string { return string(e) }

type fakeRunWriter struct {
	err      error
	outcomes []RunOutcome
}

func (f *fakeRunWriter) Record(_ context.Context, outcome RunOutcome) error {
	f.outcomes = append(f.outcomes, outcome)

	return f.err
}

func captureLogs(t *testing.T) *bytes.Buffer {
	t.Helper()

	var buf bytes.Buffer
	previous := slog.Default()
	slog.SetDefault(slog.New(slog.NewTextHandler(&buf, nil)))
	t.Cleanup(func() { slog.SetDefault(previous) })

	return &buf
}

func TestRecordAuditReportsWriteFailure(t *testing.T) {
	logs := captureLogs(t)
	writer := &fakeRunWriter{err: errString("audit store down")}

	recordAudit(context.Background(), writer, RunOutcome{WorkspaceID: 5, Kind: models.RunKindProxy, Action: "proxy"})

	if len(writer.outcomes) != 1 || writer.outcomes[0].Action != "proxy" {
		t.Fatalf("outcomes = %+v, want the proxy outcome recorded once", writer.outcomes)
	}
	log := logs.String()
	for _, want := range []string{"run audit failed", "audit store down", "proxy", "workspace_id=5"} {
		if !strings.Contains(log, want) {
			t.Fatalf("log = %q, want it to contain %q", log, want)
		}
	}
}

func TestRecordAuditStaysQuietOnSuccess(t *testing.T) {
	logs := captureLogs(t)
	writer := &fakeRunWriter{}

	recordAudit(context.Background(), writer, RunOutcome{Kind: models.RunKindTrigger, Action: "example.poll"})

	if len(writer.outcomes) != 1 {
		t.Fatalf("outcomes = %+v, want one", writer.outcomes)
	}
	if logs.Len() != 0 {
		t.Fatalf("log = %q, want no audit noise for a successful write", logs.String())
	}
}
