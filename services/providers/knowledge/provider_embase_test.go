package knowledge

import (
	"context"
	"io"
	"net/http"
	"strings"
	"testing"

	"app/services/contract"
	"app/services/providers/providertest"
)

const embaseTestCredentials = `{"apiKey":"s3cr3t-key","institutionToken":"inst-token"}`

func newEmbaseTestExecutor(t *testing.T, handler http.HandlerFunc) *embaseExecutor {
	t.Helper()

	server := providertest.NewProviderTestServer(t, handler)
	executor := NewEmbaseExecutor()
	executor.baseURL = server.URL

	return executor
}

func TestEmbaseActions(t *testing.T) {
	t.Parallel()

	var apiKey, instToken, searchQuery, articlePath string
	executor := newEmbaseTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		apiKey = r.Header.Get("x-els-apikey")
		instToken = r.Header.Get("x-els-insttoken")
		w.Header().Set("x-ratelimit-limit", "100")
		w.Header().Set("x-ratelimit-remaining", "99")
		w.Header().Set("x-ratelimit-reset", "1700000000")
		switch r.URL.Path {
		case "/article":
			searchQuery = r.URL.Query().Get("query")
			_, _ = io.WriteString(w, `{"header":{"hits":1},"results":[{"dc:title":"Study"}]}`)
		default:
			articlePath = r.URL.EscapedPath()
			_, _ = io.WriteString(w, `{"results":[{"dc:title":"Paper"}]}`)
		}
	})

	result, err := executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID: "embase.search_articles", Credentials: embaseTestCredentials,
		Input: map[string]any{"query": "heart", "count": 1},
	})
	if err != nil {
		t.Fatalf("search_articles: %v", err)
	}
	if result.(map[string]any)["totalResults"] != float64(1) {
		t.Fatalf("search result = %v", result)
	}
	result, err = executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID: "embase.get_article", Credentials: embaseTestCredentials,
		Input: map[string]any{"identifierType": "DOI", "identifier": "10.1000/xyz"},
	})
	if err != nil {
		t.Fatalf("get_article: %v", err)
	}
	if result.(map[string]any)["record"] == nil {
		t.Fatalf("get_article result = %v", result)
	}
	if apiKey != "s3cr3t-key" || instToken != "inst-token" || searchQuery != "heart" || articlePath != "/article/DOI/10.1000%2Fxyz" {
		t.Fatalf("apiKey=%q inst=%q query=%q path=%q", apiKey, instToken, searchQuery, articlePath)
	}
}

func TestEmbaseValidationAndErrors(t *testing.T) {
	t.Parallel()

	executor := newEmbaseTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusUnauthorized)
		_, _ = io.WriteString(w, `{"message":"s3cr3t-key inst-token rejected"}`)
	})
	for _, invalid := range []string{"", "not-json", `{"apiKey":""}`} {
		_, err := executor.Execute(context.Background(), contract.ExecuteRequest{
			ActionID: "embase.search_articles", Credentials: invalid, Input: map[string]any{"query": "heart"},
		})
		providertest.AssertRuntimeCode(t, err, "connection_credential_invalid")
	}
	for _, tc := range []struct {
		action string
		input  map[string]any
	}{
		{"embase.search_articles", map[string]any{}},
		{"embase.search_articles", map[string]any{"query": "a", "alertId": "b"}},
		{"embase.get_article", map[string]any{"identifierType": "DOI"}},
		{"embase.unknown", nil},
	} {
		expect := "invalid_input"
		if tc.action == "embase.unknown" {
			expect = "action_not_found"
		}
		_, err := executor.Execute(context.Background(), contract.ExecuteRequest{
			ActionID: tc.action, Credentials: embaseTestCredentials, Input: tc.input,
		})
		providertest.AssertRuntimeCode(t, err, expect)
	}
	_, err := executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID: "embase.search_articles", Credentials: embaseTestCredentials, Input: map[string]any{"query": "heart"},
	})
	providertest.RequireRuntimeStatus(t, err, "provider_error", 502)
	if strings.Contains(err.Error(), "s3cr3t-key") || strings.Contains(err.Error(), "inst-token") {
		t.Fatalf("secret leaked: %v", err)
	}
}

func TestEmbaseProxy(t *testing.T) {
	t.Parallel()

	server := providertest.NewProviderTestServer(t, func(w http.ResponseWriter, r *http.Request) {
		_, _ = io.WriteString(w, `{"key":"s3cr3t-key","token":"inst-token"}`)
	})
	proxy := NewEmbaseProxy()
	proxy.baseURL = strings.Replace(server.URL, "127.0.0.1", "localhost", 1)
	proxy.forward.Resolve = providertest.PublicResolve

	response, err := proxy.Proxy(providertest.ProxyTestContext(t), contract.ProxyRequest{
		Method: http.MethodGet, Path: "/article",
		Credentials: `{"apiKey":"s3cr3t-key","institutionToken":"inst-token","baseUrl":"` + strings.Replace(server.URL, "127.0.0.1", "localhost", 1) + `"}`,
	})
	if err != nil {
		t.Fatalf("proxy: %v", err)
	}
	if strings.Contains(string(response.Body), "s3cr3t-key") || strings.Contains(string(response.Body), "inst-token") {
		t.Fatalf("proxy leaked secret: %s", response.Body)
	}
}
