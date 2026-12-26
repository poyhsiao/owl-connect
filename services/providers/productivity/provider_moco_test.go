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

const mocoTestCredentials = `{"apiKey":"moco-secret","account":"acme"}`

func newMocoTestExecutor(t *testing.T, handler http.HandlerFunc) *mocoExecutor {
	t.Helper()

	server := providertest.NewProviderTestServer(t, handler)
	executor := NewMocoExecutor()
	executor.client, executor.baseURL = server.Client(), server.URL

	return executor
}

func TestMocoActions(t *testing.T) {
	t.Parallel()

	cases := []struct {
		action, path, query, field string
		input                      map[string]any
	}{
		{"moco.get_profile", "/profile", "", "profile", map[string]any{}},
		{"moco.list_companies", "/companies", "include_archived=true&page=2&per_page=5", "companies", map[string]any{"includeArchived": true, "page": 2, "perPage": 5}},
		{"moco.get_company", "/companies/42", "", "company", map[string]any{"companyId": 42}},
		{"moco.list_contacts", "/contacts/people", "term=ada", "contacts", map[string]any{"term": "ada"}},
		{"moco.get_contact", "/contacts/people/7", "", "contact", map[string]any{"contactId": 7}},
	}

	for _, tc := range cases {
		t.Run(tc.action, func(t *testing.T) {
			var gotPath, gotQuery, gotAuth string
			executor := newMocoTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
				gotPath, gotQuery, gotAuth = r.URL.Path, r.URL.RawQuery, r.Header.Get("Authorization")
				w.Header().Set("X-Page", "2")
				w.Header().Set("X-Per-Page", "5")
				w.Header().Set("X-Total", "11")
				w.Header().Set("Link", `<https://acme.mocoapp.com/api/v1/companies?page=3>; rel="next"`)
				_, _ = io.WriteString(w, `{"id":42,"name":"Acme"}`)
			})
			out, err := executor.Execute(context.Background(), contract.ExecuteRequest{
				ActionID: tc.action, Input: tc.input, Credentials: mocoTestCredentials,
			})
			if err != nil {
				t.Fatalf("%s: %v", tc.action, err)
			}
			if gotPath != tc.path || gotQuery != tc.query || gotAuth != "Token token=moco-secret" {
				t.Errorf("request = %s?%s auth=%q", gotPath, gotQuery, gotAuth)
			}
			payload, ok := out.(map[string]any)
			if !ok || payload[tc.field] == nil {
				t.Fatalf("payload = %#v", out)
			}
		})
	}
}

func TestMocoAccountAndErrors(t *testing.T) {
	t.Parallel()

	if got := mocoNormalizeAccount("https://acme.mocoapp.com/api/v1"); got != "acme" {
		t.Fatalf("normalize account = %q", got)
	}
	if got := mocoNormalizeAccount("bad/host"); got != "" {
		t.Fatalf("normalize invalid account = %q", got)
	}

	executor := newMocoTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusForbidden)
		_, _ = io.WriteString(w, `{"message":"denied moco-secret"}`)
	})

	_, err := executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID: "moco.get_company", Input: map[string]any{"companyId": "abc"}, Credentials: mocoTestCredentials,
	})
	providertest.AssertRuntimeCode(t, err, contract.ErrInvalidInput.Code)

	_, err = executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID: "moco.get_profile", Credentials: `{}`,
	})
	providertest.AssertRuntimeCode(t, err, contract.ErrCredentialInvalid.Code)

	_, err = executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID: "moco.unknown", Credentials: mocoTestCredentials,
	})
	providertest.AssertRuntimeCode(t, err, contract.ErrActionNotFound.Code)

	_, err = executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID: "moco.get_profile", Credentials: mocoTestCredentials,
	})
	providertest.AssertRuntimeCode(t, err, "provider_error")
	if !strings.Contains(err.Error(), "[REDACTED]") || strings.Contains(err.Error(), "moco-secret") {
		t.Fatalf("secret leaked: %v", err)
	}
}
