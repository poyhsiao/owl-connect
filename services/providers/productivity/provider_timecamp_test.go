package productivity

import (
	"context"
	"encoding/json"
	"net/http"
	"strings"
	"testing"

	"app/services/contract"
	"app/services/providers/providertest"
)

const timecampTestCredentials = `{"apiKey":"timecamp-secret"}`

func newTimecampTestExecutor(t *testing.T, handler http.HandlerFunc) *timecampExecutor {
	t.Helper()

	server := providertest.NewProviderTestServer(t, handler)
	executor := NewTimecampExecutor()
	executor.client, executor.baseURL = server.Client(), server.URL
	return executor
}

func TestTimecampActions(t *testing.T) {
	t.Parallel()

	cases := []struct {
		action     string
		input      map[string]any
		wantMethod string
		wantPath   string
		wantQuery  map[string]string
		wantBody   map[string]any
	}{
		{action: "timecamp.get_current_user", wantPath: "/me"},
		{action: "timecamp.list_users", input: map[string]any{"activeOnly": true}, wantPath: "/users", wantQuery: map[string]string{"active_only": "true"}},
		{action: "timecamp.list_tasks", input: map[string]any{"status": "open"}, wantPath: "/tasks", wantQuery: map[string]string{"status": "open"}},
		{action: "timecamp.list_time_entries", input: map[string]any{"from": "2026-01-01", "to": "2026-01-31"}, wantPath: "/entries", wantQuery: map[string]string{"from": "2026-01-01", "to": "2026-01-31"}},
		{action: "timecamp.create_time_entry", input: map[string]any{"duration": float64(60), "taskId": "7"}, wantMethod: http.MethodPost, wantPath: "/entries", wantBody: map[string]any{"duration": float64(60), "task_id": "7"}},
		{action: "timecamp.update_time_entry", input: map[string]any{"entryId": "9", "note": "done"}, wantMethod: http.MethodPut, wantPath: "/entries", wantBody: map[string]any{"id": "9", "note": "done"}},
		{action: "timecamp.get_timer_status", wantMethod: http.MethodPost, wantPath: "/timer", wantBody: map[string]any{"action": "status"}},
		{action: "timecamp.start_timer", input: map[string]any{"taskId": "7"}, wantMethod: http.MethodPost, wantPath: "/timer", wantBody: map[string]any{"action": "start", "task_id": "7"}},
		{action: "timecamp.stop_timer", wantMethod: http.MethodPost, wantPath: "/timer", wantBody: map[string]any{"action": "stop"}},
	}

	for _, tc := range cases {
		t.Run(tc.action, func(t *testing.T) {
			t.Parallel()
			method := tc.wantMethod
			if method == "" {
				method = http.MethodGet
			}
			executor := newTimecampTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
				if r.Method != method || r.URL.Path != tc.wantPath {
					t.Errorf("request = %s %s, want %s %s", r.Method, r.URL.Path, method, tc.wantPath)
				}
				if got := r.Header.Get("Authorization"); got != "Bearer timecamp-secret" {
					t.Errorf("authorization = %q", got)
				}
				for key, want := range tc.wantQuery {
					if got := r.URL.Query().Get(key); got != want {
						t.Errorf("query[%s] = %q, want %q", key, got, want)
					}
				}
				if tc.wantBody != nil {
					var body map[string]any
					if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
						t.Errorf("decode body: %v", err)
					}
					for key, want := range tc.wantBody {
						if body[key] != want {
							t.Errorf("body[%s] = %v, want %v", key, body[key], want)
						}
					}
				}
				_, _ = w.Write([]byte(`{"entry_id":9,"tasks":[],"time_entries":[],"user_id":1}`))
			})
			out, err := executor.Execute(context.Background(), contract.ExecuteRequest{
				ActionID: tc.action, Credentials: timecampTestCredentials, Input: tc.input,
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

func TestTimecampValidationAndErrors(t *testing.T) {
	t.Parallel()

	executor := newTimecampTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusUnauthorized)
		_, _ = w.Write([]byte(`{"message":"timecamp-secret rejected"}`))
	})

	_, err := executor.Execute(context.Background(), contract.ExecuteRequest{ActionID: "timecamp.get_current_user", Credentials: "bad"})
	providertest.AssertRuntimeCode(t, err, contract.ErrCredentialInvalid.Code)

	_, err = executor.Execute(context.Background(), contract.ExecuteRequest{ActionID: "timecamp.list_time_entries", Credentials: timecampTestCredentials})
	providertest.AssertRuntimeCode(t, err, contract.ErrInvalidInput.Code)

	_, err = executor.Execute(context.Background(), contract.ExecuteRequest{ActionID: "timecamp.create_time_entry", Credentials: timecampTestCredentials})
	providertest.AssertRuntimeCode(t, err, contract.ErrInvalidInput.Code)

	_, err = executor.Execute(context.Background(), contract.ExecuteRequest{ActionID: "timecamp.get_current_user", Credentials: timecampTestCredentials})
	providertest.AssertRuntimeCode(t, err, contract.ErrProviderRequest.Code)
	if !strings.Contains(err.Error(), "[REDACTED]") || strings.Contains(err.Error(), "timecamp-secret") {
		t.Fatalf("secret leaked: %v", err)
	}

	_, err = executor.Execute(context.Background(), contract.ExecuteRequest{ActionID: "timecamp.unknown", Credentials: timecampTestCredentials})
	providertest.AssertRuntimeCode(t, err, contract.ErrActionNotFound.Code)
}
