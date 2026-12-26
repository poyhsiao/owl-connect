package productivity

import (
	"context"
	"net/http"
	"strings"
	"testing"

	"app/services/contract"
	"app/services/providers/providertest"
)

const tallyTestCredentials = `{"apiKey":"tally-secret"}`

func newTallyTestExecutor(t *testing.T, handler http.HandlerFunc) *tallyExecutor {
	t.Helper()
	server := providertest.NewProviderTestServer(t, handler)
	executor := NewTallyExecutor()
	executor.client, executor.baseURL = server.Client(), server.URL
	return executor
}

func TestTallyActions(t *testing.T) {
	t.Parallel()
	cases := []struct {
		action   string
		input    map[string]any
		wantPath string
	}{
		{action: "tally.list_forms", input: map[string]any{"page": 1, "workspaceIds": []any{"w1", "w2"}}, wantPath: "/forms?page=1&workspaceIds=w1&workspaceIds=w2"},
		{action: "tally.get_form", input: map[string]any{"formId": "f1"}, wantPath: "/forms/f1"},
		{action: "tally.list_submissions", input: map[string]any{"formId": "f1", "limit": 5}, wantPath: "/forms/f1/submissions?limit=5"},
		{action: "tally.get_submission", input: map[string]any{"formId": "f1", "submissionId": "s1"}, wantPath: "/forms/f1/submissions/s1"},
	}
	for _, tc := range cases {
		t.Run(tc.action, func(t *testing.T) {
			t.Parallel()
			executor := newTallyTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
				if r.Method != http.MethodGet || r.URL.RequestURI() != tc.wantPath {
					t.Errorf("request = %s %s, want GET %s", r.Method, r.URL.RequestURI(), tc.wantPath)
				}
				if got := r.Header.Get("Authorization"); got != "Bearer tally-secret" {
					t.Errorf("authorization = %q", got)
				}
				_, _ = w.Write([]byte(`{"items":[]}`))
			})
			out, err := executor.Execute(context.Background(), contract.ExecuteRequest{
				ActionID: tc.action, Credentials: tallyTestCredentials, Input: tc.input,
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

func TestTallyValidationAndErrors(t *testing.T) {
	t.Parallel()
	executor := newTallyTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusUnauthorized)
		_, _ = w.Write([]byte(`{"message":"tally-secret rejected"}`))
	})
	_, err := executor.Execute(context.Background(), contract.ExecuteRequest{ActionID: "tally.list_forms", Credentials: "bad"})
	providertest.AssertRuntimeCode(t, err, contract.ErrCredentialInvalid.Code)
	_, err = executor.Execute(context.Background(), contract.ExecuteRequest{ActionID: "tally.get_form", Credentials: tallyTestCredentials})
	providertest.AssertRuntimeCode(t, err, contract.ErrInvalidInput.Code)
	_, err = executor.Execute(context.Background(), contract.ExecuteRequest{ActionID: "tally.list_forms", Credentials: tallyTestCredentials})
	providertest.AssertRuntimeCode(t, err, contract.ErrCredentialInvalid.Code)
	if !strings.Contains(err.Error(), "[REDACTED]") || strings.Contains(err.Error(), "tally-secret") {
		t.Fatalf("secret leaked: %v", err)
	}
	_, err = executor.Execute(context.Background(), contract.ExecuteRequest{ActionID: "tally.unknown", Credentials: tallyTestCredentials})
	providertest.AssertRuntimeCode(t, err, contract.ErrActionNotFound.Code)
}
