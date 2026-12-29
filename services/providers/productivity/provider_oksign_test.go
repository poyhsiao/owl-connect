package productivity

import (
	"context"
	"net/http"
	"strings"
	"testing"

	"app/services/contract"
	"app/services/providers/providertest"
)

const oksignTestCredentials = `{"apiKey":"12345","authorizationToken":"auth-tok","organizationalToken":"org-tok"}`

func newOksignTestExecutor(t *testing.T, handler http.HandlerFunc) *oksignExecutor {
	t.Helper()
	server := providertest.NewProviderTestServer(t, handler)
	executor := NewOksignExecutor()
	executor.client, executor.baseURL = server.Client(), server.URL
	return executor
}

func TestOksignActions(t *testing.T) {
	t.Parallel()

	cases := []struct {
		action string
		input  map[string]any
		path   string
		docID  string
		body   string
	}{
		{"oksign.get_credits", nil, "/services/rest/v1/credits/retrieve", "", `{"account_size":10,"max_account_size":100,"paid":true,"quantity":5,"subscription":"pro","validuntil":"2027-01-01"}`},
		{"oksign.list_active_documents", nil, "/services/rest/v1/documents/active", "", `{"status":"OK","reason":[{"id":"d1"}]}`},
		{"oksign.get_document_metadata", map[string]any{"docId": "d1"}, "/services/rest/v2/metadata/retrieve", "d1", `{"status":"OK","reason":{"id":"d1"}}`},
		{"oksign.get_linked_document", map[string]any{"docId": "d1"}, "/services/rest/v1/linkedlist/retrieve", "d1", `{"status":"OK","reason":{"id":"d2"}}`},
		{"oksign.list_users", nil, "/services/rest/v1/users/retrieve", "", `{"status":"OK","reason":[{"id":"u1"}]}`},
	}

	for _, tc := range cases {
		t.Run(tc.action, func(t *testing.T) {
			called := false
			executor := newOksignTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
				called = true
				if r.Method != http.MethodGet || r.URL.Path != tc.path {
					t.Errorf("got %s %s, want GET %s", r.Method, r.URL.Path, tc.path)
				}
				if r.Header.Get("x-oksign-authorization") != "12345;auth-tok;org-tok" {
					t.Errorf("x-oksign-authorization = %q", r.Header.Get("x-oksign-authorization"))
				}
				if tc.docID != "" && r.Header.Get("x-oksign-docid") != tc.docID {
					t.Errorf("x-oksign-docid = %q", r.Header.Get("x-oksign-docid"))
				}
				w.Header().Set("Content-Type", "application/json")
				_, _ = w.Write([]byte(tc.body))
			})
			result, err := executor.Execute(context.Background(), contract.ExecuteRequest{
				ActionID:    tc.action,
				Credentials: oksignTestCredentials,
				Input:       tc.input,
			})
			if err != nil {
				t.Fatalf("Execute: %v", err)
			}
			if !called {
				t.Fatal("upstream was not called")
			}
			if tc.action == "oksign.get_credits" && result.(map[string]any)["quantity"] != float64(5) {
				t.Fatalf("credits = %#v", result)
			}
		})
	}
}

func TestOksignValidationAndErrors(t *testing.T) {
	t.Parallel()

	executor := newOksignTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusUnauthorized)
		_, _ = w.Write([]byte(`{"reason":"auth-tok denied"}`))
	})

	for _, tc := range []struct {
		action string
		input  map[string]any
	}{
		{"oksign.get_document_metadata", nil},
		{"oksign.get_linked_document", nil},
		{"oksign.unknown", nil},
	} {
		_, err := executor.Execute(context.Background(), contract.ExecuteRequest{
			ActionID:    tc.action,
			Credentials: oksignTestCredentials,
			Input:       tc.input,
		})
		if tc.action == "oksign.unknown" {
			providertest.RequireRuntimeStatus(t, err, contract.ErrActionNotFound.Code, http.StatusNotFound)
			continue
		}
		providertest.RequireRuntimeStatus(t, err, contract.ErrInvalidInput.Code, http.StatusUnprocessableEntity)
	}

	_, err := executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID:    "oksign.get_credits",
		Credentials: `{"apiKey":"12345"}`,
	})
	providertest.RequireRuntimeStatus(t, err, contract.ErrCredentialInvalid.Code, http.StatusUnprocessableEntity)

	_, err = executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID:    "oksign.get_credits",
		Credentials: oksignTestCredentials,
	})
	if err == nil || strings.Contains(err.Error(), "auth-tok") || strings.Contains(err.Error(), "org-tok") || strings.Contains(err.Error(), "12345;auth-tok;org-tok") {
		t.Fatalf("expected redacted upstream error, got %v", err)
	}
	providertest.AssertRuntimeCode(t, err, "provider_error")
}
