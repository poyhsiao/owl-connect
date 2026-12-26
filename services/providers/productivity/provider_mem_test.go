package productivity

import (
	"context"
	"io"
	"net/http"
	"strings"
	"testing"

	"app/services/contract"
	"app/services/providers/providertest"
)

const memTestCredentials = `{"apiKey":"mem-secret"}`

func TestMemExecutorActions(t *testing.T) {
	t.Parallel()

	var lastRequest *http.Request
	var lastBody string
	status := http.StatusOK
	body := `{"request_id":"r1"}`
	server := providertest.NewProviderTestServer(t, func(w http.ResponseWriter, r *http.Request) {
		lastRequest = r
		raw, _ := io.ReadAll(r.Body)
		lastBody = string(raw)
		w.WriteHeader(status)
		_, _ = io.WriteString(w, body)
	})

	executor := NewMemExecutor()
	executor.client, executor.baseURL = server.Client(), server.URL
	execute := func(action string, credentials string, input map[string]any) (any, error) {
		t.Helper()

		return executor.Execute(context.Background(), contract.ExecuteRequest{
			ActionID:    action,
			Input:       input,
			Credentials: credentials,
		})
	}

	status, body = http.StatusOK, `{"request_id":"r1","id":"n1","content":"hello"}`
	out, err := execute("mem.create_note", memTestCredentials, map[string]any{
		"content": "hello", "collection_titles": []any{"work"},
	})
	if err != nil {
		t.Fatalf("create_note: %v", err)
	}
	if lastRequest.Method != http.MethodPost || lastRequest.URL.Path != "/notes" || lastRequest.Header.Get("Authorization") != "Bearer mem-secret" {
		t.Fatalf("create_note = %s %s", lastRequest.Method, lastRequest.URL.Path)
	}
	if !strings.Contains(lastBody, `"content":"hello"`) {
		t.Fatalf("create_note body = %s", lastBody)
	}
	result, _ := out.(map[string]any)
	if result["id"] != "n1" {
		t.Fatalf("create_note = %#v", result)
	}

	status, body = http.StatusOK, `{"request_id":"r2","results":[{"id":"n1"}],"total":1}`
	if _, err := execute("mem.list_notes", memTestCredentials, map[string]any{"limit": 5, "page": 1}); err != nil {
		t.Fatalf("list_notes: %v", err)
	}
	if lastRequest.URL.Query().Get("limit") != "5" || lastRequest.URL.Query().Get("page") != "1" {
		t.Fatalf("list_notes query = %s", lastRequest.URL.RawQuery)
	}

	status, body = http.StatusOK, `{"request_id":"r3","id":"n1"}`
	if _, err := execute("mem.read_note", memTestCredentials, map[string]any{"note_id": "n1"}); err != nil {
		t.Fatalf("read_note: %v", err)
	}
	if lastRequest.URL.Path != "/notes/n1" {
		t.Fatalf("read_note path = %s", lastRequest.URL.Path)
	}

	status, body = http.StatusOK, `{"request_id":"r4","results":[],"total":0,"offset":0,"limit":10,"has_next_page":false}`
	if _, err := execute("mem.search_notes", memTestCredentials, map[string]any{
		"query": "hello", "limit": 10, "offset": 0, "snapshot_id": "s1",
	}); err != nil {
		t.Fatalf("search_notes: %v", err)
	}
	if lastRequest.Method != http.MethodPost || lastRequest.URL.Path != "/notes/search" || lastRequest.URL.Query().Get("snapshot_id") != "s1" || strings.Contains(lastBody, `"limit"`) {
		t.Fatalf("search_notes = %s %s %s", lastRequest.Method, lastRequest.URL.RawQuery, lastBody)
	}

	status, body = http.StatusOK, `{"request_id":"r5","id":"n1","content":"changed","version":2}`
	if _, err := execute("mem.update_note", memTestCredentials, map[string]any{"note_id": "n1", "content": "changed", "version": 1}); err != nil {
		t.Fatalf("update_note: %v", err)
	}
	if lastRequest.Method != http.MethodPatch || lastRequest.URL.Path != "/notes/n1" || strings.Contains(lastBody, `"note_id"`) {
		t.Fatalf("update_note = %s %s %s", lastRequest.Method, lastRequest.URL.Path, lastBody)
	}

	for _, tc := range []struct{ action, suffix string }{
		{"mem.trash_note", "/notes/n1/trash"},
		{"mem.restore_note", "/notes/n1/restore"},
		{"mem.delete_note", "/notes/n1"},
	} {
		wantMethod := http.MethodDelete
		if tc.action != "mem.delete_note" {
			wantMethod = http.MethodPost
		}
		if _, err := execute(tc.action, memTestCredentials, map[string]any{"note_id": "n1"}); err != nil {
			t.Fatalf("%s: %v", tc.action, err)
		}
		if lastRequest.Method != wantMethod || lastRequest.URL.Path != tc.suffix {
			t.Fatalf("%s = %s %s", tc.action, lastRequest.Method, lastRequest.URL.Path)
		}
	}

	status, body = http.StatusUnauthorized, `{"error":{"message":"invalid token mem-secret"}}`
	_, err = execute("mem.list_notes", memTestCredentials, nil)
	providertest.RequireRuntimeStatus(t, err, "provider_error", http.StatusBadGateway)
	if strings.Contains(err.Error(), "mem-secret") {
		t.Fatalf("secret leaked: %v", err)
	}
	status, body = http.StatusTooManyRequests, `{"message":"slow down"}`
	_, err = execute("mem.list_notes", memTestCredentials, nil)
	providertest.AssertRuntimeCode(t, err, "rate_limited")
	_, err = execute("mem.list_notes", `{}`, nil)
	providertest.AssertRuntimeCode(t, err, "connection_credential_invalid")
	_, err = execute("mem.read_note", memTestCredentials, nil)
	providertest.AssertRuntimeCode(t, err, "invalid_input")
	_, err = execute("mem.search_notes", memTestCredentials, map[string]any{"query": "   "})
	providertest.AssertRuntimeCode(t, err, "invalid_input")
	_, err = execute("mem.search_notes", memTestCredentials, map[string]any{"query": "hi", "offset": 5})
	providertest.AssertRuntimeCode(t, err, "invalid_input")
}
