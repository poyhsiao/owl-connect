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

const contentfulTestCredentials = `{"apiKey":"contentful-secret"}`

func newContentfulTestExecutor(t *testing.T, handler http.HandlerFunc) *contentfulExecutor {
	t.Helper()

	server := providertest.NewProviderTestServer(t, handler)
	executor := NewContentfulExecutor()
	executor.client, executor.baseURL = server.Client(), server.URL

	return executor
}

func TestContentfulActions(t *testing.T) {
	t.Parallel()

	var seen []string
	executor := newContentfulTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		seen = append(seen, r.Method+" "+r.URL.Path)
		if r.Header.Get("Authorization") != "Bearer contentful-secret" ||
			r.Header.Get("Accept") != "application/vnd.contentful.management.v1+json" {
			t.Errorf("headers = %v", r.Header)
		}
		switch {
		case r.URL.Path == "/users/me":
			_, _ = io.WriteString(w, `{"sys":{"id":"u1"},"email":"dev@example.com"}`)
		case r.URL.Path == "/spaces":
			_, _ = io.WriteString(w, `{"items":[{"sys":{"id":"sp1"}}],"total":1,"skip":0,"limit":100}`)
		case strings.HasSuffix(r.URL.Path, "/environments"):
			_, _ = io.WriteString(w, `{"items":[{"sys":{"id":"master"}}],"total":1,"skip":0,"limit":100}`)
		case strings.HasSuffix(r.URL.Path, "/content_types"):
			_, _ = io.WriteString(w, `{"items":[{"sys":{"id":"article"}}],"total":1,"skip":0,"limit":100}`)
		case strings.HasSuffix(r.URL.Path, "/entries") && r.Method == http.MethodGet:
			_, _ = io.WriteString(w, `{"items":[{"sys":{"id":"e1"}}],"total":1,"skip":0,"limit":100}`)
		case strings.HasSuffix(r.URL.Path, "/entries") && r.Method == http.MethodPost:
			if r.Header.Get("x-contentful-content-type") != "article" {
				t.Errorf("content-type header = %q", r.Header.Get("x-contentful-content-type"))
			}
			_, _ = io.WriteString(w, `{"sys":{"id":"e2"},"fields":{}}`)
		case strings.HasSuffix(r.URL.Path, "/entries/e1") && r.Method == http.MethodGet:
			_, _ = io.WriteString(w, `{"sys":{"id":"e1"},"fields":{}}`)
		case strings.HasSuffix(r.URL.Path, "/entries/e1") && r.Method == http.MethodPut:
			if r.Header.Get("x-contentful-version") != "3" {
				t.Errorf("version header = %q", r.Header.Get("x-contentful-version"))
			}
			_, _ = io.WriteString(w, `{"sys":{"id":"e1","version":4},"fields":{}}`)
		default:
			t.Errorf("unexpected %s %s", r.Method, r.URL.Path)
		}
	})

	for _, test := range []struct {
		action string
		input  map[string]any
		field  string
	}{
		{"contentful.get_current_user", nil, "user"},
		{"contentful.list_spaces", map[string]any{"limit": float64(5)}, "spaces"},
		{"contentful.list_environments", map[string]any{"spaceId": "sp1"}, "environments"},
		{"contentful.list_content_types", map[string]any{"spaceId": "sp1", "environmentId": "master"}, "contentTypes"},
		{"contentful.list_entries", map[string]any{"spaceId": "sp1", "environmentId": "master", "contentType": "article"}, "entries"},
		{"contentful.get_entry", map[string]any{"spaceId": "sp1", "environmentId": "master", "entryId": "e1"}, "entry"},
		{"contentful.create_entry", map[string]any{"spaceId": "sp1", "environmentId": "master", "contentType": "article", "fields": map[string]any{"title": map[string]any{"en-US": "Hi"}}}, "entry"},
		{"contentful.update_entry", map[string]any{"spaceId": "sp1", "environmentId": "master", "entryId": "e1", "contentType": "article", "version": float64(3), "fields": map[string]any{}}, "entry"},
	} {
		out, err := executor.Execute(context.Background(), contract.ExecuteRequest{
			ActionID: test.action, Input: test.input, Credentials: contentfulTestCredentials,
		})
		if err != nil {
			t.Fatalf("%s: %v", test.action, err)
		}
		if _, ok := out.(map[string]any)[test.field]; !ok {
			t.Fatalf("%s missing %s: %#v", test.action, test.field, out)
		}
	}
	if len(seen) != 8 {
		t.Fatalf("seen = %v", seen)
	}
}

func TestContentfulValidationCredentialsAndErrors(t *testing.T) {
	t.Parallel()

	executor := newContentfulTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/users/me" {
			w.WriteHeader(http.StatusUnauthorized)
			_, _ = io.WriteString(w, `{"message":"bad contentful-secret"}`)
			return
		}
		w.WriteHeader(http.StatusNotFound)
		_, _ = io.WriteString(w, `{"message":"entry not found"}`)
	})

	for _, test := range []struct {
		action      string
		input       map[string]any
		credentials string
		code        string
		status      int
	}{
		{"contentful.list_entries", map[string]any{"spaceId": "sp1"}, contentfulTestCredentials, "invalid_input", http.StatusUnprocessableEntity},
		{"contentful.create_entry", map[string]any{"spaceId": "sp1", "environmentId": "master", "contentType": "article"}, contentfulTestCredentials, "invalid_input", http.StatusUnprocessableEntity},
		{"contentful.update_entry", map[string]any{"spaceId": "sp1", "environmentId": "master", "entryId": "e1", "contentType": "article", "version": float64(0), "fields": map[string]any{}}, contentfulTestCredentials, "invalid_input", http.StatusUnprocessableEntity},
		{"contentful.get_current_user", nil, "", "connection_credential_invalid", http.StatusUnprocessableEntity},
		{"contentful.get_current_user", nil, `{"apiKey":"contentful-secret"}`, "invalid_input", http.StatusUnprocessableEntity},
	} {
		_, err := executor.Execute(context.Background(), contract.ExecuteRequest{
			ActionID: test.action, Input: test.input, Credentials: test.credentials,
		})
		providertest.RequireRuntimeStatus(t, err, test.code, test.status)
	}

	_, err := executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID: "contentful.get_current_user", Credentials: contentfulTestCredentials,
	})
	providertest.RequireRuntimeStatus(t, err, "invalid_input", http.StatusUnprocessableEntity)
	if got := err.Error(); strings.Contains(got, "contentful-secret") {
		t.Fatalf("message leaked secret: %q", got)
	}

	upstream := newContentfulTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusInternalServerError)
		_, _ = io.WriteString(w, `{"message":"upstream saw contentful-secret"}`)
	})
	_, err = upstream.Execute(context.Background(), contract.ExecuteRequest{
		ActionID: "contentful.get_current_user", Credentials: contentfulTestCredentials,
	})
	providertest.RequireRuntimeStatus(t, err, "provider_error", http.StatusBadGateway)
	if got := err.Error(); strings.Contains(got, "contentful-secret") || !strings.Contains(got, "[REDACTED]") {
		t.Fatalf("message = %q", got)
	}
}
