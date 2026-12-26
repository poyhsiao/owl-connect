package devtools

import (
	"context"
	"net/http"
	"strings"
	"testing"

	"app/services/contract"
	"app/services/providers/providertest"
)

const runscopeTestCredentials = `{"apiKey":"runscope-secret"}`

func newRunscopeTestExecutor(t *testing.T, handler http.HandlerFunc) *runscopeExecutor {
	t.Helper()
	server := providertest.NewProviderTestServer(t, handler)
	executor := NewRunscopeExecutor()
	executor.baseURL = server.URL
	return executor
}

func TestRunscopeActions(t *testing.T) {
	t.Parallel()

	cases := []struct {
		action   string
		input    map[string]any
		wantPath string
		response string
		check    func(t *testing.T, out any)
	}{
		{
			action: "runscope.get_account", wantPath: "/account",
			response: `{"data":{"id":"a1","name":"Acme"}}`,
			check: func(t *testing.T, out any) {
				if out.(map[string]any)["account"].(map[string]any)["id"] != "a1" {
					t.Fatalf("unexpected account: %v", out)
				}
			},
		},
		{
			action: "runscope.list_buckets", input: map[string]any{"limit": 2},
			wantPath: "/buckets",
			response: `{"data":[{"key":"b1"}]}`,
			check: func(t *testing.T, out any) {
				if len(out.(map[string]any)["buckets"].([]any)) != 1 {
					t.Fatalf("unexpected buckets: %v", out)
				}
			},
		},
		{
			action: "runscope.get_test", input: map[string]any{"bucketKey": "b1", "testId": "t1"},
			wantPath: "/buckets/b1/tests/t1",
			response: `{"data":{"id":"t1","name":"Smoke"}}`,
			check: func(t *testing.T, out any) {
				if out.(map[string]any)["test"].(map[string]any)["name"] != "Smoke" {
					t.Fatalf("unexpected test: %v", out)
				}
			},
		},
		{
			action: "runscope.list_test_results", input: map[string]any{"bucketKey": "b1", "testId": "t1", "count": 5},
			wantPath: "/buckets/b1/tests/t1/results",
			response: `{"data":[{"result":"pass"}]}`,
			check: func(t *testing.T, out any) {
				if len(out.(map[string]any)["results"].([]any)) != 1 {
					t.Fatalf("unexpected results: %v", out)
				}
			},
		},
	}

	for _, tc := range cases {
		t.Run(tc.action, func(t *testing.T) {
			t.Parallel()
			executor := newRunscopeTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
				if r.Method != http.MethodGet || r.URL.Path != tc.wantPath || r.Header.Get("Authorization") != "Bearer runscope-secret" {
					t.Errorf("request = %s %s auth=%q", r.Method, r.URL.Path, r.Header.Get("Authorization"))
				}
				_, _ = w.Write([]byte(tc.response))
			})
			out, err := executor.Execute(context.Background(), contract.ExecuteRequest{
				ActionID: tc.action, Credentials: runscopeTestCredentials, Input: tc.input,
			})
			if err != nil {
				t.Fatalf("Execute: %v", err)
			}
			tc.check(t, out)
		})
	}
}

func TestRunscopeValidationAndErrors(t *testing.T) {
	t.Parallel()

	executor := newRunscopeTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusTooManyRequests)
		_, _ = w.Write([]byte(`{"message":"runscope-secret throttled"}`))
	})
	_, err := executor.Execute(context.Background(), contract.ExecuteRequest{ActionID: "runscope.get_account", Credentials: `bad`})
	providertest.AssertRuntimeCode(t, err, contract.ErrCredentialInvalid.Code)

	_, err = executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID: "runscope.get_bucket", Credentials: runscopeTestCredentials,
	})
	providertest.AssertRuntimeCode(t, err, contract.ErrInvalidInput.Code)

	_, err = executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID: "runscope.get_account", Credentials: runscopeTestCredentials,
	})
	providertest.RequireRuntimeStatus(t, err, "rate_limited", http.StatusTooManyRequests)
	if !strings.Contains(err.Error(), "[REDACTED]") || strings.Contains(err.Error(), "runscope-secret") {
		t.Fatalf("secret leaked: %v", err)
	}

	_, err = executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID: "runscope.unknown", Credentials: runscopeTestCredentials,
	})
	providertest.AssertRuntimeCode(t, err, contract.ErrActionNotFound.Code)
}
