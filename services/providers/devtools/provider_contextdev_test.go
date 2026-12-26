package devtools

import (
	"context"
	"io"
	"net/http"
	"strings"
	"testing"

	"app/services/contract"
	"app/services/providers/providertest"
)

const contextdevTestCredentials = `{"apiKey":"contextdev-secret"}`

func newContextdevTestExecutor(t *testing.T, handler http.HandlerFunc) *contextdevExecutor {
	t.Helper()

	server := providertest.NewProviderTestServer(t, handler)
	executor := NewContextdevExecutor()
	executor.client, executor.baseURL = server.Client(), server.URL

	return executor
}

func TestContextdevEndpointActions(t *testing.T) {
	t.Parallel()

	var seen []string
	executor := newContextdevTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		seen = append(seen, r.Method+" "+r.URL.Path)
		if r.Header.Get("Authorization") != "Bearer contextdev-secret" {
			t.Errorf("authorization = %q", r.Header.Get("Authorization"))
		}
		switch r.URL.Path {
		case "/org/usage":
			_, _ = io.WriteString(w, `{"data":{"credits":10}}`)
		case "/monitors/changes/chg-1":
			if r.Method != http.MethodGet {
				t.Errorf("method = %s", r.Method)
			}
			_, _ = io.WriteString(w, `{"data":{"id":"chg-1"}}`)
		case "/monitors/changes":
			if r.URL.Query().Get("limit") != "5" {
				t.Errorf("query = %v", r.URL.Query())
			}
			_, _ = io.WriteString(w, `{"data":[]}`)
		case "/monitors/mon-1/run":
			if r.Method != http.MethodPost {
				t.Errorf("method = %s", r.Method)
			}
			_, _ = io.WriteString(w, `{"data":{"run":"run-1"}}`)
		case "/batch/submit":
			if r.Header.Get("Idempotency-Key") != "idem-1" {
				t.Errorf("idempotency = %q", r.Header.Get("Idempotency-Key"))
			}
			_, _ = io.WriteString(w, `{"data":{"batch":"b1"}}`)
		case "/feedback":
			if r.Method != http.MethodPost {
				t.Errorf("method = %s", r.Method)
			}
			_, _ = io.WriteString(w, `{"data":{"ok":true}}`)
		case "/web/scrape":
			_, _ = io.WriteString(w, `{"data":{"html":"<html/>"}}`)
		default:
			t.Errorf("unexpected %s %s", r.Method, r.URL.Path)
			_, _ = io.WriteString(w, `{"data":{}}`)
		}
	})

	for _, test := range []struct {
		action string
		input  map[string]any
	}{
		{"contextdev.get_usage", nil},
		{"contextdev.get_change", map[string]any{"change_id": "chg-1"}},
		{"contextdev.list_changes", map[string]any{"limit": float64(5)}},
		{"contextdev.run_monitor_now", map[string]any{"monitor_id": "mon-1"}},
		{"contextdev.submit_batch", map[string]any{"idempotencyKey": "idem-1"}},
		{"contextdev.submit_feedback", map[string]any{"feedback": "good"}},
		{"contextdev.scrape_web", map[string]any{"url": "https://example.com"}},
	} {
		if _, err := executor.Execute(context.Background(), contract.ExecuteRequest{
			ActionID: test.action, Input: test.input, Credentials: contextdevTestCredentials,
		}); err != nil {
			t.Fatalf("%s: %v", test.action, err)
		}
	}
	if len(seen) != 7 {
		t.Fatalf("seen = %v", seen)
	}
}

func TestContextdevValidationCredentialsAndErrors(t *testing.T) {
	t.Parallel()

	executor := newContextdevTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusUnauthorized)
		_, _ = io.WriteString(w, `{"error_code":"NOT_FOUND: contextdev-secret"}`)
	})

	for _, test := range []struct {
		action      string
		input       map[string]any
		credentials string
		code        string
		status      int
	}{
		{"contextdev.get_change", nil, contextdevTestCredentials, "invalid_input", http.StatusUnprocessableEntity},
		{"contextdev.get_change", map[string]any{"change_id": ".."}, contextdevTestCredentials, "invalid_input", http.StatusUnprocessableEntity},
		{"contextdev.get_usage", nil, "", "connection_credential_invalid", http.StatusUnprocessableEntity},
		{"contextdev.unknown_action", nil, contextdevTestCredentials, "action_not_found", http.StatusNotFound},
	} {
		_, err := executor.Execute(context.Background(), contract.ExecuteRequest{
			ActionID: test.action, Input: test.input, Credentials: test.credentials,
		})
		providertest.RequireRuntimeStatus(t, err, test.code, test.status)
	}

	_, err := executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID: "contextdev.get_usage", Credentials: contextdevTestCredentials,
	})
	providertest.RequireRuntimeStatus(t, err, "provider_error", http.StatusBadGateway)
	if got := err.Error(); strings.Contains(got, "contextdev-secret") || !strings.Contains(got, "[REDACTED]") {
		t.Fatalf("message = %q", got)
	}
}
