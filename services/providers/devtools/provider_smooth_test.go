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

const smoothTestCredentials = `{"apiKey":"smooth-secret"}`

func newSmoothTestExecutor(t *testing.T, handler http.HandlerFunc) *smoothExecutor {
	t.Helper()
	server := providertest.NewProviderTestServer(t, handler)
	executor := NewSmoothExecutor()
	executor.client, executor.baseURL = server.Client(), server.URL
	return executor
}

func TestSmoothActions(t *testing.T) {
	t.Parallel()

	cases := []struct {
		action     string
		input      map[string]any
		wantMethod string
		wantPath   string
		wantKey    string
		response   string
	}{
		{action: "smooth.submit_task", input: map[string]any{"url": "https://example.com"}, wantMethod: http.MethodPost,
			wantPath: "/task", wantKey: "status", response: `{"r":{"id":"t1","status":"queued"}}`},
		{action: "smooth.get_task", input: map[string]any{"task_id": "t1", "downloads": true},
			wantPath: "/task/t1", wantKey: "id", response: `{"r":{"id":"t1","status":"done"}}`},
		{action: "smooth.list_tasks", input: map[string]any{"l": 5}, wantPath: "/task", wantKey: "tasks", response: `{"r":[{"id":"t1"}]}`},
		{action: "smooth.cancel_task", input: map[string]any{"task_id": "t1"}, wantMethod: http.MethodDelete,
			wantPath: "/task/t1", wantKey: "success", response: `{"r":true}`},
		{action: "smooth.list_profiles", wantPath: "/profile", wantKey: "profiles", response: `{"r":[{"id":"p1"}]}`},
		{action: "smooth.create_profile", input: map[string]any{"name": "work"}, wantMethod: http.MethodPost,
			wantPath: "/profile", wantKey: "id", response: `{"r":{"id":"p1"}}`},
		{action: "smooth.delete_profile", input: map[string]any{"profile_id": "p1"}, wantMethod: http.MethodDelete,
			wantPath: "/profile/p1", wantKey: "success", response: `{"r":true}`},
	}

	for _, tc := range cases {
		t.Run(tc.action, func(t *testing.T) {
			t.Parallel()
			method := tc.wantMethod
			if method == "" {
				method = http.MethodGet
			}
			executor := newSmoothTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
				if r.Method != method || r.URL.Path != tc.wantPath {
					t.Errorf("request = %s %s, want %s %s", r.Method, r.URL.Path, method, tc.wantPath)
				}
				if got := r.Header.Get("apikey"); got != "smooth-secret" {
					t.Errorf("apikey = %q", got)
				}
				if method == http.MethodPost {
					var body map[string]any
					if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
						t.Errorf("decode body: %v", err)
					}
				}
				_, _ = w.Write([]byte(tc.response))
			})
			out, err := executor.Execute(context.Background(), contract.ExecuteRequest{
				ActionID: tc.action, Credentials: smoothTestCredentials, Input: tc.input,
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

func TestSmoothValidationAndErrors(t *testing.T) {
	t.Parallel()

	executor := newSmoothTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusBadRequest)
		_, _ = w.Write([]byte(`{"detail":"invalid smooth-secret"}`))
	})

	_, err := executor.Execute(context.Background(), contract.ExecuteRequest{ActionID: "smooth.list_tasks", Credentials: `bad`})
	providertest.AssertRuntimeCode(t, err, contract.ErrCredentialInvalid.Code)

	_, err = executor.Execute(context.Background(), contract.ExecuteRequest{ActionID: "smooth.get_task", Credentials: smoothTestCredentials})
	providertest.AssertRuntimeCode(t, err, contract.ErrInvalidInput.Code)

	_, err = executor.Execute(context.Background(), contract.ExecuteRequest{ActionID: "smooth.unknown", Credentials: smoothTestCredentials})
	providertest.AssertRuntimeCode(t, err, contract.ErrActionNotFound.Code)

	_, err = executor.Execute(context.Background(), contract.ExecuteRequest{ActionID: "smooth.list_tasks", Credentials: smoothTestCredentials})
	providertest.RequireRuntimeStatus(t, err, "provider_error", http.StatusBadRequest)
	if strings.Contains(err.Error(), "smooth-secret") || !strings.Contains(err.Error(), "[REDACTED]") {
		t.Fatalf("secret leaked: %v", err)
	}

	limited := newSmoothTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusTooManyRequests)
		_, _ = w.Write([]byte(`{"detail":"slow down"}`))
	})
	_, err = limited.Execute(context.Background(), contract.ExecuteRequest{ActionID: "smooth.list_tasks", Credentials: smoothTestCredentials})
	providertest.RequireRuntimeStatus(t, err, "rate_limited", http.StatusTooManyRequests)
}
