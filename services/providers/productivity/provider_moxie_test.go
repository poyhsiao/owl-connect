package productivity

import (
	"context"
	"io"
	"net/http"
	"strings"
	"testing"

	"app/services/contract"
	"app/services/providers/providertest"
)

const moxieTestCredentials = `{"apiKey":"moxie-secret","baseUrl":"https://pod00.withmoxie.dev/api/public/"}`

func newMoxieTestExecutor(t *testing.T, handler http.HandlerFunc) *moxieExecutor {
	t.Helper()

	server := providertest.NewProviderTestServer(t, handler)
	executor := NewMoxieExecutor()
	executor.client, executor.baseURL = server.Client(), server.URL+"/api/public/"

	return executor
}

func TestMoxieActions(t *testing.T) {
	t.Parallel()

	var gotPath, gotQuery, gotKey string
	executor := newMoxieTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		gotPath, gotQuery, gotKey = r.URL.Path, r.URL.RawQuery, r.Header.Get("x-api-key")
		_, _ = io.WriteString(w, `[{"id":"1"}]`)
	})

	cases := []struct {
		action, path, wantQuery string
		input                   map[string]any
	}{
		{"moxie.list_clients", "/api/public/action/clients/list", "", map[string]any{}},
		{"moxie.search_clients", "/api/public/action/clients/search", "query=acme", map[string]any{"query": "acme"}},
		{"moxie.search_contacts", "/api/public/action/contacts/search", "query=ann", map[string]any{"query": "ann"}},
		{"moxie.search_projects", "/api/public/action/projects/search", "query=web", map[string]any{"query": "web"}},
		{"moxie.list_pipeline_stages", "/api/public/action/pipelineStages/list", "", map[string]any{}},
		{"moxie.list_task_stages", "/api/public/action/taskStages/list", "", map[string]any{}},
	}
	for _, tc := range cases {
		t.Run(tc.action, func(t *testing.T) {
			creds := `{"apiKey":"moxie-secret","baseUrl":"` + executor.baseURL + `"}`
			out, err := executor.Execute(allowPrivateTestContext(context.Background()), contract.ExecuteRequest{
				ActionID: tc.action, Input: tc.input, Credentials: creds,
			})
			if err != nil {
				t.Fatalf("%s: %v", tc.action, err)
			}
			if gotPath != tc.path || gotQuery != tc.wantQuery || gotKey != "moxie-secret" {
				t.Errorf("got %s?%s key=%q, want %s?%s", gotPath, gotQuery, gotKey, tc.path, tc.wantQuery)
			}
			if out == nil {
				t.Errorf("%s returned nil", tc.action)
			}
		})
	}
}

func TestMoxieErrorsAndRedaction(t *testing.T) {
	t.Parallel()

	executor := newMoxieTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusUnauthorized)
		_, _ = io.WriteString(w, `{"message":"bad moxie-secret"}`)
	})

	_, err := executor.Execute(allowPrivateTestContext(context.Background()), contract.ExecuteRequest{
		ActionID: "moxie.list_clients", Credentials: `{"apiKey":"moxie-secret","baseUrl":"https://user:pass@pod00.withmoxie.dev/"}`,
	})
	providertest.AssertRuntimeCode(t, err, contract.ErrCredentialInvalid.Code)

	httpExecutor := NewMoxieExecutor()
	_, err = httpExecutor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID: "moxie.list_clients", Credentials: `{"apiKey":"moxie-secret","baseUrl":"http://pod00.withmoxie.dev/"}`,
	})
	providertest.AssertRuntimeCode(t, err, contract.ErrCredentialInvalid.Code)

	_, err = executor.Execute(allowPrivateTestContext(context.Background()), contract.ExecuteRequest{
		ActionID: "moxie.list_clients", Credentials: `not-json`,
	})
	providertest.AssertRuntimeCode(t, err, contract.ErrCredentialInvalid.Code)

	_, err = executor.Execute(allowPrivateTestContext(context.Background()), contract.ExecuteRequest{
		ActionID: "moxie.unknown", Credentials: moxieTestCredentials,
	})
	providertest.AssertRuntimeCode(t, err, contract.ErrActionNotFound.Code)

	creds := `{"apiKey":"moxie-secret","baseUrl":"` + executor.baseURL + `"}`
	_, err = executor.Execute(allowPrivateTestContext(context.Background()), contract.ExecuteRequest{
		ActionID: "moxie.list_clients", Credentials: creds,
	})
	providertest.AssertRuntimeCode(t, err, "provider_error")
	if !strings.Contains(err.Error(), "[REDACTED]") || strings.Contains(err.Error(), "moxie-secret") {
		t.Fatalf("secret leaked: %v", err)
	}
}
