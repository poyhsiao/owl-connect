package devtools

import (
	"context"
	"net/http"
	"strings"
	"testing"

	"app/services/contract"
	"app/services/providers/providertest"
)

const rootlyTestCredentials = `{"apiKey":"rootly-secret"}`

func newRootlyTestExecutor(t *testing.T, handler http.HandlerFunc) *rootlyExecutor {
	t.Helper()
	server := providertest.NewProviderTestServer(t, handler)
	executor := NewRootlyExecutor()
	executor.baseURL = server.URL
	return executor
}

func TestRootlyActions(t *testing.T) {
	t.Parallel()

	cases := []struct {
		action    string
		input     map[string]any
		wantPath  string
		wantQuery map[string]string
		response  string
	}{
		{
			action: "rootly.get_current_user", wantPath: "/users/me",
			response: `{"data":{"id":"u1","type":"users","attributes":{"email":"a@example.com"}}}`,
		},
		{
			action: "rootly.list_incidents", input: map[string]any{"search": "outage", "pageSize": 2},
			wantPath: "/incidents", wantQuery: map[string]string{"filter[search]": "outage", "page[size]": "2"},
			response: `{"data":[{"id":"i1","type":"incidents","attributes":{"title":"Outage"}}],"meta":{"total":1}}`,
		},
		{
			action: "rootly.get_incident", input: map[string]any{"id": "i1", "include": []any{"services"}},
			wantPath: "/incidents/i1", wantQuery: map[string]string{"include": "services"},
			response: `{"data":{"id":"i1","type":"incidents","attributes":{"title":"Outage"}}}`,
		},
		{
			action: "rootly.list_teams", input: map[string]any{"name": "ops"},
			wantPath: "/teams", wantQuery: map[string]string{"filter[name]": "ops"},
			response: `{"data":[{"id":"t1","type":"teams","attributes":{"name":"ops"}}]}`,
		},
	}

	for _, tc := range cases {
		t.Run(tc.action, func(t *testing.T) {
			t.Parallel()
			executor := newRootlyTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
				if r.Method != http.MethodGet || r.URL.Path != tc.wantPath || r.Header.Get("Authorization") != "Bearer rootly-secret" {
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
				ActionID: tc.action, Credentials: rootlyTestCredentials, Input: tc.input,
			})
			if err != nil {
				t.Fatalf("Execute: %v", err)
			}
			result := out.(map[string]any)
			if tc.action == "rootly.get_current_user" || tc.action == "rootly.get_incident" {
				resource := result["resource"].(map[string]any)
				if resource["id"] == "" || resource["type"] == "" {
					t.Fatalf("unexpected resource: %v", resource)
				}
			} else if len(result["resources"].([]map[string]any)) != 1 {
				t.Fatalf("unexpected resources: %v", result)
			}
		})
	}
}

func TestRootlyValidationAndErrors(t *testing.T) {
	t.Parallel()

	executor := newRootlyTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusTooManyRequests)
		_, _ = w.Write([]byte(`{"errors":[{"detail":"rootly-secret throttled"}]}`))
	})
	_, err := executor.Execute(context.Background(), contract.ExecuteRequest{ActionID: "rootly.get_current_user", Credentials: `bad`})
	providertest.AssertRuntimeCode(t, err, contract.ErrCredentialInvalid.Code)

	_, err = executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID: "rootly.get_incident", Credentials: rootlyTestCredentials,
	})
	providertest.AssertRuntimeCode(t, err, contract.ErrInvalidInput.Code)

	_, err = executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID: "rootly.get_current_user", Credentials: rootlyTestCredentials,
	})
	providertest.RequireRuntimeStatus(t, err, "rate_limited", http.StatusTooManyRequests)
	if !strings.Contains(err.Error(), "[REDACTED]") || strings.Contains(err.Error(), "rootly-secret") {
		t.Fatalf("secret leaked: %v", err)
	}

	_, err = executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID: "rootly.unknown", Credentials: rootlyTestCredentials,
	})
	providertest.AssertRuntimeCode(t, err, contract.ErrActionNotFound.Code)
}
