package devtools

import (
	"context"
	"net/http"
	"strings"
	"testing"

	"app/services/contract"
	"app/services/providers/providertest"
)

const swaggerhubTestCredentials = `{"apiKey":"sh-secret"}`

func newSwaggerhubTestExecutor(t *testing.T, handler http.HandlerFunc) *swaggerhubExecutor {
	t.Helper()
	server := providertest.NewProviderTestServer(t, handler)
	executor := NewSwaggerhubExecutor()
	executor.client, executor.baseURL = server.Client(), server.URL
	return executor
}

func TestSwaggerhubActions(t *testing.T) {
	t.Parallel()
	cases := []struct {
		action   string
		input    map[string]any
		wantPath string
		response string
	}{
		{action: "swaggerhub.search_registry_specs", input: map[string]any{"query": "pet"}, wantPath: "/specs?query=pet", response: `{"apis":[{"name":"pet"}]}`},
		{action: "swaggerhub.search_apis", wantPath: "/apis", response: `{"apis":[{"name":"pet"}]}`},
		{action: "swaggerhub.list_owner_apis", input: map[string]any{"owner": "acme"}, wantPath: "/apis/acme", response: `{"apis":[]}`},
		{action: "swaggerhub.list_api_versions", input: map[string]any{"owner": "acme", "apiName": "pet"}, wantPath: "/apis/acme/pet", response: `{"apis":[]}`},
		{action: "swaggerhub.get_api_definition", input: map[string]any{"owner": "acme", "apiName": "pet", "version": "1.0.0"}, wantPath: "/apis/acme/pet/1.0.0/swagger.json", response: `{"swagger":"2.0"}`},
		{action: "swaggerhub.get_api_definition", input: map[string]any{"owner": "acme", "apiName": "pet", "version": "1.0.0", "format": "yaml"}, wantPath: "/apis/acme/pet/1.0.0/swagger.yaml", response: "swagger: \"2.0\"\n"},
		{action: "swaggerhub.search_domains", wantPath: "/domains", response: `{"domains":[]}`},
		{action: "swaggerhub.list_owner_domains", input: map[string]any{"owner": "acme"}, wantPath: "/domains/acme", response: `{"domains":[]}`},
		{action: "swaggerhub.list_domain_versions", input: map[string]any{"owner": "acme", "domainName": "d"}, wantPath: "/domains/acme/d", response: `{"domains":[]}`},
		{action: "swaggerhub.get_domain_definition", input: map[string]any{"owner": "acme", "domainName": "d", "version": "1"}, wantPath: "/domains/acme/d/1/domain.json", response: `{"version":"1"}`},
		{action: "swaggerhub.list_templates", wantPath: "/templates", response: `{"templates":[{"id":"t1"}]}`},
		{action: "swaggerhub.list_template_versions", input: map[string]any{"owner": "acme", "templateId": "t1"}, wantPath: "/templates/acme/t1", response: `{"templates":[]}`},
		{action: "swaggerhub.get_template_definition", input: map[string]any{"owner": "acme", "templateId": "t1", "version": "1"}, wantPath: "/templates/acme/t1/1", response: `{"id":"t1"}`},
		{action: "swaggerhub.list_projects", input: map[string]any{"owner": "acme"}, wantPath: "/projects/acme", response: `{"projects":[{"id":"p1"}]}`},
		{action: "swaggerhub.get_project", input: map[string]any{"owner": "acme", "projectId": "p1"}, wantPath: "/projects/acme/p1", response: `{"id":"p1"}`},
	}
	for _, tc := range cases {
		t.Run(tc.action+" "+tc.wantPath, func(t *testing.T) {
			t.Parallel()
			executor := newSwaggerhubTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
				if r.Method != http.MethodGet || r.URL.RequestURI() != tc.wantPath {
					t.Errorf("request = %s %s, want GET %s", r.Method, r.URL.RequestURI(), tc.wantPath)
				}
				if got := r.Header.Get("Authorization"); got != "sh-secret" {
					t.Errorf("authorization = %q", got)
				}
				_, _ = w.Write([]byte(tc.response))
			})
			out, err := executor.Execute(context.Background(), contract.ExecuteRequest{
				ActionID: tc.action, Credentials: swaggerhubTestCredentials, Input: tc.input,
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

func TestSwaggerhubValidationAndErrors(t *testing.T) {
	t.Parallel()
	executor := newSwaggerhubTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusBadRequest)
		_, _ = w.Write([]byte(`{"message":"sh-secret invalid"}`))
	})
	_, err := executor.Execute(context.Background(), contract.ExecuteRequest{ActionID: "swaggerhub.search_apis", Credentials: "bad"})
	providertest.AssertRuntimeCode(t, err, contract.ErrCredentialInvalid.Code)
	_, err = executor.Execute(context.Background(), contract.ExecuteRequest{ActionID: "swaggerhub.get_project", Credentials: swaggerhubTestCredentials})
	providertest.AssertRuntimeCode(t, err, contract.ErrInvalidInput.Code)
	_, err = executor.Execute(context.Background(), contract.ExecuteRequest{ActionID: "swaggerhub.search_apis", Credentials: swaggerhubTestCredentials})
	providertest.AssertRuntimeCode(t, err, contract.ErrInvalidInput.Code)
	if !strings.Contains(err.Error(), "[REDACTED]") || strings.Contains(err.Error(), "sh-secret") {
		t.Fatalf("secret leaked: %v", err)
	}
	_, err = executor.Execute(context.Background(), contract.ExecuteRequest{ActionID: "swaggerhub.unknown", Credentials: swaggerhubTestCredentials})
	providertest.AssertRuntimeCode(t, err, contract.ErrActionNotFound.Code)
}
