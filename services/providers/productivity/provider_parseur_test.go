package productivity

import (
	"context"
	"net/http"
	"strings"
	"testing"

	"app/services/contract"
	"app/services/providers/providertest"
)

const parseurTestCredentials = `{"apiKey":"parseur-secret"}`

func newParseurTestExecutor(t *testing.T, handler http.HandlerFunc) *parseurExecutor {
	t.Helper()
	server := providertest.NewProviderTestServer(t, handler)
	executor := NewParseurExecutor()
	executor.client, executor.baseURL = server.Client(), server.URL
	return executor
}

func TestParseurActions(t *testing.T) {
	t.Parallel()
	cases := []struct {
		action, path string
		input        map[string]any
		key          string
	}{
		{"parseur.list_mailboxes", "/parser?page=2", map[string]any{"page": 2}, "results"},
		{"parseur.get_mailbox", "/parser/7", map[string]any{"id": 7}, "mailbox"},
		{"parseur.get_mailbox_schema", "/parser/7/schema", map[string]any{"id": 7}, "schema"},
		{"parseur.list_mailbox_documents", "/parser/7/document_set?page_size=10", map[string]any{"id": 7, "page_size": 10}, "results"},
		{"parseur.get_document", "/document/9", map[string]any{"id": 9}, "document"},
	}
	for _, tc := range cases {
		t.Run(tc.action, func(t *testing.T) {
			t.Parallel()
			executor := newParseurTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
				if r.Method != http.MethodGet || r.URL.RequestURI() != tc.path {
					t.Errorf("request = %s %s, want GET %s", r.Method, r.URL.RequestURI(), tc.path)
				}
				if got := r.Header.Get("Authorization"); got != "parseur-secret" {
					t.Errorf("authorization = %q", got)
				}
				_, _ = w.Write([]byte(`{"id":1,"results":[],"count":0}`))
			})
			out, err := executor.Execute(context.Background(), contract.ExecuteRequest{
				ActionID: tc.action, Credentials: parseurTestCredentials, Input: tc.input,
			})
			if err != nil {
				t.Fatalf("Execute: %v", err)
			}
			if _, ok := out.(map[string]any)[tc.key]; !ok {
				t.Fatalf("output = %v, want key %q", out, tc.key)
			}
		})
	}
}

func TestParseurValidationAndErrors(t *testing.T) {
	t.Parallel()
	executor := newParseurTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusUnauthorized)
		_, _ = w.Write([]byte(`{"message":"parseur-secret rejected"}`))
	})
	_, err := executor.Execute(context.Background(), contract.ExecuteRequest{ActionID: "parseur.list_mailboxes", Credentials: `bad`})
	providertest.AssertRuntimeCode(t, err, contract.ErrCredentialInvalid.Code)
	_, err = executor.Execute(context.Background(), contract.ExecuteRequest{ActionID: "parseur.get_mailbox", Credentials: parseurTestCredentials})
	providertest.AssertRuntimeCode(t, err, contract.ErrInvalidInput.Code)
	_, err = executor.Execute(context.Background(), contract.ExecuteRequest{ActionID: "parseur.list_mailboxes", Credentials: parseurTestCredentials})
	if !strings.Contains(err.Error(), "[REDACTED]") || strings.Contains(err.Error(), "parseur-secret") {
		t.Fatalf("secret leaked: %v", err)
	}
	_, err = executor.Execute(context.Background(), contract.ExecuteRequest{ActionID: "parseur.unknown", Credentials: parseurTestCredentials})
	providertest.AssertRuntimeCode(t, err, contract.ErrActionNotFound.Code)
}
