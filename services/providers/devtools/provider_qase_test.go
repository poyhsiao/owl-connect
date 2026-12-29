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

const qaseTestCredentials = `{"apiKey":"qase-secret"}`

func newQaseTestExecutor(t *testing.T, handler http.HandlerFunc) *qaseExecutor {
	t.Helper()
	server := providertest.NewProviderTestServer(t, handler)
	executor := NewQaseExecutor()
	executor.client, executor.baseURL = server.Client(), server.URL
	return executor
}

func TestQaseActions(t *testing.T) {
	t.Parallel()

	cases := []struct {
		action     string
		input      map[string]any
		wantMethod string
		wantPath   string
		wantBody   map[string]any
		wantResult string
	}{
		{action: "qase.list_projects", input: map[string]any{"limit": 10}, wantPath: "/project", wantResult: "entities"},
		{action: "qase.get_project", input: map[string]any{"projectCode": "PRJ"}, wantPath: "/project/PRJ", wantResult: "project"},
		{action: "qase.list_cases", input: map[string]any{"projectCode": "PRJ", "suiteId": 3}, wantPath: "/case/PRJ", wantResult: "entities"},
		{action: "qase.get_case", input: map[string]any{"projectCode": "PRJ", "caseId": 7}, wantPath: "/case/PRJ/7", wantResult: "testCase"},
		{action: "qase.create_case", input: map[string]any{"projectCode": "PRJ", "title": "Login"}, wantMethod: http.MethodPost, wantPath: "/case/PRJ", wantBody: map[string]any{"title": "Login"}, wantResult: "caseId"},
		{action: "qase.list_runs", input: map[string]any{"projectCode": "PRJ"}, wantPath: "/run/PRJ", wantResult: "entities"},
		{action: "qase.get_run", input: map[string]any{"projectCode": "PRJ", "runId": 9}, wantPath: "/run/PRJ/9", wantResult: "run"},
		{action: "qase.create_run", input: map[string]any{"projectCode": "PRJ", "title": "Regression"}, wantMethod: http.MethodPost, wantPath: "/run/PRJ", wantBody: map[string]any{"title": "Regression"}, wantResult: "runId"},
		{action: "qase.complete_run", input: map[string]any{"projectCode": "PRJ", "runId": 9}, wantMethod: http.MethodPost, wantPath: "/run/PRJ/9/complete", wantResult: "completed"},
	}

	for _, tc := range cases {
		t.Run(tc.action, func(t *testing.T) {
			t.Parallel()
			method := tc.wantMethod
			if method == "" {
				method = http.MethodGet
			}
			executor := newQaseTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
				if r.Method != method || r.URL.Path != tc.wantPath {
					t.Errorf("request = %s %s, want %s %s", r.Method, r.URL.Path, method, tc.wantPath)
				}
				if got := r.Header.Get("Token"); got != "qase-secret" {
					t.Errorf("token header = %q", got)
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
				if tc.action == "qase.complete_run" {
					_, _ = w.Write([]byte(`{"status":true}`))
					return
				}
				if strings.Contains(tc.wantResult, "Id") {
					_, _ = w.Write([]byte(`{"status":true,"result":{"id":12}}`))
					return
				}
				if tc.wantResult == "entities" {
					_, _ = w.Write([]byte(`{"status":true,"result":{"total":1,"filtered":1,"count":1,"entities":[{"id":1}]}}`))
					return
				}
				_, _ = w.Write([]byte(`{"status":true,"result":{"id":1,"title":"sample"}}`))
			})
			out, err := executor.Execute(context.Background(), contract.ExecuteRequest{
				ActionID: tc.action, Credentials: qaseTestCredentials, Input: tc.input,
			})
			if err != nil {
				t.Fatalf("Execute: %v", err)
			}
			result, ok := out.(map[string]any)
			if !ok {
				t.Fatalf("output = %T, want object", out)
			}
			if _, ok := result[tc.wantResult]; !ok {
				t.Fatalf("missing %q in %#v", tc.wantResult, result)
			}
		})
	}
}

func TestQaseValidationAndErrors(t *testing.T) {
	t.Parallel()

	executor := newQaseTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusBadRequest)
		_, _ = w.Write([]byte(`{"message":"qase-secret invalid"}`))
	})

	_, err := executor.Execute(context.Background(), contract.ExecuteRequest{ActionID: "qase.list_projects", Credentials: `bad`})
	providertest.AssertRuntimeCode(t, err, contract.ErrCredentialInvalid.Code)

	_, err = executor.Execute(context.Background(), contract.ExecuteRequest{ActionID: "qase.create_case", Credentials: qaseTestCredentials, Input: map[string]any{"projectCode": "PRJ"}})
	providertest.AssertRuntimeCode(t, err, contract.ErrInvalidInput.Code)

	_, err = executor.Execute(context.Background(), contract.ExecuteRequest{ActionID: "qase.get_case", Credentials: qaseTestCredentials, Input: map[string]any{"projectCode": "PRJ"}})
	providertest.AssertRuntimeCode(t, err, contract.ErrInvalidInput.Code)

	_, err = executor.Execute(context.Background(), contract.ExecuteRequest{ActionID: "qase.list_projects", Credentials: qaseTestCredentials})
	providertest.AssertRuntimeCode(t, err, contract.ErrInvalidInput.Code)
	if !strings.Contains(err.Error(), "[REDACTED]") || strings.Contains(err.Error(), "qase-secret") {
		t.Fatalf("secret leaked: %v", err)
	}

	_, err = executor.Execute(context.Background(), contract.ExecuteRequest{ActionID: "qase.unknown", Credentials: qaseTestCredentials})
	providertest.AssertRuntimeCode(t, err, contract.ErrActionNotFound.Code)

	limited := newQaseTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusTooManyRequests)
		_, _ = w.Write([]byte(`{"message":"slow down"}`))
	})
	_, err = limited.Execute(context.Background(), contract.ExecuteRequest{ActionID: "qase.list_projects", Credentials: qaseTestCredentials})
	providertest.RequireRuntimeStatus(t, err, "rate_limited", http.StatusTooManyRequests)
}
