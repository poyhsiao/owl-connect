package productivity

import (
	"context"
	"net/http"
	"strings"
	"testing"

	"app/services/contract"
	"app/services/providers/providertest"
)

const recruiterflowTestCredentials = `{"apiKey":"recruiterflow-secret"}`

func newRecruiterflowTestExecutor(t *testing.T, handler http.HandlerFunc) *recruiterflowExecutor {
	t.Helper()
	server := providertest.NewProviderTestServer(t, handler)
	executor := NewRecruiterflowExecutor()
	executor.client, executor.baseURL = server.Client(), server.URL
	return executor
}

func TestRecruiterflowActions(t *testing.T) {
	t.Parallel()

	cases := []struct {
		action string
		input  map[string]any
		path   string
		key    string
	}{
		{"recruiterflow.list_jobs", map[string]any{"onlyOpen": true}, "/api/external/job/list", "jobs"},
		{"recruiterflow.get_job", map[string]any{"jobId": "j1"}, "/api/external/job", "job"},
		{"recruiterflow.list_candidates", map[string]any{"itemsPerPage": 3}, "/api/external/candidate/list", "candidates"},
		{"recruiterflow.get_candidate", map[string]any{"candidateId": "c1"}, "/api/external/candidate/get", "candidate"},
		{"recruiterflow.list_users", nil, "/api/external/user/list", "users"},
		{"recruiterflow.get_user", map[string]any{"email": "a@example.com"}, "/api/external/user/get", "user"},
	}

	for _, tc := range cases {
		executor := newRecruiterflowTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
			if r.URL.Path != tc.path {
				t.Errorf("%s: path = %q, want %q", tc.action, r.URL.Path, tc.path)
			}
			if r.Header.Get("RF-Api-Key") != "recruiterflow-secret" {
				t.Errorf("%s: missing api key", tc.action)
			}
			if tc.action == "recruiterflow.list_jobs" && r.URL.Query().Get("only_open") != "1" {
				t.Errorf("only_open = %q", r.URL.Query().Get("only_open"))
			}
			w.Header().Set("content-type", "application/json")
			_, _ = w.Write([]byte(`{"data":[{"id":1}],"total_items":1}`))
		})
		out, err := executor.Execute(context.Background(), contract.ExecuteRequest{
			ActionID: tc.action, Credentials: recruiterflowTestCredentials, Input: tc.input,
		})
		if err != nil {
			t.Fatalf("%s: %v", tc.action, err)
		}
		if _, ok := out.(map[string]any)[tc.key]; !ok {
			t.Fatalf("%s: missing %s in %#v", tc.action, tc.key, out)
		}
	}
}

func TestRecruiterflowValidationAndErrors(t *testing.T) {
	t.Parallel()

	executor := newRecruiterflowTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusUnauthorized)
		_, _ = w.Write([]byte(`{"message":"invalid recruiterflow-secret"}`))
	})

	_, err := executor.Execute(context.Background(), contract.ExecuteRequest{ActionID: "recruiterflow.list_users", Credentials: `bad`})
	providertest.AssertRuntimeCode(t, err, contract.ErrCredentialInvalid.Code)

	_, err = executor.Execute(context.Background(), contract.ExecuteRequest{ActionID: "recruiterflow.get_job", Credentials: recruiterflowTestCredentials})
	providertest.AssertRuntimeCode(t, err, contract.ErrInvalidInput.Code)

	_, err = executor.Execute(context.Background(), contract.ExecuteRequest{ActionID: "recruiterflow.get_user", Credentials: recruiterflowTestCredentials})
	providertest.AssertRuntimeCode(t, err, contract.ErrInvalidInput.Code)

	_, err = executor.Execute(context.Background(), contract.ExecuteRequest{ActionID: "recruiterflow.list_users", Credentials: recruiterflowTestCredentials})
	if err == nil || strings.Contains(err.Error(), "recruiterflow-secret") || !strings.Contains(err.Error(), "[REDACTED]") {
		t.Fatalf("expected redacted upstream error, got %v", err)
	}
	providertest.RequireRuntimeStatus(t, err, "provider_error", http.StatusBadGateway)

	_, err = executor.Execute(context.Background(), contract.ExecuteRequest{ActionID: "recruiterflow.unknown", Credentials: recruiterflowTestCredentials})
	providertest.AssertRuntimeCode(t, err, contract.ErrActionNotFound.Code)
}
