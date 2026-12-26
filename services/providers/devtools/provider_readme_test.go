package devtools

import (
	"context"
	"encoding/base64"
	"net/http"
	"strings"
	"testing"

	"app/services/contract"
	"app/services/providers/providertest"
)

const readmeTestCredentials = `{"apiKey":"readme-secret"}`

func newReadmeTestExecutor(t *testing.T, handler http.HandlerFunc) *readmeExecutor {
	t.Helper()
	server := providertest.NewProviderTestServer(t, handler)
	executor := NewReadmeExecutor()
	executor.client, executor.baseURL = server.Client(), server.URL
	return executor
}

func TestReadmeActions(t *testing.T) {
	t.Parallel()

	cases := []struct {
		action string
		input  map[string]any
		method string
		path   string
		key    string
		list   bool
	}{
		{"readme.get_project", nil, http.MethodGet, "/", "project", false},
		{"readme.list_versions", nil, http.MethodGet, "/version", "versions", true},
		{"readme.create_version", map[string]any{"version": "1.0", "from": "main"}, http.MethodPost, "/version", "version", false},
		{"readme.delete_version", map[string]any{"versionId": "1.0"}, http.MethodDelete, "/version/1.0", "deleted", false},
		{"readme.list_categories", map[string]any{"perPage": 5, "version": "1.0"}, http.MethodGet, "/categories", "categories", true},
		{"readme.create_category", map[string]any{"title": "Intro", "version": "1.0"}, http.MethodPost, "/categories", "category", false},
		{"readme.get_category", map[string]any{"slug": "intro", "version": "1.0"}, http.MethodGet, "/categories/intro", "category", false},
		{"readme.update_category", map[string]any{"slug": "intro", "title": "New"}, http.MethodPut, "/categories/intro", "category", false},
		{"readme.delete_category", map[string]any{"slug": "intro"}, http.MethodDelete, "/categories/intro", "deleted", false},
		{"readme.list_category_docs", map[string]any{"slug": "intro"}, http.MethodGet, "/categories/intro/docs", "docs", true},
		{"readme.search_docs", map[string]any{"search": "auth"}, http.MethodPost, "/docs/search", "results", true},
		{"readme.create_doc", map[string]any{"title": "Hello"}, http.MethodPost, "/docs", "doc", false},
		{"readme.get_doc", map[string]any{"slug": "hello", "production": true}, http.MethodGet, "/docs/hello/production", "doc", false},
		{"readme.update_doc", map[string]any{"slug": "hello", "title": "Updated"}, http.MethodPut, "/docs/hello", "doc", false},
		{"readme.delete_doc", map[string]any{"slug": "hello"}, http.MethodDelete, "/docs/hello", "deleted", false},
		{"readme.list_custom_pages", nil, http.MethodGet, "/custompages", "customPages", true},
		{"readme.create_custom_page", map[string]any{"title": "Page"}, http.MethodPost, "/custompages", "customPage", false},
		{"readme.get_custom_page", map[string]any{"slug": "page"}, http.MethodGet, "/custompages/page", "customPage", false},
		{"readme.update_custom_page", map[string]any{"slug": "page", "title": "New"}, http.MethodPut, "/custompages/page", "customPage", false},
		{"readme.delete_custom_page", map[string]any{"slug": "page"}, http.MethodDelete, "/custompages/page", "deleted", false},
		{"readme.list_changelogs", nil, http.MethodGet, "/changelogs", "changelogs", true},
		{"readme.create_changelog", map[string]any{"title": "v1", "body": "notes"}, http.MethodPost, "/changelogs", "changelog", false},
		{"readme.get_changelog", map[string]any{"slug": "v1"}, http.MethodGet, "/changelogs/v1", "changelog", false},
		{"readme.update_changelog", map[string]any{"slug": "v1", "title": "v2"}, http.MethodPut, "/changelogs/v1", "changelog", false},
		{"readme.delete_changelog", map[string]any{"slug": "v1"}, http.MethodDelete, "/changelogs/v1", "deleted", false},
		{"readme.list_api_specifications", nil, http.MethodGet, "/api-specification", "apiSpecifications", true},
		{"readme.delete_api_specification", map[string]any{"id": "spec-1"}, http.MethodDelete, "/api-specification/spec-1", "deleted", false},
		{"readme.get_api_registry", map[string]any{"uuid": "u1"}, http.MethodGet, "/api-registry/u1", "registry", false},
		{"readme.get_openapi_schema", nil, http.MethodGet, "/schema", "schema", false},
		{"readme.list_outbound_ips", nil, http.MethodGet, "/outbound-ips", "outboundIps", true},
		{"readme.ask_owlbot", map[string]any{"question": "How?"}, http.MethodPost, "/owlbot/ask", "answer", false},
	}

	for _, tc := range cases {
		executor := newReadmeTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
			if r.Method != tc.method || r.URL.Path != tc.path {
				t.Errorf("%s: got %s %s, want %s %s", tc.action, r.Method, r.URL.Path, tc.method, tc.path)
			}
			if r.Header.Get("Authorization") != "Basic "+base64.StdEncoding.EncodeToString([]byte("readme-secret:")) {
				t.Errorf("%s: missing basic auth", tc.action)
			}
			if tc.action == "readme.create_version" && r.Header.Get("content-type") != "application/json" {
				t.Errorf("create_version missing content-type")
			}
			if tc.action == "readme.list_categories" && r.URL.Query().Get("perPage") != "5" {
				t.Errorf("perPage = %q", r.URL.Query().Get("perPage"))
			}
			w.Header().Set("content-type", "application/json")
			if tc.key == "deleted" {
				w.WriteHeader(http.StatusNoContent)
				return
			}
			if tc.list {
				_, _ = w.Write([]byte(`[{"slug":"x"}]`))
			} else if tc.key == "answer" {
				_, _ = w.Write([]byte(`{"answer":"42","sources":[]}`))
			} else {
				_, _ = w.Write([]byte(`{"slug":"x"}`))
			}
		})
		out, err := executor.Execute(context.Background(), contract.ExecuteRequest{
			ActionID: tc.action, Credentials: readmeTestCredentials, Input: tc.input,
		})
		if err != nil {
			t.Fatalf("%s: %v", tc.action, err)
		}
		record, ok := out.(map[string]any)
		if !ok {
			t.Fatalf("%s: unexpected output %#v", tc.action, out)
		}
		if tc.key == "deleted" {
			if record["deleted"] != true {
				t.Fatalf("%s: %#v", tc.action, out)
			}
		} else if _, ok := record[tc.key]; !ok {
			t.Fatalf("%s: missing %s in %#v", tc.action, tc.key, out)
		}
	}
}

