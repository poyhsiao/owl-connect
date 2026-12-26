package devtools

import (
	"context"
	"net/http"
	"strings"
	"testing"

	"app/services/contract"
	"app/services/providers/providertest"
)

const stackOverflowTestCredentials = `{"apiKey":"stack-secret","team":"my-team"}`

func newStackOverflowTestExecutor(t *testing.T, handler http.HandlerFunc) *stackOverflowForTeamsExecutor {
	t.Helper()
	server := providertest.NewProviderTestServer(t, handler)
	executor := NewStackOverflowForTeamsExecutor()
	executor.client, executor.baseURL = server.Client(), server.URL+"/v3/"
	return executor
}

func TestStackOverflowForTeamsActions(t *testing.T) {
	t.Parallel()
	cases := []struct {
		action, path string
		input        map[string]any
	}{
		{"stack_overflow_for_teams.search", "/v3/teams/my-team/search?query=docker", map[string]any{"query": "docker"}},
		{"stack_overflow_for_teams.list_questions", "/v3/teams/my-team/questions?page=2", map[string]any{"page": 2}},
		{"stack_overflow_for_teams.get_question", "/v3/teams/my-team/questions/7", map[string]any{"questionId": 7}},
		{"stack_overflow_for_teams.list_answers", "/v3/teams/my-team/questions/7/answers?sort=votes", map[string]any{"questionId": 7, "sort": "votes"}},
		{"stack_overflow_for_teams.list_tags", "/v3/teams/my-team/tags", nil},
		{"stack_overflow_for_teams.get_current_user", "/v3/teams/my-team/users/me", nil},
	}
	for _, tc := range cases {
		t.Run(tc.action, func(t *testing.T) {
			t.Parallel()
			executor := newStackOverflowTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
				if r.Method != http.MethodGet || r.URL.RequestURI() != tc.path {
					t.Errorf("request = %s %s, want GET %s", r.Method, r.URL.RequestURI(), tc.path)
				}
				if r.Header.Get("authorization") != "Bearer stack-secret" {
					t.Errorf("authorization = %q", r.Header.Get("authorization"))
				}
				_, _ = w.Write([]byte(`{"items":[],"totalCount":0,"id":42,"displayName":"Ada"}`))
			})
			out, err := executor.Execute(context.Background(), contract.ExecuteRequest{
				ActionID: tc.action, Credentials: stackOverflowTestCredentials, Input: tc.input,
			})
			if err != nil {
				t.Fatalf("Execute: %v", err)
			}
			if out == nil {
				t.Fatalf("output = nil")
			}
		})
	}
}

func TestStackOverflowForTeamsValidationAndErrors(t *testing.T) {
	t.Parallel()
	executor := newStackOverflowTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusUnauthorized)
		_, _ = w.Write([]byte(`{"message":"stack-secret rejected"}`))
	})
	_, err := executor.Execute(context.Background(), contract.ExecuteRequest{ActionID: "stack_overflow_for_teams.get_current_user", Credentials: `bad`})
	providertest.AssertRuntimeCode(t, err, contract.ErrCredentialInvalid.Code)
	_, err = executor.Execute(context.Background(), contract.ExecuteRequest{ActionID: "stack_overflow_for_teams.get_current_user", Credentials: `{"apiKey":"stack-secret"}`})
	providertest.AssertRuntimeCode(t, err, contract.ErrCredentialInvalid.Code)
	_, err = executor.Execute(context.Background(), contract.ExecuteRequest{ActionID: "stack_overflow_for_teams.get_question", Credentials: stackOverflowTestCredentials})
	providertest.AssertRuntimeCode(t, err, contract.ErrInvalidInput.Code)
	_, err = executor.Execute(context.Background(), contract.ExecuteRequest{ActionID: "stack_overflow_for_teams.get_current_user", Credentials: stackOverflowTestCredentials})
	if err == nil || strings.Contains(err.Error(), "stack-secret") || !strings.Contains(err.Error(), "[REDACTED]") {
		t.Fatalf("expected redacted upstream error, got %v", err)
	}
	_, err = executor.Execute(context.Background(), contract.ExecuteRequest{ActionID: "stack_overflow_for_teams.unknown", Credentials: stackOverflowTestCredentials})
	providertest.AssertRuntimeCode(t, err, contract.ErrActionNotFound.Code)
}
