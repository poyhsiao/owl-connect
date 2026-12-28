package security

import (
	"context"
	"net/http"
	"strings"
	"testing"

	"app/services/contract"
	"app/services/providers/providertest"
)

const veremarkTestCredentials = `{"apiKey":"veremark-secret"}`

func newVeremarkTestExecutor(t *testing.T, handler http.HandlerFunc) *veremarkExecutor {
	t.Helper()
	server := providertest.NewProviderTestServer(t, handler)
	executor := NewVeremarkExecutor()
	executor.client, executor.baseURL = server.Client(), server.URL
	return executor
}

func TestVeremarkActions(t *testing.T) {
	t.Parallel()

	cases := []struct {
		action, method, path, wantKey, response string
		input                                   map[string]any
	}{
		{action: "veremark.list_criteria", method: http.MethodGet, path: "/criteria/", wantKey: "criteria", response: `[{"guid":"cr1","name":"Standard","checks":[]}]`},
		{action: "veremark.list_requests", method: http.MethodGet, path: "/request/", wantKey: "requests", response: `[{"guid":"r1","status":"open","checks":[]}]`,
			input: map[string]any{"statusChangeDateFrom": "2026-01-01"}},
		{action: "veremark.get_request", method: http.MethodGet, path: "/request/r1", wantKey: "request", response: `{"guid":"r1","status":"open","checks":[]}`,
			input: map[string]any{"guid": "r1"}},
		{action: "veremark.create_request", method: http.MethodPost, path: "/request/", wantKey: "request", response: `{"guid":"r2","status":"created","checks":[]}`,
			input: map[string]any{
				"criteriaGuid": "cr1",
				"candidate":    map[string]any{"firstName": "Ada", "lastName": "Lovelace", "email": "a@b.c"},
				"job":          map[string]any{"role": "Engineer"},
			}},
	}

	for _, tc := range cases {
		t.Run(tc.action, func(t *testing.T) {
			t.Parallel()
			executor := newVeremarkTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
				if r.Method != tc.method || r.URL.Path != tc.path {
					t.Errorf("request = %s %s, want %s %s", r.Method, r.URL.Path, tc.method, tc.path)
				}
				if got := r.Header.Get("Authorization"); got != "Token veremark-secret" {
					t.Errorf("Authorization = %q", got)
				}
				_, _ = w.Write([]byte(tc.response))
			})
			out, err := executor.Execute(context.Background(), contract.ExecuteRequest{
				ActionID: tc.action, Credentials: veremarkTestCredentials, Input: tc.input,
			})
			if err != nil {
				t.Fatalf("Execute: %v", err)
			}
			result, ok := out.(map[string]any)
			if !ok {
				t.Fatalf("output = %T, want object", out)
			}
			items, ok := result[tc.wantKey].([]any)
			if tc.wantKey == "criteria" || tc.wantKey == "requests" {
				if !ok || len(items) == 0 {
					t.Fatalf("missing %q in %#v", tc.wantKey, result)
				}
			} else if _, ok := result[tc.wantKey]; !ok {
				t.Fatalf("missing %q in %#v", tc.wantKey, result)
			}
		})
	}
}

func TestVeremarkValidationAndErrors(t *testing.T) {
	t.Parallel()

	executor := newVeremarkTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusBadRequest)
		_, _ = w.Write([]byte(`{"detail":"invalid veremark-secret"}`))
	})

	_, err := executor.Execute(context.Background(), contract.ExecuteRequest{ActionID: "veremark.list_criteria", Credentials: `bad`})
	providertest.AssertRuntimeCode(t, err, contract.ErrCredentialInvalid.Code)

	_, err = executor.Execute(context.Background(), contract.ExecuteRequest{ActionID: "veremark.get_request", Credentials: veremarkTestCredentials})
	providertest.AssertRuntimeCode(t, err, contract.ErrInvalidInput.Code)

	_, err = executor.Execute(context.Background(), contract.ExecuteRequest{ActionID: "veremark.create_request", Credentials: veremarkTestCredentials,
		Input: map[string]any{"criteriaGuid": "cr1"}})
	providertest.AssertRuntimeCode(t, err, contract.ErrInvalidInput.Code)

	_, err = executor.Execute(context.Background(), contract.ExecuteRequest{ActionID: "veremark.unknown", Credentials: veremarkTestCredentials})
	providertest.AssertRuntimeCode(t, err, contract.ErrActionNotFound.Code)

	_, err = executor.Execute(context.Background(), contract.ExecuteRequest{ActionID: "veremark.list_criteria", Credentials: veremarkTestCredentials})
	providertest.RequireRuntimeStatus(t, err, "provider_error", http.StatusBadRequest)
	if strings.Contains(err.Error(), "veremark-secret") || !strings.Contains(err.Error(), "[REDACTED]") {
		t.Fatalf("secret leaked: %v", err)
	}

	limited := newVeremarkTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusTooManyRequests)
		_, _ = w.Write([]byte(`{"message":"slow down"}`))
	})
	_, err = limited.Execute(context.Background(), contract.ExecuteRequest{ActionID: "veremark.list_criteria", Credentials: veremarkTestCredentials})
	providertest.RequireRuntimeStatus(t, err, "rate_limited", http.StatusTooManyRequests)
}
