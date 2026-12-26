package productivity

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/url"
	"strings"
	"testing"

	"app/services/contract"
	"app/services/providers/providertest"
)

const eversignTestCredentials = `{"apiKey":"secret-eversign-key"}`

func newEversignTestExecutor(t *testing.T, handler http.HandlerFunc) *eversignExecutor {
	t.Helper()

	server := providertest.NewProviderTestServer(t, handler)
	executor := NewEversignExecutor()
	executor.client, executor.baseURL = server.Client(), server.URL

	return executor
}

func TestEversignDocumentActions(t *testing.T) {
	t.Parallel()

	var gotMethod, gotPath string
	var gotQuery url.Values
	var gotBody map[string]any
	executor := newEversignTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		gotMethod, gotPath, gotQuery = r.Method, r.URL.Path, r.URL.Query()
		if r.ContentLength != 0 {
			_ = json.NewDecoder(r.Body).Decode(&gotBody)
		}
		_, _ = io.WriteString(w, `[{"id":1,"name":"Main"}]`)
	})

	if _, err := executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID: "eversign.list_businesses", Credentials: eversignTestCredentials,
	}); err != nil {
		t.Fatalf("list_businesses: %v", err)
	}
	if gotPath != "/business" || gotQuery.Get("access_key") != "secret-eversign-key" {
		t.Errorf("list_businesses = %s %v", gotPath, gotQuery)
	}

	if _, err := executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID: "eversign.create_document",
		Input: map[string]any{
			"businessId": float64(1),
			"files":      []any{map[string]any{"name": "NDA.pdf", "fileUrl": "https://example.com/nda.pdf"}},
			"signers":    []any{map[string]any{"id": float64(1), "name": "Ada", "email": "ada@example.com"}},
		},
		Credentials: eversignTestCredentials,
	}); err != nil {
		t.Fatalf("create_document: %v", err)
	}
	if gotMethod != http.MethodPost || gotPath != "/document" || gotQuery.Get("business_id") != "1" {
		t.Errorf("create_document = %s %s %v", gotMethod, gotPath, gotQuery)
	}
	if files, ok := gotBody["files"].([]any); !ok || len(files) != 1 {
		t.Errorf("body = %#v", gotBody)
	}

	if _, err := executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID:    "eversign.get_document",
		Input:       map[string]any{"businessId": float64(1), "documentHash": "abc"},
		Credentials: eversignTestCredentials,
	}); err != nil {
		t.Fatalf("get_document: %v", err)
	}
	if gotQuery.Get("document_hash") != "abc" {
		t.Errorf("query = %v", gotQuery)
	}

	if _, err := executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID:    "eversign.get_audit_log",
		Input:       map[string]any{"businessId": float64(1), "documentHash": "abc"},
		Credentials: eversignTestCredentials,
	}); err != nil {
		t.Fatalf("get_audit_log: %v", err)
	}
	if gotPath != "/document/abc/audit_log" {
		t.Errorf("audit path = %q", gotPath)
	}

	if _, err := executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID:    "eversign.send_reminder",
		Input:       map[string]any{"businessId": float64(1), "documentHash": "abc", "signerId": float64(2)},
		Credentials: eversignTestCredentials,
	}); err != nil {
		t.Fatalf("send_reminder: %v", err)
	}
	if gotMethod != http.MethodPost || gotPath != "/send_reminder" || gotBody["document_hash"] != "abc" {
		t.Errorf("send_reminder = %s %s %#v", gotMethod, gotPath, gotBody)
	}
}

func TestEversignActionRouting(t *testing.T) {
	t.Parallel()

	cases := []struct {
		action string
		input  map[string]any
		method string
		path   string
		query  url.Values
	}{
		{"eversign.create_document_from_template", map[string]any{
			"businessId": float64(1), "templateId": "t1",
			"signers": []any{map[string]any{"role": "Signer1"}},
		}, http.MethodPost, "/document", url.Values{"business_id": {"1"}}},
		{"eversign.list_documents", map[string]any{"businessId": float64(1), "limit": float64(5)}, http.MethodGet, "/document", url.Values{"type": {"all"}, "limit": {"5"}}},
		{"eversign.list_templates", map[string]any{"businessId": float64(1)}, http.MethodGet, "/document", url.Values{"type": {"templates"}}},
		{"eversign.reassign_signer", map[string]any{
			"businessId": float64(1), "documentHash": "abc", "signerId": float64(2),
			"newSignerName": "Bob", "newSignerEmail": "bob@example.com",
		}, http.MethodPost, "/reassign", url.Values{"business_id": {"1"}}},
	}
	for _, tc := range cases {
		t.Run(tc.action, func(t *testing.T) {
			var gotMethod, gotPath string
			var gotQuery url.Values
			executor := newEversignTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
				gotMethod, gotPath, gotQuery = r.Method, r.URL.Path, r.URL.Query()
				_, _ = io.WriteString(w, `{"success":true}`)
			})
			out, err := executor.Execute(context.Background(), contract.ExecuteRequest{
				ActionID: tc.action, Input: tc.input, Credentials: eversignTestCredentials,
			})
			if err != nil {
				t.Fatalf("%s: %v", tc.action, err)
			}
			if gotMethod != tc.method || gotPath != tc.path {
				t.Errorf("request = %s %s, want %s %s", gotMethod, gotPath, tc.method, tc.path)
			}
			for key, want := range tc.query {
				if gotQuery.Get(key) != want[0] {
					t.Errorf("query[%s] = %v, want %v", key, gotQuery[key], want)
				}
			}
			if out == nil {
				t.Fatal("nil output")
			}
		})
	}
}

func TestEversignValidationCredentialErrorsAndRedaction(t *testing.T) {
	t.Parallel()

	executor := newEversignTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		_, _ = io.WriteString(w, `{}`)
	})

	_, err := executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID: "eversign.list_documents", Input: map[string]any{}, Credentials: eversignTestCredentials,
	})
	providertest.AssertRuntimeCode(t, err, "invalid_input")

	_, err = executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID:    "eversign.create_document",
		Input:       map[string]any{"businessId": float64(1), "files": []any{}, "signers": []any{}},
		Credentials: eversignTestCredentials,
	})
	providertest.AssertRuntimeCode(t, err, "invalid_input")

	_, err = executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID: "eversign.list_businesses", Credentials: `{}`,
	})
	providertest.AssertRuntimeCode(t, err, "connection_credential_invalid")

	_, err = executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID: "eversign.unknown", Credentials: eversignTestCredentials,
	})
	providertest.AssertRuntimeCode(t, err, "action_not_found")

	bad := newEversignTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusUnauthorized)
		_, _ = io.WriteString(w, `{"message":"invalid secret-eversign-key"}`)
	})
	_, err = bad.Execute(context.Background(), contract.ExecuteRequest{
		ActionID: "eversign.list_businesses", Credentials: eversignTestCredentials,
	})
	providertest.RequireRuntimeStatus(t, err, "provider_error", http.StatusBadGateway)
	if strings.Contains(err.Error(), "secret-eversign-key") {
		t.Fatalf("secret leaked in error: %v", err)
	}
}
