package devtools

import (
	"context"
	"encoding/json"
	"net/http"
	"strings"
	"testing"

	"app/services/contract"
	"app/services/providers/providertest"
)

const triggerDevTestCredentials = `{"apiKey":"trigger-secret"}`

func newTriggerDevTestExecutor(t *testing.T, handler http.HandlerFunc) *triggerDevExecutor {
	t.Helper()
	server := providertest.NewProviderTestServer(t, handler)
	executor := NewTriggerDevExecutor()
	executor.client, executor.baseURL = server.Client(), server.URL
	return executor
}

func TestTriggerDevActions(t *testing.T) {
	t.Parallel()

	cases := []struct {
		action   string
		input    map[string]any
		method   string
		wantPath string
	}{
		{"trigger_dev.list_runs", map[string]any{"pageSize": 10, "statuses": []any{"SUCCESS", "FAILED"}, "isTest": false}, http.MethodGet, "/api/v1/runs"},
		{"trigger_dev.get_run", map[string]any{"runId": "run_1"}, http.MethodGet, "/api/v3/runs/run_1"},
		{"trigger_dev.get_run_result", map[string]any{"runId": "run_1"}, http.MethodGet, "/api/v1/runs/run_1/result"},
		{"trigger_dev.trigger_task", map[string]any{"taskIdentifier": "my-task", "payload": map[string]any{"a": 1}}, http.MethodPost, "/api/v1/tasks/my-task/trigger"},
		{"trigger_dev.cancel_run", map[string]any{"runId": "run_1"}, http.MethodPost, "/api/v2/runs/run_1/cancel"},
		{"trigger_dev.replay_run", map[string]any{"runId": "run_1"}, http.MethodPost, "/api/v1/runs/run_1/replay"},
	}

	for _, tc := range cases {
		t.Run(tc.action, func(t *testing.T) {
			t.Parallel()
			executor := newTriggerDevTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
				if r.Method != tc.method || r.URL.Path != tc.wantPath {
					t.Errorf("request = %s %s, want %s %s", r.Method, r.URL.Path, tc.method, tc.wantPath)
				}
				if got := r.Header.Get("Authorization"); got != "Bearer trigger-secret" {
					t.Errorf("authorization = %q", got)
				}
				if tc.action == "trigger_dev.list_runs" {
					if got := r.URL.Query().Get("filter[status]"); got != "SUCCESS,FAILED" {
						t.Errorf("filter[status] = %q", got)
					}
					if got := r.URL.Query().Get("page[size]"); got != "10" {
						t.Errorf("page[size] = %q", got)
					}
				}
				if tc.action == "trigger_dev.trigger_task" {
					var body map[string]any
					if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
						t.Errorf("body decode: %v", err)
					}
					if body["payload"] == nil {
						t.Errorf("body = %v", body)
					}
				}
				_, _ = w.Write([]byte(`{"data":[{"id":"run_1"}],"pagination":{}}`))
			})
			out, err := executor.Execute(context.Background(), contract.ExecuteRequest{
				ActionID: tc.action, Credentials: triggerDevTestCredentials, Input: tc.input,
			})
			if err != nil {
				t.Fatalf("Execute: %v", err)
			}
			record := out.(map[string]any)
			if tc.action == "trigger_dev.list_runs" {
				if _, ok := record["runs"]; !ok {
					t.Fatalf("missing runs: %v", record)
				}
			} else if _, ok := record["data"]; !ok {
				t.Fatalf("missing data: %v", record)
			}
		})
	}
}

func TestTriggerDevValidationAndErrors(t *testing.T) {
	t.Parallel()

	executor := newTriggerDevTestExecutor(t, func(w http.ResponseWriter, _ *http.Request) {
		w.WriteHeader(http.StatusUnauthorized)
		_, _ = w.Write([]byte(`{"error":{"message":"trigger-secret rejected"}}`))
	})

	_, err := executor.Execute(context.Background(), contract.ExecuteRequest{ActionID: "trigger_dev.list_runs", Credentials: "bad"})
	providertest.AssertRuntimeCode(t, err, contract.ErrCredentialInvalid.Code)

	_, err = executor.Execute(context.Background(), contract.ExecuteRequest{ActionID: "trigger_dev.get_run", Credentials: triggerDevTestCredentials})
	providertest.AssertRuntimeCode(t, err, contract.ErrInvalidInput.Code)

	_, err = executor.Execute(context.Background(), contract.ExecuteRequest{ActionID: "trigger_dev.list_runs", Credentials: triggerDevTestCredentials})
	providertest.AssertRuntimeCode(t, err, contract.ErrProviderRequest.Code)
	if !strings.Contains(err.Error(), "[REDACTED]") || strings.Contains(err.Error(), "trigger-secret") {
		t.Fatalf("secret leaked: %v", err)
	}

	_, err = executor.Execute(context.Background(), contract.ExecuteRequest{ActionID: "trigger_dev.unknown", Credentials: triggerDevTestCredentials})
	providertest.AssertRuntimeCode(t, err, contract.ErrActionNotFound.Code)
}
