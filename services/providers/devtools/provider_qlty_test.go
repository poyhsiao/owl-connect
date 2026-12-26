package devtools

import (
	"context"
	"net/http"
	"strings"
	"testing"

	"app/services/contract"
	"app/services/providers/providertest"
)

const qltyTestCredentials = `{"apiKey":"qlty-secret"}`

func newQltyTestExecutor(t *testing.T, handler http.HandlerFunc) *qltyExecutor {
	t.Helper()
	server := providertest.NewProviderTestServer(t, handler)
	executor := NewQltyExecutor()
	executor.client, executor.baseURL = server.Client(), server.URL
	return executor
}

func TestQltyActions(t *testing.T) {
	t.Parallel()

	cases := []struct {
		action   string
		input    map[string]any
		wantPath string
		wantKey  string
		wantList bool
	}{
		{action: "qlty.get_authenticated_user", wantPath: "/user"},
		{action: "qlty.list_workspaces", input: map[string]any{"limit": 5}, wantPath: "/workspaces", wantKey: "workspaces", wantList: true},
		{action: "qlty.get_workspace", input: map[string]any{"keyOrId": "org-1"}, wantPath: "/workspaces/org-1"},
		{action: "qlty.list_projects", input: map[string]any{"ownerKeyOrId": "org-1"}, wantPath: "/gh/org-1/projects", wantKey: "projects", wantList: true},
		{action: "qlty.get_project", input: map[string]any{"ownerKeyOrId": "org-1", "keyOrId": "proj-1"}, wantPath: "/gh/org-1/projects/proj-1"},
		{action: "qlty.list_issues", input: map[string]any{"ownerKeyOrId": "org-1", "projectKeyOrId": "proj-1", "category": "bug"}, wantPath: "/gh/org-1/projects/proj-1/issues", wantKey: "issues", wantList: true},
		{action: "qlty.get_project_metrics", input: map[string]any{"ownerKeyOrId": "org-1", "projectKeyOrId": "proj-1"}, wantPath: "/gh/org-1/projects/proj-1/metrics"},
		{action: "qlty.get_rate_limit_status", wantPath: "/rate_limit"},
	}

	for _, tc := range cases {
		t.Run(tc.action, func(t *testing.T) {
			t.Parallel()
			executor := newQltyTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
				if r.Method != http.MethodGet || r.URL.Path != tc.wantPath {
					t.Errorf("request = %s %s, want GET %s", r.Method, r.URL.Path, tc.wantPath)
				}
				if got := r.Header.Get("Authorization"); got != "Bearer qlty-secret" {
					t.Errorf("authorization = %q", got)
				}
				switch tc.action {
				case "qlty.get_project_metrics":
					_, _ = w.Write([]byte(`{"data":[{"name":"coverage"}]}`))
				case "qlty.get_rate_limit_status":
					_, _ = w.Write([]byte(`{"resources":{"core":{"remaining":10}}}`))
				case "qlty.get_authenticated_user", "qlty.get_workspace", "qlty.get_project":
					_, _ = w.Write([]byte(`{"id":1,"name":"sample"}`))
				default:
					_, _ = w.Write([]byte(`{"data":[{"id":1}],"meta":{"hasMore":true}}`))
				}
			})
			out, err := executor.Execute(context.Background(), contract.ExecuteRequest{
				ActionID: tc.action, Credentials: qltyTestCredentials, Input: tc.input,
			})
			if err != nil {
				t.Fatalf("Execute: %v", err)
			}
			result, ok := out.(map[string]any)
			if !ok {
				t.Fatalf("output = %T, want object", out)
			}
			if tc.wantList {
				if _, ok := result[tc.wantKey]; !ok {
					t.Fatalf("missing %q in %#v", tc.wantKey, result)
				}
			} else if tc.wantKey == "" {
				if _, ok := result["raw"]; !ok {
					t.Fatalf("missing raw in %#v", result)
				}
			}
		})
	}
}

func TestQltyValidationAndErrors(t *testing.T) {
	t.Parallel()

	executor := newQltyTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusUnauthorized)
		_, _ = w.Write([]byte(`{"errors":[{"detail":"qlty-secret rejected"}]}`))
	})

	_, err := executor.Execute(context.Background(), contract.ExecuteRequest{ActionID: "qlty.get_authenticated_user", Credentials: `bad`})
	providertest.AssertRuntimeCode(t, err, contract.ErrCredentialInvalid.Code)

	_, err = executor.Execute(context.Background(), contract.ExecuteRequest{ActionID: "qlty.get_project", Credentials: qltyTestCredentials, Input: map[string]any{"ownerKeyOrId": "ab", "keyOrId": "proj-1"}})
	providertest.AssertRuntimeCode(t, err, contract.ErrInvalidInput.Code)

	_, err = executor.Execute(context.Background(), contract.ExecuteRequest{ActionID: "qlty.get_authenticated_user", Credentials: qltyTestCredentials})
	providertest.RequireRuntimeStatus(t, err, "provider_error", http.StatusBadGateway)
	if !strings.Contains(err.Error(), "[REDACTED]") || strings.Contains(err.Error(), "qlty-secret") {
		t.Fatalf("secret leaked: %v", err)
	}

	_, err = executor.Execute(context.Background(), contract.ExecuteRequest{ActionID: "qlty.unknown", Credentials: qltyTestCredentials})
	providertest.AssertRuntimeCode(t, err, contract.ErrActionNotFound.Code)

	limited := newQltyTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusTooManyRequests)
		_, _ = w.Write([]byte(`{"message":"slow down"}`))
	})
	_, err = limited.Execute(context.Background(), contract.ExecuteRequest{ActionID: "qlty.get_authenticated_user", Credentials: qltyTestCredentials})
	providertest.RequireRuntimeStatus(t, err, "rate_limited", http.StatusTooManyRequests)
}
