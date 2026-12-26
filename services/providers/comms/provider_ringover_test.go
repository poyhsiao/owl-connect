package comms

import (
	"context"
	"net/http"
	"strings"
	"testing"

	"app/services/contract"
	"app/services/providers/providertest"
)

const ringoverTestCredentials = `{"apiKey":"ringover-secret"}`

func newRingoverTestExecutor(t *testing.T, handler http.HandlerFunc) *ringoverExecutor {
	t.Helper()

	server := providertest.NewProviderTestServer(t, handler)
	executor := NewRingoverExecutor()
	executor.client, executor.baseURL = server.Client(), server.URL
	return executor
}

func TestRingoverActions(t *testing.T) {
	t.Parallel()

	cases := []struct {
		action    string
		input     map[string]any
		wantPath  string
		wantQuery map[string]string
	}{
		{action: "ringover.get_team", wantPath: "/teams"},
		{action: "ringover.list_groups", input: map[string]any{"limitCount": float64(10)}, wantPath: "/groups", wantQuery: map[string]string{"limit_count": "10"}},
		{action: "ringover.get_group", input: map[string]any{"groupId": "g1"}, wantPath: "/groups/g1"},
		{action: "ringover.list_users", wantPath: "/users"},
		{action: "ringover.get_user", input: map[string]any{"userId": "u1"}, wantPath: "/users/u1"},
		{action: "ringover.list_numbers", input: map[string]any{"isUser": true}, wantPath: "/numbers"},
		{action: "ringover.get_number", input: map[string]any{"number": "+15551234567"}, wantPath: "/numbers/%2B15551234567"},
		{action: "ringover.list_ivrs", wantPath: "/ivrs"},
		{action: "ringover.get_ivr", input: map[string]any{"ivrId": "i1"}, wantPath: "/ivrs/i1"},
		{action: "ringover.list_tags", wantPath: "/tags"},
		{action: "ringover.get_tag", input: map[string]any{"tagId": "t1"}, wantPath: "/tags/t1"},
		{action: "ringover.list_calls", input: map[string]any{"startDate": "2026-01-01"}, wantPath: "/calls", wantQuery: map[string]string{"start_date": "2026-01-01"}},
		{action: "ringover.get_call", input: map[string]any{"callId": "c1"}, wantPath: "/calls/c1"},
	}

	for _, tc := range cases {
		t.Run(tc.action, func(t *testing.T) {
			t.Parallel()
			executor := newRingoverTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
				if r.Method != http.MethodGet || r.URL.EscapedPath() != tc.wantPath {
					t.Errorf("request = %s %s, want GET %s", r.Method, r.URL.EscapedPath(), tc.wantPath)
				}
				if got := r.Header.Get("Authorization"); got != "ringover-secret" {
					t.Errorf("authorization = %q", got)
				}
				for key, want := range tc.wantQuery {
					if got := r.URL.Query().Get(key); got != want {
						t.Errorf("query[%s] = %q, want %q", key, got, want)
					}
				}
				_, _ = w.Write([]byte(`{"team":{"id":1},"groups":[],"users":[],"numbers":[],"ivrs":[],"tags":[],"calls":[],"call_list":[]}`))
			})
			out, err := executor.Execute(context.Background(), contract.ExecuteRequest{
				ActionID: tc.action, Credentials: ringoverTestCredentials, Input: tc.input,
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

func TestRingoverValidationAndErrors(t *testing.T) {
	t.Parallel()

	executor := newRingoverTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusUnauthorized)
		_, _ = w.Write([]byte(`{"message":"ringover-secret rejected"}`))
	})

	_, err := executor.Execute(context.Background(), contract.ExecuteRequest{ActionID: "ringover.get_team", Credentials: "bad"})
	providertest.AssertRuntimeCode(t, err, contract.ErrCredentialInvalid.Code)

	_, err = executor.Execute(context.Background(), contract.ExecuteRequest{ActionID: "ringover.get_team", Credentials: `{"apiKey":"ringover-secret","region":"ap"}`})
	providertest.AssertRuntimeCode(t, err, contract.ErrCredentialInvalid.Code)

	_, err = executor.Execute(context.Background(), contract.ExecuteRequest{ActionID: "ringover.get_user", Credentials: ringoverTestCredentials})
	providertest.AssertRuntimeCode(t, err, contract.ErrInvalidInput.Code)

	_, err = executor.Execute(context.Background(), contract.ExecuteRequest{ActionID: "ringover.get_team", Credentials: ringoverTestCredentials})
	providertest.AssertRuntimeCode(t, err, contract.ErrInvalidInput.Code)
	if !strings.Contains(err.Error(), "[REDACTED]") || strings.Contains(err.Error(), "ringover-secret") {
		t.Fatalf("secret leaked: %v", err)
	}

	_, err = executor.Execute(context.Background(), contract.ExecuteRequest{ActionID: "ringover.unknown", Credentials: ringoverTestCredentials})
	providertest.AssertRuntimeCode(t, err, contract.ErrActionNotFound.Code)
}
