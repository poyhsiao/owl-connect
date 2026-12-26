package devtools

import (
	"context"
	"net/http"
	"strings"
	"testing"

	"app/services/contract"
	"app/services/providers/providertest"
)

const pulseticTestCredentials = `{"apiKey":"pulsetic-secret"}`

func newPulseticTestExecutor(t *testing.T, handler http.HandlerFunc) *pulseticExecutor {
	t.Helper()
	server := providertest.NewProviderTestServer(t, handler)
	executor := NewPulseticExecutor()
	executor.client, executor.baseURL = server.Client(), server.URL
	return executor
}

func TestPulseticActions(t *testing.T) {
	t.Parallel()

	cases := []struct {
		action string
		input  map[string]any
		path   string
		query  string
		output string
		key    string
	}{
		{"pulsetic.list_monitors", map[string]any{"page": 2, "perPage": 10}, "/monitors", "page=2&per_page=10", `[]`, "monitors"},
		{"pulsetic.get_monitor", map[string]any{"monitorId": 7}, "/monitors/7", "", `{"id":7}`, "monitor"},
		{"pulsetic.get_monitor_stats", map[string]any{"monitorId": 7}, "/monitors/7/stats", "", `{"uptime":99}`, "stats"},
		{"pulsetic.get_monitor_downtime", map[string]any{"monitorId": 7, "seconds": 3600}, "/monitors/7/downtime", "seconds=3600", `42.5`, "downtimeSeconds"},
		{"pulsetic.list_monitor_snapshots", map[string]any{"monitorId": 7, "startTime": "2026-01-01", "endTime": "2026-01-02", "page": 1, "perPage": 5}, "/monitors/7/snapshots", "end_dt=2026-01-02&page=1&per_page=5&start_dt=2026-01-01", `[]`, "snapshots"},
		{"pulsetic.list_monitor_checks", map[string]any{"monitorId": 7, "startTime": "2026-01-01", "endTime": "2026-01-02", "nodes": []any{"us", "eu"}, "responseCodes": []any{200}}, "/monitors/7/checks", "end_dt=2026-01-02&nodes%5B%5D=us&nodes%5B%5D=eu&response_codes%5B%5D=200&start_dt=2026-01-01", `[]`, "checks"},
		{"pulsetic.list_monitor_events", map[string]any{"monitorId": 7, "startTime": "2026-01-01", "endTime": "2026-01-02", "eventType": "down"}, "/monitors/7/events", "end_dt=2026-01-02&monitor_event_type=down&start_dt=2026-01-01", `[]`, "events"},
	}

	for _, tc := range cases {
		t.Run(tc.action, func(t *testing.T) {
			called := false
			executor := newPulseticTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
				called = true
				if r.Method != http.MethodGet || r.URL.Path != tc.path || r.URL.RawQuery != tc.query {
					t.Errorf("%s %s?%s, want GET %s?%s", r.Method, r.URL.Path, r.URL.RawQuery, tc.path, tc.query)
				}
				if r.Header.Get("Authorization") != "pulsetic-secret" {
					t.Error("missing Authorization")
				}
				w.Header().Set("Content-Type", "application/json")
				_, _ = w.Write([]byte(tc.output))
			})
			out, err := executor.Execute(context.Background(), contract.ExecuteRequest{
				ActionID: tc.action, Input: tc.input, Credentials: pulseticTestCredentials,
			})
			if err != nil {
				t.Fatalf("Execute: %v", err)
			}
			if !called {
				t.Fatal("upstream not called")
			}
			result, ok := out.(map[string]any)
			if !ok || result[tc.key] == nil {
				t.Fatalf("output = %v, want key %q", out, tc.key)
			}
		})
	}
}

func TestPulseticValidationAndErrors(t *testing.T) {
	t.Parallel()

	executor := newPulseticTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusUnauthorized)
		_, _ = w.Write([]byte(`{"error":"pulsetic-secret rejected"}`))
	})
	for _, tc := range []struct {
		action string
		input  map[string]any
	}{
		{"pulsetic.get_monitor", map[string]any{"monitorId": 0}},
		{"pulsetic.get_monitor_downtime", map[string]any{"monitorId": -1}},
		{"pulsetic.list_monitor_checks", map[string]any{"startTime": "2026-01-01", "endTime": "2026-01-02"}},
	} {
		_, err := executor.Execute(context.Background(), contract.ExecuteRequest{
			ActionID: tc.action, Input: tc.input, Credentials: pulseticTestCredentials,
		})
		providertest.AssertRuntimeCode(t, err, contract.ErrInvalidInput.Code)
	}

	_, err := executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID: "pulsetic.list_monitors", Credentials: `bad`,
	})
	providertest.AssertRuntimeCode(t, err, contract.ErrCredentialInvalid.Code)

	_, err = executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID: "pulsetic.list_monitors", Credentials: pulseticTestCredentials,
	})
	providertest.AssertRuntimeCode(t, err, "provider_error")
	if !strings.Contains(err.Error(), "[REDACTED]") || strings.Contains(err.Error(), "pulsetic-secret") {
		t.Fatalf("secret leaked: %v", err)
	}

	_, err = executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID: "pulsetic.unknown", Credentials: pulseticTestCredentials,
	})
	providertest.AssertRuntimeCode(t, err, contract.ErrActionNotFound.Code)

	limited := newPulseticTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusTooManyRequests)
		_, _ = w.Write([]byte(`{"error":"slow down"}`))
	})
	_, err = limited.Execute(context.Background(), contract.ExecuteRequest{
		ActionID: "pulsetic.list_monitors", Credentials: pulseticTestCredentials,
	})
	providertest.RequireRuntimeStatus(t, err, "rate_limited", http.StatusTooManyRequests)
}
