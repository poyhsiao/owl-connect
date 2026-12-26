package productivity

import (
	"context"
	"net/http"
	"strings"
	"testing"

	"app/services/contract"
	"app/services/providers/providertest"
)

const teamtailorTestCredentials = `{"apiKey":"tt-secret","stack":"eu"}`

func newTeamtailorTestExecutor(t *testing.T, handler http.HandlerFunc) *teamtailorExecutor {
	t.Helper()
	server := providertest.NewProviderTestServer(t, handler)
	executor := NewTeamtailorExecutor()
	executor.client, executor.baseURL, executor.overrideBaseURL = server.Client(), server.URL, true
	return executor
}

func TestTeamtailorActions(t *testing.T) {
	t.Parallel()
	cases := []struct {
		action   string
		input    map[string]any
		wantPath string
		response string
	}{
		{action: "teamtailor.list_jobs", input: map[string]any{"pageSize": 2, "status": "published"}, wantPath: "/v1/jobs?filter%5Bstatus%5D=published&page%5Bsize%5D=2", response: `{"data":[{"id":"1"}]}`},
		{action: "teamtailor.retrieve_job", input: map[string]any{"jobId": "1", "include": []any{"department"}}, wantPath: "/v1/jobs/1?include=department", response: `{"data":{"id":"1"}}`},
		{action: "teamtailor.list_departments", wantPath: "/v1/departments", response: `{"data":[]}`},
		{action: "teamtailor.list_locations", wantPath: "/v1/locations", response: `{"data":[]}`},
	}
	for _, tc := range cases {
		t.Run(tc.action, func(t *testing.T) {
			t.Parallel()
			executor := newTeamtailorTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
				if r.Method != http.MethodGet || r.URL.RequestURI() != tc.wantPath {
					t.Errorf("request = %s %s, want GET %s", r.Method, r.URL.RequestURI(), tc.wantPath)
				}
				if got := r.Header.Get("Authorization"); got != "Token token=tt-secret" {
					t.Errorf("authorization = %q", got)
				}
				if got := r.Header.Get("X-Api-Version"); got != teamtailorAPIVersion {
					t.Errorf("X-Api-Version = %q", got)
				}
				_, _ = w.Write([]byte(tc.response))
			})
			out, err := executor.Execute(context.Background(), contract.ExecuteRequest{
				ActionID: tc.action, Credentials: teamtailorTestCredentials, Input: tc.input,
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

func TestTeamtailorValidationAndErrors(t *testing.T) {
	t.Parallel()
	executor := newTeamtailorTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusUnauthorized)
		_, _ = w.Write([]byte(`{"errors":[{"detail":"tt-secret rejected"}]}`))
	})
	_, err := executor.Execute(context.Background(), contract.ExecuteRequest{ActionID: "teamtailor.list_jobs", Credentials: "bad"})
	providertest.AssertRuntimeCode(t, err, contract.ErrCredentialInvalid.Code)
	_, err = executor.Execute(context.Background(), contract.ExecuteRequest{ActionID: "teamtailor.retrieve_job", Credentials: teamtailorTestCredentials})
	providertest.AssertRuntimeCode(t, err, contract.ErrInvalidInput.Code)
	_, err = executor.Execute(context.Background(), contract.ExecuteRequest{ActionID: "teamtailor.list_jobs", Credentials: teamtailorTestCredentials, Input: map[string]any{"pageSize": 0}})
	providertest.AssertRuntimeCode(t, err, contract.ErrInvalidInput.Code)
	_, err = executor.Execute(context.Background(), contract.ExecuteRequest{ActionID: "teamtailor.list_jobs", Credentials: teamtailorTestCredentials})
	providertest.AssertRuntimeCode(t, err, contract.ErrCredentialInvalid.Code)
	if !strings.Contains(err.Error(), "[REDACTED]") || strings.Contains(err.Error(), "tt-secret") {
		t.Fatalf("secret leaked: %v", err)
	}
	_, err = executor.Execute(context.Background(), contract.ExecuteRequest{ActionID: "teamtailor.unknown", Credentials: teamtailorTestCredentials})
	providertest.AssertRuntimeCode(t, err, contract.ErrActionNotFound.Code)
}
