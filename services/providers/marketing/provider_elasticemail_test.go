package marketing

import (
	"context"
	"io"
	"net/http"
	"strings"
	"testing"

	"app/services/contract"
	"app/services/providers/providertest"
)

func newElasticemailTestExecutor(t *testing.T, handler http.HandlerFunc) *elasticemailExecutor {
	t.Helper()

	server := providertest.NewProviderTestServer(t, handler)
	executor := NewElasticemailExecutor()
	executor.baseURL = server.URL

	return executor
}

func TestElasticemailActions(t *testing.T) {
	t.Parallel()

	var calls []string
	var apiKeyHeader string
	executor := newElasticemailTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		apiKeyHeader = r.Header.Get("X-ElasticEmail-ApiKey")
		calls = append(calls, r.Method+" "+r.URL.Path)
		switch {
		case r.Method == http.MethodDelete:
			w.WriteHeader(http.StatusNoContent)
		case r.URL.Path == "/contacts" && r.Method == http.MethodGet:
			_, _ = io.WriteString(w, `[{"Email":"a@example.com"}]`)
		case r.URL.Path == "/lists" && r.Method == http.MethodGet:
			_, _ = io.WriteString(w, `[{"ListName":"news"}]`)
		default:
			_, _ = io.WriteString(w, `{"success":true}`)
		}
	})

	credentials := `{"apiKey":"s3cr3t-key"}`
	cases := []struct {
		action string
		input  map[string]any
	}{
		{"elasticemail.list_contacts", map[string]any{"limit": 10, "offset": 0}},
		{"elasticemail.get_contact", map[string]any{"email": "a@example.com"}},
		{"elasticemail.add_contacts", map[string]any{"contacts": []any{map[string]any{"email": "a@example.com", "firstName": "A"}}, "listNames": []any{"news"}}},
		{"elasticemail.update_contact", map[string]any{"email": "a@example.com", "firstName": "B"}},
		{"elasticemail.delete_contact", map[string]any{"email": "a@example.com"}},
		{"elasticemail.list_lists", nil},
		{"elasticemail.get_list", map[string]any{"listName": "news"}},
		{"elasticemail.create_list", map[string]any{"listName": "news", "allowUnsubscribe": true}},
		{"elasticemail.update_list", map[string]any{"listName": "news", "newListName": "updates"}},
		{"elasticemail.delete_list", map[string]any{"listName": "news"}},
		{"elasticemail.list_contacts_in_list", map[string]any{"listName": "news", "limit": 5}},
		{"elasticemail.add_contacts_to_list", map[string]any{"listName": "news", "emails": []any{"a@example.com"}}},
		{"elasticemail.remove_contacts_from_list", map[string]any{"listName": "news", "emails": []any{"a@example.com"}}},
	}
	for _, tc := range cases {
		result, err := executor.Execute(context.Background(), contract.ExecuteRequest{
			ActionID: tc.action, Credentials: credentials, Input: tc.input,
		})
		if err != nil {
			t.Fatalf("%s: %v", tc.action, err)
		}
		if result == nil {
			t.Fatalf("%s: nil result", tc.action)
		}
	}
	if len(calls) != len(cases) || apiKeyHeader != "s3cr3t-key" {
		t.Fatalf("calls = %v, apiKey = %q", calls, apiKeyHeader)
	}
}

func TestElasticemailValidationAndErrors(t *testing.T) {
	t.Parallel()

	executor := newElasticemailTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusForbidden)
		_, _ = io.WriteString(w, `{"Message":"s3cr3t-key blocked"}`)
	})
	credentials := `{"apiKey":"s3cr3t-key"}`

	for _, tc := range []struct {
		action string
		input  map[string]any
	}{
		{"elasticemail.get_contact", nil},
		{"elasticemail.add_contacts", map[string]any{"contacts": []any{map[string]any{}}}},
		{"elasticemail.create_list", nil},
		{"elasticemail.add_contacts_to_list", map[string]any{"listName": "news", "emails": []any{}}},
	} {
		_, err := executor.Execute(context.Background(), contract.ExecuteRequest{
			ActionID: tc.action, Credentials: credentials, Input: tc.input,
		})
		providertest.AssertRuntimeCode(t, err, "invalid_input")
	}
	_, err := executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID: "elasticemail.unknown", Credentials: credentials,
	})
	providertest.AssertRuntimeCode(t, err, "action_not_found")
	for _, invalid := range []string{"", "not-json", `{"apiKey":""}`} {
		_, err := executor.Execute(context.Background(), contract.ExecuteRequest{
			ActionID: "elasticemail.list_contacts", Credentials: invalid,
		})
		providertest.AssertRuntimeCode(t, err, "connection_credential_invalid")
	}
	_, err = executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID: "elasticemail.list_contacts", Credentials: credentials,
	})
	providertest.RequireRuntimeStatus(t, err, "provider_error", 502)
	if strings.Contains(err.Error(), "s3cr3t-key") {
		t.Fatalf("secret leaked: %v", err)
	}
}

func TestElasticemailProxy(t *testing.T) {
	t.Parallel()

	server := providertest.NewProviderTestServer(t, func(w http.ResponseWriter, r *http.Request) {
		_, _ = io.WriteString(w, `{"key":"s3cr3t-key"}`)
	})
	proxy := NewElasticemailProxy()
	proxy.baseURL = strings.Replace(server.URL, "127.0.0.1", "localhost", 1)
	proxy.forward.Resolve = providertest.PublicResolve

	response, err := proxy.Proxy(providertest.ProxyTestContext(t), contract.ProxyRequest{
		Method: http.MethodGet, Path: "/contacts",
		Credentials: `{"apiKey":"s3cr3t-key","baseUrl":"` + strings.Replace(server.URL, "127.0.0.1", "localhost", 1) + `"}`,
	})
	if err != nil {
		t.Fatalf("proxy: %v", err)
	}
	if strings.Contains(string(response.Body), "s3cr3t-key") {
		t.Fatalf("proxy leaked key: %s", response.Body)
	}
}
