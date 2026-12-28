package devtools

import (
	"context"
	"net/http"
	"strings"
	"testing"

	"app/services/contract"
	"app/services/providers/providertest"
)

const uptimerobotTestCredentials = `{"apiKey":"uptimerobot-secret"}`

func newUptimerobotTestExecutor(t *testing.T, handler http.HandlerFunc) *uptimerobotExecutor {
	t.Helper()
	server := providertest.NewProviderTestServer(t, handler)
	executor := NewUptimerobotExecutor()
	executor.client, executor.baseURL = server.Client(), server.URL
	return executor
}

func TestUptimerobotActions(t *testing.T) {
	t.Parallel()

	cases := []struct {
		action, path, wantKey, response string
		input                           map[string]any
	}{
		{action: "uptimerobot.get_account_details", path: "/getAccountDetails", wantKey: "account", response: `{"stat":"ok","account":{"email":"a@b.c"}}`},
		{action: "uptimerobot.list_alert_contacts", path: "/getAlertContacts", wantKey: "alert_contacts", response: `{"stat":"ok","alert_contacts":[{"id":1}],"limit":10}`},
		{action: "uptimerobot.list_monitors", path: "/getMonitors", wantKey: "monitors", response: `{"stat":"ok","monitors":[{"id":2}],"total":1}`,
			input: map[string]any{"limit": 10, "monitor_ids": []any{2, 3}}},
		{action: "uptimerobot.get_monitor", path: "/getMonitors", wantKey: "monitor", response: `{"stat":"ok","monitors":[{"id":2}]}`,
			input: map[string]any{"monitor_id": 2}},
		{action: "uptimerobot.create_monitor", path: "/newMonitor", wantKey: "monitor", response: `{"stat":"ok","monitor":{"id":5}}`,
			input: map[string]any{"friendly_name": "Site", "url": "https://example.com", "type": 1, "alert_contacts": []any{7}}},
		{action: "uptimerobot.update_monitor", path: "/editMonitor", wantKey: "monitor", response: `{"stat":"ok","monitor":{"id":5}}`,
			input: map[string]any{"monitor_id": 5, "friendly_name": "Site"}},
		{action: "uptimerobot.delete_monitor", path: "/deleteMonitor", wantKey: "deleted", response: `{"stat":"ok","monitor":{"id":5}}`,
			input: map[string]any{"monitor_id": 5}},
	}

	for _, tc := range cases {
		t.Run(tc.action, func(t *testing.T) {
			t.Parallel()
			executor := newUptimerobotTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
				if r.Method != http.MethodPost || r.URL.Path != tc.path {
					t.Errorf("request = %s %s, want POST %s", r.Method, r.URL.Path, tc.path)
				}
				if err := r.ParseForm(); err != nil {
					t.Fatalf("ParseForm: %v", err)
				}
				if got := r.Form.Get("api_key"); got != "uptimerobot-secret" {
					t.Errorf("api_key = %q", got)
				}
				if got := r.Form.Get("format"); got != "json" {
					t.Errorf("format = %q", got)
				}
				_, _ = w.Write([]byte(tc.response))
			})
			out, err := executor.Execute(context.Background(), contract.ExecuteRequest{
				ActionID: tc.action, Credentials: uptimerobotTestCredentials, Input: tc.input,
			})
			if err != nil {
				t.Fatalf("Execute: %v", err)
			}
			result, ok := out.(map[string]any)
			if !ok {
				t.Fatalf("output = %T, want object", out)
			}
			if _, ok := result[tc.wantKey]; !ok {
				t.Fatalf("missing %q in %#v", tc.wantKey, result)
			}
		})
	}
}

func TestUptimerobotValidationAndErrors(t *testing.T) {
	t.Parallel()

	executor := newUptimerobotTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusBadRequest)
		_, _ = w.Write([]byte(`{"stat":"fail","error":{"type":"invalid_parameter","message":"bad uptimerobot-secret"}}`))
	})

	_, err := executor.Execute(context.Background(), contract.ExecuteRequest{ActionID: "uptimerobot.get_account_details", Credentials: `bad`})
	providertest.AssertRuntimeCode(t, err, contract.ErrCredentialInvalid.Code)

	_, err = executor.Execute(context.Background(), contract.ExecuteRequest{ActionID: "uptimerobot.get_monitor", Credentials: uptimerobotTestCredentials})
	providertest.AssertRuntimeCode(t, err, contract.ErrInvalidInput.Code)

	_, err = executor.Execute(context.Background(), contract.ExecuteRequest{ActionID: "uptimerobot.unknown", Credentials: uptimerobotTestCredentials})
	providertest.AssertRuntimeCode(t, err, contract.ErrActionNotFound.Code)

	_, err = executor.Execute(context.Background(), contract.ExecuteRequest{ActionID: "uptimerobot.get_account_details", Credentials: uptimerobotTestCredentials})
	providertest.RequireRuntimeStatus(t, err, "provider_error", http.StatusBadRequest)
	if strings.Contains(err.Error(), "uptimerobot-secret") || !strings.Contains(err.Error(), "[REDACTED]") {
		t.Fatalf("secret leaked: %v", err)
	}

	limited := newUptimerobotTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		_, _ = w.Write([]byte(`{"stat":"fail","error":{"type":"rate_limit","message":"slow down"}}`))
	})
	_, err = limited.Execute(context.Background(), contract.ExecuteRequest{ActionID: "uptimerobot.get_account_details", Credentials: uptimerobotTestCredentials})
	providertest.RequireRuntimeStatus(t, err, "rate_limited", http.StatusTooManyRequests)
}
