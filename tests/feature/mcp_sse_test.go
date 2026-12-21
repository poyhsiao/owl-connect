package feature_test

import (
	"bytes"
	"context"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
	"time"

	"app/handlers/mcp"
	"app/tests"
)

// sseRecorder is a non-blocking http.ResponseWriter for the SSE handshake:
// the handler keeps the request open until its context ends, so the test
// reads what was written while it waits.
type sseRecorder struct {
	mu     sync.Mutex
	header http.Header
	status int
	body   bytes.Buffer
}

func newSSERecorder() *sseRecorder { return &sseRecorder{header: http.Header{}} }

func (w *sseRecorder) Header() http.Header { return w.header }

func (w *sseRecorder) WriteHeader(status int) {
	w.mu.Lock()
	defer w.mu.Unlock()
	w.status = status
}

func (w *sseRecorder) Write(p []byte) (int, error) {
	w.mu.Lock()
	defer w.mu.Unlock()
	if w.status == 0 {
		w.status = http.StatusOK
	}

	return w.body.Write(p)
}

func (w *sseRecorder) Flush() {}

func (w *sseRecorder) snapshot() (int, string, http.Header) {
	w.mu.Lock()
	defer w.mu.Unlock()

	return w.status, w.body.String(), w.header.Clone()
}

// The SSE transport connects and announces its message endpoint as the first
// event.
func TestMCPSSEConnectsAndAnnouncesEndpoint(t *testing.T) {
	app := tests.New(t)
	ctx, cancel := context.WithCancel(app.Context())
	defer cancel()

	recorder := newSSERecorder()
	request := httptest.NewRequest(http.MethodGet, "/mcp/sse", nil).WithContext(ctx)
	done := make(chan struct{})
	go func() {
		mcp.SSE().ServeHTTP(recorder, request)
		close(done)
	}()

	var body string
	deadline := time.Now().Add(2 * time.Second)
	for time.Now().Before(deadline) {
		_, body, _ = recorder.snapshot()
		if strings.Contains(body, "event: endpoint") {
			break
		}
		time.Sleep(10 * time.Millisecond)
	}
	cancel()
	select {
	case <-done:
	case <-time.After(2 * time.Second):
		t.Fatal("SSE handler did not stop after the request context ended")
	}

	status, body, header := recorder.snapshot()
	if status != http.StatusOK {
		t.Fatalf("status = %d, want 200", status)
	}
	if contentType := header.Get("Content-Type"); contentType != "text/event-stream" {
		t.Fatalf("content type = %q, want text/event-stream", contentType)
	}
	if !strings.Contains(body, "event: endpoint") || !strings.Contains(body, "sessionid=") {
		t.Fatalf("body = %q, want an endpoint event with a session id", body)
	}
}
