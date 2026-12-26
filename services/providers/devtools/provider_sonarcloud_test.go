package devtools

import (
	"context"
	"net/http"
	"strings"
	"testing"

	"app/services/contract"
	"app/services/providers/providertest"
)

const sonarcloudTestCredentials = `{"apiKey":"sonarcloud-secret"}`

func newSonarcloudTestExecutor(t *testing.T, handler http.HandlerFunc) *sonarcloudExecutor {
	t.Helper()
	server := providertest.NewProviderTestServer(t, handler)
	executor := NewSonarcloudExecutor()
	executor.client, executor.baseURL = server.Client(), server.URL
	return executor
}

func TestSonarcloudActions(t *testing.T) {
	t.Parallel()

	cases := []struct {
		action   string
		input    map[string]any
		wantPath string
		wantKey  string
		response string
	}{
		{action: "sonarcloud.list_projects", input: map[string]any{"organization": "acme"},
			wantPath: "/projects/search", wantKey: "projects",
			response: `{"paging":{"pageIndex":1,"pageSize":10,"total":1},"components":[{"organization":"acme","key":"p1","name":"Proj"}]}`},
		{action: "sonarcloud.search_issues", input: map[string]any{"projectKeys": []any{"p1"}},
			wantPath: "/issues/search", wantKey: "issues",
			response: `{"paging":{"pageIndex":1,"pageSize":10,"total":1},"issues":[{"key":"i1","project":"p1"}]}`},
		{action: "sonarcloud.get_component_measures", input: map[string]any{"componentKey": "p1", "metricKeys": []any{"coverage"}},
			wantPath: "/measures/component", wantKey: "component",
			response: `{"component":{"key":"p1","name":"Proj","qualifier":"TRK","measures":[{"metric":"coverage","value":"80"}]}}`},
	}

	for _, tc := range cases {
		t.Run(tc.action, func(t *testing.T) {
			t.Parallel()
			executor := newSonarcloudTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
				if r.URL.Path != tc.wantPath {
					t.Errorf("path = %s, want %s", r.URL.Path, tc.wantPath)
				}
				if got := r.Header.Get("Authorization"); got != "Bearer sonarcloud-secret" {
					t.Errorf("authorization = %q", got)
				}
				_, _ = w.Write([]byte(tc.response))
			})
			out, err := executor.Execute(context.Background(), contract.ExecuteRequest{
				ActionID: tc.action, Credentials: sonarcloudTestCredentials, Input: tc.input,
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

func TestSonarcloudValidationAndErrors(t *testing.T) {
	t.Parallel()

	executor := newSonarcloudTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusBadRequest)
		_, _ = w.Write([]byte(`{"errors":[{"msg":"invalid sonarcloud-secret"}]}`))
	})

	_, err := executor.Execute(context.Background(), contract.ExecuteRequest{ActionID: "sonarcloud.list_projects", Credentials: `bad`})
	providertest.AssertRuntimeCode(t, err, contract.ErrCredentialInvalid.Code)

	_, err = NewSonarcloudExecutor().Execute(context.Background(), contract.ExecuteRequest{
		ActionID: "sonarcloud.list_projects", Credentials: `{"apiKey":"k","apiBaseUrl":"https://evil.example/api"}`,
	})
	providertest.AssertRuntimeCode(t, err, contract.ErrInvalidInput.Code)

	_, err = executor.Execute(context.Background(), contract.ExecuteRequest{ActionID: "sonarcloud.list_projects", Credentials: sonarcloudTestCredentials})
	providertest.AssertRuntimeCode(t, err, contract.ErrInvalidInput.Code)

	_, err = executor.Execute(context.Background(), contract.ExecuteRequest{ActionID: "sonarcloud.search_issues",
		Credentials: sonarcloudTestCredentials, Input: map[string]any{"projectKeys": []any{"p1"}, "branch": "main", "pullRequest": "1"}})
	providertest.AssertRuntimeCode(t, err, contract.ErrInvalidInput.Code)

	_, err = executor.Execute(context.Background(), contract.ExecuteRequest{ActionID: "sonarcloud.unknown", Credentials: sonarcloudTestCredentials})
	providertest.AssertRuntimeCode(t, err, contract.ErrActionNotFound.Code)

	_, err = executor.Execute(context.Background(), contract.ExecuteRequest{ActionID: "sonarcloud.list_projects",
		Credentials: sonarcloudTestCredentials, Input: map[string]any{"organization": "acme"}})
	providertest.RequireRuntimeStatus(t, err, "provider_error", http.StatusBadRequest)
	if strings.Contains(err.Error(), "sonarcloud-secret") || !strings.Contains(err.Error(), "[REDACTED]") {
		t.Fatalf("secret leaked: %v", err)
	}

	limited := newSonarcloudTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusTooManyRequests)
		_, _ = w.Write([]byte(`{"message":"slow down"}`))
	})
	_, err = limited.Execute(context.Background(), contract.ExecuteRequest{ActionID: "sonarcloud.list_projects",
		Credentials: sonarcloudTestCredentials, Input: map[string]any{"organization": "acme"}})
	providertest.RequireRuntimeStatus(t, err, "rate_limited", http.StatusTooManyRequests)
}
