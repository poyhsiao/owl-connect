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

const elevioTestCredentials = `{"apiKey":"s3cr3t-key","jwt":"jwt-secret"}`

func newElevioTestExecutor(t *testing.T, handler http.HandlerFunc) *elevioExecutor {
	t.Helper()

	server := providertest.NewProviderTestServer(t, handler)
	executor := NewElevioExecutor()
	executor.baseURL = server.URL

	return executor
}

func TestElevioActions(t *testing.T) {
	t.Parallel()

	var apiKey, authorization, articleQuery string
	executor := newElevioTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		apiKey = r.Header.Get("x-api-key")
		authorization = r.Header.Get("authorization")
		if r.URL.Path == "/articles" {
			articleQuery = r.URL.RawQuery
		}
		switch {
		case r.URL.Path == "/categories":
			_, _ = io.WriteString(w, `{"categories":[{"id":1}]}`)
		case r.URL.Path == "/categories/1":
			_, _ = io.WriteString(w, `{"category":{"id":1}}`)
		case r.URL.Path == "/articles":
			_, _ = io.WriteString(w, `{"articles":[{"id":2}],"page_number":1,"total_pages":1}`)
		case r.URL.Path == "/articles/2":
			_, _ = io.WriteString(w, `{"article":{"id":2}}`)
		case strings.HasPrefix(r.URL.Path, "/search/"):
			_, _ = io.WriteString(w, `{"results":[]}`)
		default:
			w.WriteHeader(http.StatusNotFound)
			_, _ = io.WriteString(w, `{"message":"missing"}`)
		}
	})

	cases := []struct {
		action string
		input  map[string]any
	}{
		{"elevio.list_categories", nil},
		{"elevio.get_category", map[string]any{"id": 1}},
		{"elevio.list_articles", map[string]any{"page": 1, "pageSize": 10, "tags": []any{"a", "b"}}},
		{"elevio.get_article", map[string]any{"id": 2}},
		{"elevio.search_articles", map[string]any{"languageCode": "en", "query": "help"}},
	}
	for _, tc := range cases {
		result, err := executor.Execute(context.Background(), contract.ExecuteRequest{
			ActionID: tc.action, Credentials: elevioTestCredentials, Input: tc.input,
		})
		if err != nil {
			t.Fatalf("%s: %v", tc.action, err)
		}
		if result == nil {
			t.Fatalf("%s: nil result", tc.action)
		}
	}
	if apiKey != "s3cr3t-key" || authorization != "Bearer jwt-secret" {
		t.Fatalf("apiKey=%q authorization=%q", apiKey, authorization)
	}
	if !strings.Contains(articleQuery, "tag%5B%5D=a") || !strings.Contains(articleQuery, "page_size=10") {
		t.Fatalf("article query = %q", articleQuery)
	}
}

func TestElevioValidationAndErrors(t *testing.T) {
	t.Parallel()

	executor := newElevioTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusUnauthorized)
		_, _ = io.WriteString(w, `{"message":"s3cr3t-key jwt-secret rejected"}`)
	})
	for _, invalid := range []string{"", "not-json", `{"apiKey":"s3cr3t-key"}`, `{"apiKey":"","jwt":"j"}`} {
		_, err := executor.Execute(context.Background(), contract.ExecuteRequest{
			ActionID: "elevio.list_categories", Credentials: invalid,
		})
		providertest.AssertRuntimeCode(t, err, "connection_credential_invalid")
	}
	for _, tc := range []struct {
		action string
		input  map[string]any
	}{
		{"elevio.get_article", map[string]any{"id": 0}},
		{"elevio.search_articles", map[string]any{"query": "help"}},
	} {
		_, err := executor.Execute(context.Background(), contract.ExecuteRequest{
			ActionID: tc.action, Credentials: elevioTestCredentials, Input: tc.input,
		})
		providertest.AssertRuntimeCode(t, err, "invalid_input")
	}
	_, err := executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID: "elevio.unknown", Credentials: elevioTestCredentials,
	})
	providertest.AssertRuntimeCode(t, err, "action_not_found")
	_, err = executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID: "elevio.list_categories", Credentials: elevioTestCredentials,
	})
	providertest.RequireRuntimeStatus(t, err, "provider_error", 502)
	if strings.Contains(err.Error(), "s3cr3t-key") || strings.Contains(err.Error(), "jwt-secret") {
		t.Fatalf("secret leaked: %v", err)
	}
}

func TestElevioProxy(t *testing.T) {
	t.Parallel()

	server := providertest.NewProviderTestServer(t, func(w http.ResponseWriter, r *http.Request) {
		_, _ = io.WriteString(w, `{"key":"s3cr3t-key","jwt":"jwt-secret"}`)
	})
	proxy := NewElevioProxy()
	proxy.baseURL = strings.Replace(server.URL, "127.0.0.1", "localhost", 1)
	proxy.forward.Resolve = providertest.PublicResolve

	response, err := proxy.Proxy(providertest.ProxyTestContext(t), contract.ProxyRequest{
		Method: http.MethodGet, Path: "/categories",
		Credentials: `{"apiKey":"s3cr3t-key","jwt":"jwt-secret","baseUrl":"` + strings.Replace(server.URL, "127.0.0.1", "localhost", 1) + `"}`,
	})
	if err != nil {
		t.Fatalf("proxy: %v", err)
	}
	if strings.Contains(string(response.Body), "s3cr3t-key") || strings.Contains(string(response.Body), "jwt-secret") {
		t.Fatalf("proxy leaked secret: %s", response.Body)
	}
}
