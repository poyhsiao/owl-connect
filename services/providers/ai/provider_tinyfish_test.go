package ai

import (
	"context"
	"net/http"
	"strings"
	"testing"

	"app/services/contract"
	"app/services/providers/providertest"
)

const tinyfishTestCredentials = `{"apiKey":"tinyfish-secret"}`

func newTinyFishTestExecutor(t *testing.T, handler http.HandlerFunc) *tinyfishExecutor {
	t.Helper()

	server := providertest.NewProviderTestServer(t, handler)
	executor := NewTinyFishExecutor()
	executor.client = server.Client()
	for key := range executor.origins {
		executor.origins[key] = server.URL
	}
	return executor
}

func TestTinyFishActions(t *testing.T) {
	t.Parallel()

	cases := []struct {
		action     string
		input      map[string]any
		wantMethod string
		wantPath   string
		wantQuery  map[string]string
	}{
		{action: "tinyfish.submit_run", input: map[string]any{"url": "https://example.com", "goal": "find price"}, wantMethod: http.MethodPost, wantPath: "/v1/automation/run-async"},
		{action: "tinyfish.list_runs", input: map[string]any{"limit": float64(5)}, wantMethod: http.MethodGet, wantPath: "/v1/runs", wantQuery: map[string]string{"limit": "5"}},
		{action: "tinyfish.get_run", input: map[string]any{"id": "r1"}, wantMethod: http.MethodGet, wantPath: "/v1/runs/r1"},
		{action: "tinyfish.cancel_run", input: map[string]any{"id": "r1"}, wantMethod: http.MethodPost, wantPath: "/v1/runs/r1/cancel"},
		{action: "tinyfish.get_step_screenshot", input: map[string]any{"id": "r1", "stepId": "s1"}, wantMethod: http.MethodGet, wantPath: "/v1/runs/r1/steps/s1/screenshot"},
		{action: "tinyfish.search", input: map[string]any{"query": "owl"}, wantMethod: http.MethodGet, wantPath: "/"},
		{action: "tinyfish.fetch_urls", input: map[string]any{"urls": []any{"https://example.com"}}, wantMethod: http.MethodPost, wantPath: "/"},
		{action: "tinyfish.start_research", input: map[string]any{"query": "owl"}, wantMethod: http.MethodPost, wantPath: "/v1/automation/run-research-async"},
		{action: "tinyfish.create_monitor", wantMethod: http.MethodPost, wantPath: "/v1/monitors"},
		{action: "tinyfish.list_monitors", wantMethod: http.MethodGet, wantPath: "/v1/monitors"},
		{action: "tinyfish.update_monitor", input: map[string]any{"id": "m1"}, wantMethod: http.MethodPatch, wantPath: "/v1/monitors/m1"},
		{action: "tinyfish.delete_monitor", input: map[string]any{"id": "m1"}, wantMethod: http.MethodDelete, wantPath: "/v1/monitors/m1"},
		{action: "tinyfish.create_profile", wantMethod: http.MethodPost, wantPath: "/v1/profiles"},
		{action: "tinyfish.delete_profile_domain", input: map[string]any{"profileId": "p1", "domain": "example.com"}, wantMethod: http.MethodDelete, wantPath: "/v1/profiles/p1/domains/example.com"},
		{action: "tinyfish.top_up_wallet", input: map[string]any{"amount": float64(20), "paymentAuthorization": "pay-1"}, wantMethod: http.MethodPost, wantPath: "/v1/wallet/top-up"},
		{action: "tinyfish.list_browser_usage", wantMethod: http.MethodGet, wantPath: "/usage"},
		{action: "tinyfish.terminate_browser_session", input: map[string]any{"sessionId": "s1"}, wantMethod: http.MethodDelete, wantPath: "/s1"},
	}

	for _, tc := range cases {
		t.Run(tc.action, func(t *testing.T) {
			t.Parallel()
			executor := newTinyFishTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
				if r.Method != tc.wantMethod || r.URL.Path != tc.wantPath {
					t.Errorf("request = %s %s, want %s %s", r.Method, r.URL.Path, tc.wantMethod, tc.wantPath)
				}
				if got := r.Header.Get("X-API-Key"); got != "tinyfish-secret" {
					t.Errorf("X-API-Key = %q", got)
				}
				if tc.action == "tinyfish.top_up_wallet" && r.Header.Get("Payment-Authorization") != "pay-1" {
					t.Errorf("Payment-Authorization = %q", r.Header.Get("Payment-Authorization"))
				}
				for key, want := range tc.wantQuery {
					if got := r.URL.Query().Get(key); got != want {
						t.Errorf("query[%s] = %q, want %q", key, got, want)
					}
				}
				_, _ = w.Write([]byte(`{"run_id":"r1","research_run_id":"rr1","run_ids":["r1"]}`))
			})
			out, err := executor.Execute(context.Background(), contract.ExecuteRequest{
				ActionID: tc.action, Credentials: tinyfishTestCredentials, Input: tc.input,
			})
			if err != nil {
				t.Fatalf("Execute: %v", err)
			}
			if _, ok := out.(map[string]any); !ok {
				t.Fatalf("output = %T, want object", out)
			}
		})
	}
}

