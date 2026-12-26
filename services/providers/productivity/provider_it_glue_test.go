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

func TestITGlueExecutorActions(t *testing.T) {
	t.Parallel()
	var calls []string
	var apiKey string
	executor := NewITGlueExecutor()
	server := providertest.NewProviderTestServer(t, func(w http.ResponseWriter, r *http.Request) {
		calls = append(calls, r.Method+" "+r.URL.Path+"?"+r.URL.RawQuery)
		apiKey = r.Header.Get("x-api-key")
		if strings.HasPrefix(r.URL.Path, "/organizations/") || strings.HasPrefix(r.URL.Path, "/users/") || strings.HasPrefix(r.URL.Path, "/configurations/") || strings.HasPrefix(r.URL.Path, "/contacts/") {
			_, _ = io.WriteString(w, `{"data":{"id":"1","type":"organizations"},"meta":{},"links":{}}`)
			return
		}
		_, _ = io.WriteString(w, `{"data":[{"id":"1","type":"organizations"}],"meta":{"total":1},"links":{}}`)
	})
	executor.client = server.Client()
	executor.baseURL = server.URL

	creds := `{"apiKey":"secret","region":"us"}`
	for _, test := range []struct {
		action string
		input  map[string]any
	}{
		{"it_glue.list_organizations", map[string]any{"name": "Acme", "pageSize": float64(5)}},
		{"it_glue.get_organization", map[string]any{"id": float64(1)}},
		{"it_glue.list_users", map[string]any{"email": "a@b.com"}},
		{"it_glue.get_user", map[string]any{"id": float64(2)}},
		{"it_glue.list_configurations", map[string]any{"organizationId": float64(1)}},
		{"it_glue.get_configuration", map[string]any{"id": float64(3), "organizationId": float64(1)}},
		{"it_glue.list_contacts", map[string]any{"firstName": "Jane"}},
		{"it_glue.get_contact", map[string]any{"id": float64(4)}},
	} {
		if _, err := executor.Execute(context.Background(), contract.ExecuteRequest{
			ActionID: test.action, Input: test.input, Credentials: creds,
		}); err != nil {
			t.Fatalf("%s: %v", test.action, err)
		}
	}
	if apiKey != "secret" || len(calls) != 8 || !strings.Contains(calls[0], "filter%5Bname%5D=Acme") {
		t.Fatalf("calls=%#v apiKey=%q", calls, apiKey)
	}
	if !strings.Contains(calls[5], "/organizations/1/relationships/configurations/3") {
		t.Fatalf("get_configuration path = %q", calls[5])
	}
}

func TestITGlueExecutorValidationAndCredentialErrors(t *testing.T) {
	t.Parallel()
	executor := NewITGlueExecutor()
	executor.client = providertest.NewProviderTestServer(t, func(w http.ResponseWriter, r *http.Request) {
		t.Errorf("unexpected upstream call")
	}).Client()

	for _, credentials := range []string{"", "not-json", `{}`, `{"apiKey":"secret","region":"xx"}`} {
		_, err := executor.Execute(context.Background(), contract.ExecuteRequest{
			ActionID: "it_glue.list_users", Credentials: credentials,
		})
		providertest.AssertRuntimeCode(t, err, "connection_credential_invalid")
	}
	for _, test := range []struct {
		action string
		input  map[string]any
	}{
		{"it_glue.get_user", map[string]any{}},
		{"it_glue.get_configuration", map[string]any{"id": float64(0)}},
		{"it_glue.list_configurations", map[string]any{"organizationId": float64(-1)}},
		{"it_glue.unknown", map[string]any{}},
	} {
		_, err := executor.Execute(context.Background(), contract.ExecuteRequest{
			ActionID: test.action, Input: test.input, Credentials: `{"apiKey":"secret"}`,
		})
		if strings.HasSuffix(test.action, "unknown") {
			providertest.AssertRuntimeCode(t, err, "action_not_found")
		} else {
			providertest.AssertRuntimeCode(t, err, "invalid_input")
		}
	}
}

func TestITGlueExecutorUpstreamErrorRedactsSecret(t *testing.T) {
	t.Parallel()
	executor := NewITGlueExecutor()
	server := providertest.NewProviderTestServer(t, func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusForbidden)
		_, _ = io.WriteString(w, `{"errors":[{"detail":"bad key secret"}]}`)
	})
	executor.client = server.Client()
	executor.baseURL = server.URL

	_, err := executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID: "it_glue.list_users", Credentials: `{"apiKey":"secret"}`,
	})
	providertest.AssertRuntimeCode(t, err, "provider_error")
	if strings.Contains(err.Error(), "secret") {
		t.Fatalf("secret leaked: %v", err)
	}
}
