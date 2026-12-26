package devtools

import (
	"context"
	"net/http"
	"strings"
	"testing"

	"app/services/contract"
	"app/services/providers/providertest"
)

const rollbarTestCredentials = `{"apiKey":"rollbar-secret"}`

func newRollbarTestExecutor(t *testing.T, handler http.HandlerFunc) *rollbarExecutor {
	t.Helper()
	server := providertest.NewProviderTestServer(t, handler)
	executor := NewRollbarExecutor()
	executor.baseURL = server.URL
	return executor
}

func TestRollbarActions(t *testing.T) {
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
			action: "rollbar.get_project", input: map[string]any{"projectId": 42},
			wantPath: "/project/42", response: `{"result":{"id":42,"name":"api"}}`,
			check: func(t *testing.T, out any) {
				if out.(map[string]any)["project"].(map[string]any)["name"] != "api" {
					t.Fatalf("unexpected project: %v", out)
				}
			},
		},
		{
			action: "rollbar.list_items", input: map[string]any{"environment": []any{"prod"}, "page": 1},
			wantPath: "/items", wantQuery: map[string]string{"environment": "prod", "page": "1"},
			response: `{"result":{"page":1,"total_count":3,"items":[{"id":10}]}}`,
			check: func(t *testing.T, out any) {
				result := out.(map[string]any)
				if result["totalCount"] != float64(3) || len(result["items"].([]map[string]any)) != 1 {
					t.Fatalf("unexpected items: %v", result)
				}
			},
		},
		{
			action: "rollbar.list_item_occurrences", input: map[string]any{"itemId": 10, "limit": 2},
			wantPath: "/item/10/instances", wantQuery: map[string]string{"limit": "2"},
			response: `{"result":{"page":1,"instances":[{"id":99}]}}`,
			check: func(t *testing.T, out any) {
				if len(out.(map[string]any)["occurrences"].([]map[string]any)) != 1 {
					t.Fatalf("unexpected occurrences: %v", out)
				}
			},
		},
		{
			action: "rollbar.list_deploys", wantPath: "/deploys",
			response: `{"result":{"page":1,"deploys":[{"id":5}]}}`,
			check: func(t *testing.T, out any) {
				if len(out.(map[string]any)["deploys"].([]map[string]any)) != 1 {
					t.Fatalf("unexpected deploys: %v", out)
				}
			},
		},
	}

	for _, tc := range cases {
		t.Run(tc.action, func(t *testing.T) {
			t.Parallel()
			executor := newRollbarTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
				if r.Method != http.MethodGet || r.URL.Path != tc.wantPath || r.Header.Get("X-Rollbar-Access-Token") != "rollbar-secret" {
					t.Errorf("request = %s %s token=%q", r.Method, r.URL.Path, r.Header.Get("X-Rollbar-Access-Token"))
				}
				for key, want := range tc.wantQuery {
					if got := r.URL.Query().Get(key); got != want {
						t.Errorf("query[%s] = %q, want %q", key, got, want)
					}
				}
				_, _ = w.Write([]byte(tc.response))
			})
			out, err := executor.Execute(context.Background(), contract.ExecuteRequest{
				ActionID: tc.action, Credentials: rollbarTestCredentials, Input: tc.input,
			})
			if err != nil {
				t.Fatalf("Execute: %v", err)
			}
			tc.check(t, out)
		})
	}
}

func TestRollbarValidationAndErrors(t *testing.T) {
	t.Parallel()

	executor := newRollbarTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusTooManyRequests)
		_, _ = w.Write([]byte(`{"message":"rollbar-secret throttled"}`))
	})
	_, err := executor.Execute(context.Background(), contract.ExecuteRequest{ActionID: "rollbar.list_items", Credentials: `bad`})
	providertest.AssertRuntimeCode(t, err, contract.ErrCredentialInvalid.Code)

	_, err = executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID: "rollbar.get_deploy", Credentials: rollbarTestCredentials,
	})
	providertest.AssertRuntimeCode(t, err, contract.ErrInvalidInput.Code)

	_, err = executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID: "rollbar.list_items", Credentials: rollbarTestCredentials,
	})
	providertest.RequireRuntimeStatus(t, err, "rate_limited", http.StatusTooManyRequests)
	if !strings.Contains(err.Error(), "[REDACTED]") || strings.Contains(err.Error(), "rollbar-secret") {
		t.Fatalf("secret leaked: %v", err)
	}

	_, err = executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID: "rollbar.unknown", Credentials: rollbarTestCredentials,
	})
	providertest.AssertRuntimeCode(t, err, contract.ErrActionNotFound.Code)
}
