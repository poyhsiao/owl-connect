package security

import (
	"context"
	"net/http"
	"strings"
	"testing"

	"app/services/contract"
	"app/services/providers/providertest"
)

const snykTestCredentials = `{"apiKey":"snyk-secret"}`

func newSnykTestExecutor(t *testing.T, handler http.HandlerFunc) *snykExecutor {
	t.Helper()
	server := providertest.NewProviderTestServer(t, handler)
	executor := NewSnykExecutor()
	executor.client, executor.baseURL = server.Client(), server.URL
	return executor
}

func TestSnykActions(t *testing.T) {
	t.Parallel()

	cases := []struct {
		action   string
		input    map[string]any
		wantPath string
		wantKey  string
		response string
	}{
		{action: "snyk.get_self", wantPath: "/self", wantKey: "principal", response: `{"data":{"id":"u1"}}`},
		{action: "snyk.list_orgs", input: map[string]any{"limit": 10}, wantPath: "/orgs", wantKey: "organizations",
			response: `{"data":[{"id":"o1"}],"links":{},"meta":null}`},
		{action: "snyk.get_org", input: map[string]any{"orgId": "o1"}, wantPath: "/orgs/o1", wantKey: "organization",
			response: `{"data":{"id":"o1"}}`},
		{action: "snyk.list_projects", input: map[string]any{"orgId": "o1", "includeTarget": true}, wantPath: "/orgs/o1/projects", wantKey: "projects",
			response: `{"data":[{"id":"p1"}],"links":{}}`},
		{action: "snyk.get_project", input: map[string]any{"orgId": "o1", "projectId": "p1"}, wantPath: "/orgs/o1/projects/p1", wantKey: "project",
			response: `{"data":{"id":"p1"}}`},
		{action: "snyk.list_org_issues", input: map[string]any{"orgId": "o1", "status": []any{"open"}}, wantPath: "/orgs/o1/issues", wantKey: "issues",
			response: `{"data":[{"id":"i1"}],"links":{}}`},
	}

	for _, tc := range cases {
		t.Run(tc.action, func(t *testing.T) {
			t.Parallel()
			executor := newSnykTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
				if r.URL.Path != tc.wantPath {
					t.Errorf("path = %s, want %s", r.URL.Path, tc.wantPath)
				}
				if got := r.URL.Query().Get("version"); got != "2024-10-15" {
					t.Errorf("version = %q", got)
				}
				if got := r.Header.Get("authorization"); got != "token snyk-secret" {
					t.Errorf("authorization = %q", got)
				}
				_, _ = w.Write([]byte(tc.response))
			})
			out, err := executor.Execute(context.Background(), contract.ExecuteRequest{
				ActionID: tc.action, Credentials: snykTestCredentials, Input: tc.input,
			})
			if err != nil {
				t.Fatalf("Execute: %v", err)
			}
			result, ok := out.(map[string]any)
			if !ok {
				t.Fatalf("output = %T, want object", out)
			}
			if _, ok := result[tc.wantKey]; !ok {
				t.Fatalf("missing %q in %#v", tc.wantKey, result)
			}
		})
	}
}

func TestSnykValidationAndErrors(t *testing.T) {
	t.Parallel()

	executor := newSnykTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusBadRequest)
		_, _ = w.Write([]byte(`{"errors":[{"detail":"invalid snyk-secret"}]}`))
	})

	_, err := executor.Execute(context.Background(), contract.ExecuteRequest{ActionID: "snyk.get_self", Credentials: `bad`})
	providertest.AssertRuntimeCode(t, err, contract.ErrCredentialInvalid.Code)

	_, err = executor.Execute(context.Background(), contract.ExecuteRequest{ActionID: "snyk.get_org", Credentials: snykTestCredentials})
	providertest.AssertRuntimeCode(t, err, contract.ErrInvalidInput.Code)

	_, err = executor.Execute(context.Background(), contract.ExecuteRequest{ActionID: "snyk.list_orgs", Credentials: snykTestCredentials, Input: map[string]any{"limit": 7}})
	providertest.AssertRuntimeCode(t, err, contract.ErrInvalidInput.Code)

	_, err = executor.Execute(context.Background(), contract.ExecuteRequest{ActionID: "snyk.unknown", Credentials: snykTestCredentials})
	providertest.AssertRuntimeCode(t, err, contract.ErrActionNotFound.Code)

	_, err = executor.Execute(context.Background(), contract.ExecuteRequest{ActionID: "snyk.get_self", Credentials: snykTestCredentials})
	providertest.RequireRuntimeStatus(t, err, "provider_error", http.StatusBadRequest)
	if strings.Contains(err.Error(), "snyk-secret") || !strings.Contains(err.Error(), "[REDACTED]") {
		t.Fatalf("secret leaked: %v", err)
	}

	limited := newSnykTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusTooManyRequests)
		_, _ = w.Write([]byte(`{"message":"slow down"}`))
	})
	_, err = limited.Execute(context.Background(), contract.ExecuteRequest{ActionID: "snyk.get_self", Credentials: snykTestCredentials})
	providertest.RequireRuntimeStatus(t, err, "rate_limited", http.StatusTooManyRequests)
}
