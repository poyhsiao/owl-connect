package marketing

import (
	"context"
	"io"
	"net/http"
	"net/url"
	"strings"
	"testing"

	"app/services/contract"
	"app/services/providers/providertest"
)

const datagmaTestCredentials = `{"apiKey":"datagma-secret"}`

func newDatagmaTestExecutor(t *testing.T, handler http.HandlerFunc) *datagmaExecutor {
	t.Helper()

	server := providertest.NewProviderTestServer(t, handler)
	executor := NewDatagmaExecutor()
	executor.client, executor.baseURL = server.Client(), server.URL

	return executor
}

func TestDatagmaActions(t *testing.T) {
	t.Parallel()

	cases := []struct {
		action, path string
		input        map[string]any
		wantQuery    map[string]string
	}{
		{"datagma.get_credit", "/api/ingress/v1/mine", map[string]any{"email": "ada@example.com"}, map[string]string{"email": "ada@example.com"}},
		{"datagma.enrich_person_or_company", "/api/ingress/v2/full", map[string]any{"data": "ada@example.com"}, map[string]string{"data": "ada@example.com"}},
		{"datagma.find_work_email", "/api/ingress/v8/findEmail", map[string]any{"fullName": "Ada Lovelace", "company": "Acme"}, map[string]string{"fullName": "Ada Lovelace", "company": "Acme"}},
		{"datagma.search_phone_numbers", "/api/ingress/v1/search", map[string]any{"email": "ada@example.com"}, map[string]string{"email": "ada@example.com"}},
		{"datagma.detect_job_change", "/api/ingress/v4/update", map[string]any{"fullName": "Ada", "companyName": "Acme"}, map[string]string{"fullName": "Ada", "companyName": "Acme"}},
	}

	for _, tc := range cases {
		t.Run(tc.action, func(t *testing.T) {
			var gotPath string
			var gotQuery url.Values
			executor := newDatagmaTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
				gotPath, gotQuery = r.URL.Path, r.URL.Query()
				_, _ = io.WriteString(w, `{"status":"ok"}`)
			})
			out, err := executor.Execute(context.Background(), contract.ExecuteRequest{
				ActionID: tc.action, Input: tc.input, Credentials: datagmaTestCredentials,
			})
			if err != nil {
				t.Fatalf("%s: %v", tc.action, err)
			}
			if gotPath != tc.path || gotQuery.Get("apiId") != "datagma-secret" {
				t.Errorf("request = %s query=%v", gotPath, gotQuery)
			}
			for key, value := range tc.wantQuery {
				if gotQuery.Get(key) != value {
					t.Errorf("query[%q] = %q, want %q", key, gotQuery.Get(key), value)
				}
			}
			payload, ok := out.(map[string]any)
			if !ok || payload["result"] == nil {
				t.Fatalf("payload = %#v", out)
			}
		})
	}
}

func TestDatagmaValidationAndErrors(t *testing.T) {
	t.Parallel()

	executor := newDatagmaTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusForbidden)
		_, _ = io.WriteString(w, `{"message":"denied datagma-secret"}`)
	})

	for _, action := range []string{"datagma.enrich_person_or_company", "datagma.find_work_email", "datagma.search_phone_numbers", "datagma.detect_job_change"} {
		_, err := executor.Execute(context.Background(), contract.ExecuteRequest{
			ActionID: action, Credentials: datagmaTestCredentials,
		})
		providertest.AssertRuntimeCode(t, err, contract.ErrInvalidInput.Code)
	}

	_, err := executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID: "datagma.get_credit", Credentials: `{}`,
	})
	providertest.AssertRuntimeCode(t, err, contract.ErrCredentialInvalid.Code)

	_, err = executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID: "datagma.unknown", Credentials: datagmaTestCredentials,
	})
	providertest.AssertRuntimeCode(t, err, contract.ErrActionNotFound.Code)

	_, err = executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID: "datagma.get_credit", Credentials: datagmaTestCredentials,
	})
	providertest.AssertRuntimeCode(t, err, "provider_error")
	if !strings.Contains(err.Error(), "[REDACTED]") || strings.Contains(err.Error(), "datagma-secret") {
		t.Fatalf("secret leaked: %v", err)
	}
}
