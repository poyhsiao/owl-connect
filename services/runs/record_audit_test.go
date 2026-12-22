package runs

import (
	"bytes"
	"context"
	"errors"
	"log/slog"
	"strings"
	"testing"

	"app/models"
)

type fakeRunWriter struct {
	err      error
	outcomes []Outcome
}

func (f *fakeRunWriter) Record(_ context.Context, outcome Outcome) error {
	f.outcomes = append(f.outcomes, outcome)

	return f.err
}

func TestRecordAuditReportsWriteFailure(t *testing.T) {
	var logs bytes.Buffer
	logger := slog.New(slog.NewTextHandler(&logs, nil))
	writer := &fakeRunWriter{err: errors.New("audit store down")}

	RecordAudit(context.Background(), logger, writer, Outcome{WorkspaceID: 5, Kind: models.RunKindProxy, Action: "proxy"})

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
	var logs bytes.Buffer
	logger := slog.New(slog.NewTextHandler(&logs, nil))
	writer := &fakeRunWriter{}

	RecordAudit(context.Background(), logger, writer, Outcome{Kind: models.RunKindTrigger, Action: "example.poll"})

	if len(writer.outcomes) != 1 {
		t.Fatalf("outcomes = %+v, want one", writer.outcomes)
	}
	if logs.Len() != 0 {
		t.Fatalf("log = %q, want no audit noise for a successful write", logs.String())
	}
}
