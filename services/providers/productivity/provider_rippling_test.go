package productivity

import (
	"context"
	"net/http"
	"strings"
	"testing"

	"app/services/contract"
	"app/services/providers/providertest"
)

const ripplingTestCredentials = `{"apiKey":"rippling-secret"}`

func newRipplingTestExecutor(t *testing.T, handler http.HandlerFunc) *ripplingExecutor {
	t.Helper()

	server := providertest.NewProviderTestServer(t, handler)
	executor := NewRipplingExecutor()
	executor.client, executor.baseURL = server.Client(), server.URL
	return executor
}

func TestRipplingActions(t *testing.T) {
	t.Parallel()

	cases := []struct {
		action    string
		input     map[string]any
		wantPath  string
		wantQuery map[string]string
	}{
		{action: "rippling.list_companies", input: map[string]any{"cursor": "c1"}, wantPath: "/companies/", wantQuery: map[string]string{"cursor": "c1"}},
		{action: "rippling.list_workers", input: map[string]any{"filter": "active"}, wantPath: "/workers/", wantQuery: map[string]string{"filter": "active"}},
		{action: "rippling.get_worker", input: map[string]any{"id": "w1", "expand": "department"}, wantPath: "/workers/w1/", wantQuery: map[string]string{"expand": "department"}},
		{action: "rippling.list_departments", wantPath: "/departments/"},
	}

	for _, tc := range cases {
		t.Run(tc.action, func(t *testing.T) {
			t.Parallel()
			executor := newRipplingTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
				if r.Method != http.MethodGet || r.URL.Path != tc.wantPath {
					t.Errorf("request = %s %s, want GET %s", r.Method, r.URL.Path, tc.wantPath)
				}
				if got := r.Header.Get("Authorization"); got != "Bearer rippling-secret" {
					t.Errorf("authorization = %q", got)
				}
				for key, want := range tc.wantQuery {
					if got := r.URL.Query().Get(key); got != want {
						t.Errorf("query[%s] = %q, want %q", key, got, want)
					}
				}
				if tc.action == "rippling.get_worker" {
					_, _ = w.Write([]byte(`{"id":"w1"}`))
					return
				}
				_, _ = w.Write([]byte(`{"results":[],"__meta":{},"next_link":null}`))
			})
			out, err := executor.Execute(context.Background(), contract.ExecuteRequest{
				ActionID: tc.action, Credentials: ripplingTestCredentials, Input: tc.input,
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

func TestRipplingValidationAndErrors(t *testing.T) {
	t.Parallel()

	executor := newRipplingTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusUnauthorized)
		_, _ = w.Write([]byte(`{"message":"rippling-secret rejected"}`))
	})

	_, err := executor.Execute(context.Background(), contract.ExecuteRequest{ActionID: "rippling.list_companies", Credentials: "bad"})
	providertest.AssertRuntimeCode(t, err, contract.ErrCredentialInvalid.Code)

	_, err = executor.Execute(context.Background(), contract.ExecuteRequest{ActionID: "rippling.get_worker", Credentials: ripplingTestCredentials})
	providertest.AssertRuntimeCode(t, err, contract.ErrInvalidInput.Code)

	_, err = executor.Execute(context.Background(), contract.ExecuteRequest{ActionID: "rippling.list_companies", Credentials: ripplingTestCredentials})
	providertest.AssertRuntimeCode(t, err, contract.ErrInvalidInput.Code)
	if !strings.Contains(err.Error(), "[REDACTED]") || strings.Contains(err.Error(), "rippling-secret") {
		t.Fatalf("secret leaked: %v", err)
	}

	_, err = executor.Execute(context.Background(), contract.ExecuteRequest{ActionID: "rippling.unknown", Credentials: ripplingTestCredentials})
	providertest.AssertRuntimeCode(t, err, contract.ErrActionNotFound.Code)
}