func TestReadmeValidationAndErrors(t *testing.T) {
	t.Parallel()

	executor := newReadmeTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/" {
			w.WriteHeader(http.StatusUnauthorized)
			_, _ = w.Write([]byte(`{"message":"invalid readme-secret"}`))
			return
		}
		w.WriteHeader(http.StatusTooManyRequests)
		_, _ = w.Write([]byte(`{"message":"slow down"}`))
	})

	_, err := executor.Execute(context.Background(), contract.ExecuteRequest{ActionID: "readme.get_project", Credentials: `bad`})
	providertest.AssertRuntimeCode(t, err, contract.ErrCredentialInvalid.Code)

	_, err = executor.Execute(context.Background(), contract.ExecuteRequest{ActionID: "readme.get_category", Credentials: readmeTestCredentials})
	providertest.AssertRuntimeCode(t, err, contract.ErrInvalidInput.Code)

	_, err = executor.Execute(context.Background(), contract.ExecuteRequest{ActionID: "readme.ask_owlbot", Credentials: readmeTestCredentials})
	providertest.AssertRuntimeCode(t, err, contract.ErrInvalidInput.Code)

	_, err = executor.Execute(context.Background(), contract.ExecuteRequest{ActionID: "readme.get_project", Credentials: readmeTestCredentials})
	if err == nil || strings.Contains(err.Error(), "readme-secret") || !strings.Contains(err.Error(), "[REDACTED]") {
		t.Fatalf("expected redacted upstream error, got %v", err)
	}
	providertest.RequireRuntimeStatus(t, err, "provider_error", http.StatusBadGateway)

	_, err = executor.Execute(context.Background(), contract.ExecuteRequest{ActionID: "readme.unknown", Credentials: readmeTestCredentials})
	providertest.AssertRuntimeCode(t, err, contract.ErrActionNotFound.Code)
}
