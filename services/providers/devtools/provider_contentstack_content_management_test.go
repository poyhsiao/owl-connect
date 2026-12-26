package devtools

import (
	"context"
	"io"
	"net/http"
	"strings"
	"testing"

	"app/services/contract"
	"app/services/providers/providertest"
)

const contentstackManagementTestCredentials = `{"apiKey":"mgmt-secret","stackApiKey":"stack-key","branch":"main"}`

func newContentstackManagementTestExecutor(t *testing.T, handler http.HandlerFunc) *contentstackContentManagementExecutor {
	t.Helper()

	server := providertest.NewProviderTestServer(t, handler)
	executor := NewContentstackContentManagementExecutor()
	executor.client, executor.baseURL = server.Client(), server.URL+"/v3"

	return executor
}

func TestContentstackManagementActions(t *testing.T) {
	t.Parallel()

	var seen []string
	executor := newContentstackManagementTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		seen = append(seen, r.Method+" "+r.URL.Path)
		if r.Header.Get("Authorization") != "mgmt-secret" || r.Header.Get("api_key") != "stack-key" || r.Header.Get("branch") != "main" {
			t.Errorf("headers = %v", r.Header)
		}
		switch {
		case r.URL.Path == "/v3/content_types" && r.Method == http.MethodGet:
			_, _ = io.WriteString(w, `{"content_types":[{"uid":"article"}],"count":1}`)
		case r.URL.Path == "/v3/content_types/article" && r.Method == http.MethodGet:
			_, _ = io.WriteString(w, `{"content_type":{"uid":"article"}}`)
		case r.URL.Path == "/v3/content_types/article/entries" && r.Method == http.MethodGet:
			_, _ = io.WriteString(w, `{"entries":[{"uid":"e1"}],"count":1}`)
		case r.URL.Path == "/v3/content_types/article/entries" && r.Method == http.MethodPost:
			_, _ = io.WriteString(w, `{"entry":{"uid":"e2"}}`)
		case r.URL.Path == "/v3/content_types/article/entries/e1" && r.Method == http.MethodGet:
			_, _ = io.WriteString(w, `{"entry":{"uid":"e1"}}`)
		case r.URL.Path == "/v3/content_types/article/entries/e1" && r.Method == http.MethodPut:
			_, _ = io.WriteString(w, `{"entry":{"uid":"e1","title":"Updated"}}`)
		default:
			t.Errorf("unexpected %s %s", r.Method, r.URL.Path)
		}
	})

	for _, test := range []struct {
		action string
		input  map[string]any
		field  string
	}{
		{"contentstack_content_management.list_content_types", nil, "contentTypes"},
		{"contentstack_content_management.get_content_type", map[string]any{"contentTypeUid": "article"}, "contentType"},
		{"contentstack_content_management.list_entries", map[string]any{"contentTypeUid": "article"}, "entries"},
		{"contentstack_content_management.get_entry", map[string]any{"contentTypeUid": "article", "entryUid": "e1"}, "entry"},
		{"contentstack_content_management.create_entry", map[string]any{"contentTypeUid": "article", "entry": map[string]any{"title": "New"}}, "entry"},
		{"contentstack_content_management.update_entry", map[string]any{"contentTypeUid": "article", "entryUid": "e1", "entry": map[string]any{"title": "Updated"}}, "entry"},
	} {
		out, err := executor.Execute(context.Background(), contract.ExecuteRequest{
			ActionID: test.action, Input: test.input, Credentials: contentstackManagementTestCredentials,
		})
		if err != nil {
			t.Fatalf("%s: %v", test.action, err)
		}
		if _, ok := out.(map[string]any)[test.field]; !ok {
			t.Fatalf("%s missing %s: %#v", test.action, test.field, out)
		}
	}
	if len(seen) != 6 {
		t.Fatalf("seen = %v", seen)
	}
}

func TestContentstackManagementValidationCredentialsAndErrors(t *testing.T) {
	t.Parallel()

	executor := newContentstackManagementTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusInternalServerError)
		_, _ = io.WriteString(w, `{"error_message":"mgmt-secret stack-key failed"}`)
	})

	for _, test := range []struct {
		action      string
		input       map[string]any
		credentials string
		code        string
		status      int
	}{
		{"contentstack_content_management.get_entry", map[string]any{"contentTypeUid": "article"}, contentstackManagementTestCredentials, "invalid_input", http.StatusUnprocessableEntity},
		{"contentstack_content_management.create_entry", map[string]any{"contentTypeUid": "article"}, contentstackManagementTestCredentials, "invalid_input", http.StatusUnprocessableEntity},
		{"contentstack_content_management.list_content_types", nil, `{"apiKey":"mgmt-secret"}`, "connection_credential_invalid", http.StatusUnprocessableEntity},
		{"contentstack_content_management.list_content_types", nil, "", "connection_credential_invalid", http.StatusUnprocessableEntity},
	} {
		_, err := executor.Execute(context.Background(), contract.ExecuteRequest{
			ActionID: test.action, Input: test.input, Credentials: test.credentials,
		})
		providertest.RequireRuntimeStatus(t, err, test.code, test.status)
	}

	_, err := executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID: "contentstack_content_management.list_content_types", Credentials: contentstackManagementTestCredentials,
	})
	providertest.RequireRuntimeStatus(t, err, "provider_error", http.StatusBadGateway)
	if got := err.Error(); strings.Contains(got, "mgmt-secret") || strings.Contains(got, "stack-key") || !strings.Contains(got, "[REDACTED]") {
		t.Fatalf("message = %q", got)
	}
}
