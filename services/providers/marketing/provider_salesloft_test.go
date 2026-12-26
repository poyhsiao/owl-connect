package marketing

import (
	"context"
	"net/http"
	"strings"
	"testing"

	"app/services/contract"
	"app/services/providers/providertest"
)

const salesloftTestCredentials = `{"apiKey":"sl-secret"}`

func newSalesloftTestExecutor(t *testing.T, handler http.HandlerFunc) *salesloftExecutor {
	t.Helper()
	server := providertest.NewProviderTestServer(t, handler)
	executor := NewSalesloftExecutor()
	executor.baseURL = server.URL
	return executor
}

func TestSalesloftActions(t *testing.T) {
	t.Parallel()

	cases := []struct {
		action    string
		input     map[string]any
		wantPath  string
		wantQuery map[string]string
		response  string
		check     func(t *testing.T, out any)
	}{
		{
			action: "salesloft.get_current_user", wantPath: "/v2/me",
			response: `{"data":{"id":1,"name":"Ada"},"metadata":{"count":1}}`,
			check: func(t *testing.T, out any) {
				if out.(map[string]any)["user"].(map[string]any)["name"] != "Ada" {
					t.Fatalf("unexpected user: %v", out)
				}
			},
		},
		{
			action: "salesloft.list_people", input: map[string]any{"perPage": 5, "filters": map[string]any{"email_address": "a@example.com"}},
			wantPath: "/v2/people", wantQuery: map[string]string{"per_page": "5", "email_address": "a@example.com"},
			response: `{"data":[{"id":2}],"metadata":{"paging":{"per_page":5}}}`,
			check: func(t *testing.T, out any) {
				if len(out.(map[string]any)["people"].([]map[string]any)) != 1 {
					t.Fatalf("unexpected people: %v", out)
				}
			},
		},
		{
			action: "salesloft.get_account", input: map[string]any{"id": "acc-1"},
			wantPath: "/v2/accounts/acc-1",
			response: `{"data":{"id":"acc-1","name":"Acme"}}`,
			check: func(t *testing.T, out any) {
				if out.(map[string]any)["account"].(map[string]any)["name"] != "Acme" {
					t.Fatalf("unexpected account: %v", out)
				}
			},
		},
		{
			action: "salesloft.list_cadences", wantPath: "/v2/cadences",
			response: `{"data":[],"metadata":{}}`,
			check: func(t *testing.T, out any) {
				if len(out.(map[string]any)["cadences"].([]map[string]any)) != 0 {
					t.Fatalf("unexpected cadences: %v", out)
				}
			},
		},
	}

	for _, tc := range cases {
		t.Run(tc.action, func(t *testing.T) {
			t.Parallel()
			executor := newSalesloftTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
				if r.Method != http.MethodGet || r.URL.Path != tc.wantPath || r.Header.Get("Authorization") != "Bearer sl-secret" {
					t.Errorf("request = %s %s auth=%q", r.Method, r.URL.Path, r.Header.Get("Authorization"))
				}
				for key, want := range tc.wantQuery {
					if got := r.URL.Query().Get(key); got != want {
						t.Errorf("query[%s] = %q, want %q", key, got, want)
					}
				}
				_, _ = w.Write([]byte(tc.response))
			})
			out, err := executor.Execute(context.Background(), contract.ExecuteRequest{
				ActionID: tc.action, Credentials: salesloftTestCredentials, Input: tc.input,
			})
			if err != nil {
				t.Fatalf("Execute: %v", err)
			}
			tc.check(t, out)
		})
	}
}

func TestSalesloftValidationAndErrors(t *testing.T) {
	t.Parallel()

	executor := newSalesloftTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusTooManyRequests)
		_, _ = w.Write([]byte(`{"error":"sl-secret throttled"}`))
	})
	_, err := executor.Execute(context.Background(), contract.ExecuteRequest{ActionID: "salesloft.get_current_user", Credentials: `bad`})
	providertest.AssertRuntimeCode(t, err, contract.ErrCredentialInvalid.Code)

	_, err = executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID: "salesloft.get_person", Credentials: salesloftTestCredentials,
	})
	providertest.AssertRuntimeCode(t, err, contract.ErrInvalidInput.Code)

	_, err = executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID: "salesloft.get_current_user", Credentials: salesloftTestCredentials,
	})
	providertest.RequireRuntimeStatus(t, err, "rate_limited", http.StatusTooManyRequests)
	if !strings.Contains(err.Error(), "[REDACTED]") || strings.Contains(err.Error(), "sl-secret") {
		t.Fatalf("secret leaked: %v", err)
	}

	_, err = executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID: "salesloft.unknown", Credentials: salesloftTestCredentials,
	})
	providertest.AssertRuntimeCode(t, err, contract.ErrActionNotFound.Code)
}