func TestTinyFishAllActionsCallable(t *testing.T) {
	t.Parallel()

	executor := newTinyFishTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		_, _ = w.Write([]byte(`{"ok":true,"run_id":"r1","research_run_id":"rr1","run_ids":["r1"]}`))
	})
	for action, route := range tinyfishRoutes {
		input := map[string]any{"id": "x1", "stepId": "s1", "research_run_id": "rr1", "profileId": "p1", "domain": "example.com", "connectionId": "c1", "sessionId": "s1", "amount": float64(20)}
		for _, key := range route.pathKeys {
			input[key] = "x1"
		}
		out, err := executor.Execute(context.Background(), contract.ExecuteRequest{
			ActionID: action, Credentials: tinyfishTestCredentials, Input: input,
		})
		if err != nil {
			t.Errorf("%s: %v", action, err)
			continue
		}
		if _, ok := out.(map[string]any); !ok {
			t.Errorf("%s: output = %T, want object", action, out)
		}
	}
}

func TestTinyFishValidationAndErrors(t *testing.T) {
	t.Parallel()

	executor := newTinyFishTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusUnauthorized)
		_, _ = w.Write([]byte(`{"error":{"code":"INVALID_API_KEY","message":"tinyfish-secret rejected"}}`))
	})

	_, err := executor.Execute(context.Background(), contract.ExecuteRequest{ActionID: "tinyfish.list_runs", Credentials: "bad"})
	providertest.AssertRuntimeCode(t, err, contract.ErrCredentialInvalid.Code)

	_, err = executor.Execute(context.Background(), contract.ExecuteRequest{ActionID: "tinyfish.get_run", Credentials: tinyfishTestCredentials})
	providertest.AssertRuntimeCode(t, err, contract.ErrInvalidInput.Code)

	_, err = executor.Execute(context.Background(), contract.ExecuteRequest{ActionID: "tinyfish.top_up_wallet", Credentials: tinyfishTestCredentials, Input: map[string]any{"amount": float64(1)}})
	providertest.AssertRuntimeCode(t, err, contract.ErrInvalidInput.Code)

	_, err = executor.Execute(context.Background(), contract.ExecuteRequest{ActionID: "tinyfish.list_runs", Credentials: tinyfishTestCredentials})
	providertest.AssertRuntimeCode(t, err, contract.ErrProviderRequest.Code)
	if !strings.Contains(err.Error(), "[REDACTED]") || strings.Contains(err.Error(), "tinyfish-secret") {
		t.Fatalf("secret leaked: %v", err)
	}

	_, err = executor.Execute(context.Background(), contract.ExecuteRequest{ActionID: "tinyfish.unknown", Credentials: tinyfishTestCredentials})
	providertest.AssertRuntimeCode(t, err, contract.ErrActionNotFound.Code)
}
