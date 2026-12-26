package devtools

import (
	"context"
	"net/http"
	"strings"
	"testing"

	"app/services/contract"
	"app/services/providers/providertest"
)

const searchAPITestCredentials = `{"apiKey":"search-secret"}`

func newSearchAPITestExecutor(t *testing.T, handler http.HandlerFunc) *searchAPIExecutor {
	t.Helper()
	server := providertest.NewProviderTestServer(t, handler)
	executor := NewSearchAPIExecutor()
	executor.client, executor.baseURL = server.Client(), server.URL
	return executor
}

func TestSearchAPIActions(t *testing.T) {
	t.Parallel()

	executor := newSearchAPITestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Query().Get("api_key") != "search-secret" && !strings.HasPrefix(r.URL.Path, "/public_search/") {
			t.Errorf("api_key = %s", r.URL.Query().Get("api_key"))
		}
		switch {
		case r.URL.Path == "/me":
			_, _ = w.Write([]byte(`{"account":{"monthly_allowance":100},"api_usage":{"hourly_rate_limit":10}}`))
		case r.URL.Path == "/search":
			if r.URL.Query().Get("engine") != "google" || r.URL.Query().Get("q") != "hello" {
				t.Errorf("search query = %s", r.URL.RawQuery)
			}
			_, _ = w.Write([]byte(`{"search_metadata":{"id":"1"},"organic_results":[{"title":"A"}]}`))
		case r.URL.Path == "/locations":
			_, _ = w.Write([]byte(`{"locations":[{"name":"Taipei"}]}`))
		case r.URL.Path == "/searches/search_1":
			_, _ = w.Write([]byte(`{"search_metadata":{"id":"search_1"},"organic_results":[]}`))
		case r.URL.Path == "/searches/search_1.html":
			_, _ = w.Write([]byte(`<html>ok</html>`))
		case r.URL.Path == "/searches/search_2":
			w.WriteHeader(http.StatusNotFound)
			_, _ = w.Write([]byte(`{"error":"cached"}`))
		case r.URL.Path == "/public_search/search_2.json":
			_, _ = w.Write([]byte(`{"search_metadata":{"id":"search_2"},"organic_results":[]}`))
		default:
			t.Errorf("unexpected path %s", r.URL.Path)
		}
	})

	for _, tc := range []struct {
		action string
		input  map[string]any
		check  func(map[string]any) bool
	}{
		{"search_api.get_account_info", nil, func(out map[string]any) bool { return out["account"] != nil }},
		{"search_api.search", map[string]any{"engine": "google", "q": "hello"}, func(out map[string]any) bool {
			return out["data"].(map[string]any)["organic_results"] != nil && out["search_metadata"] != nil
		}},
		{"search_api.get_locations", map[string]any{"q": "Taipei"}, func(out map[string]any) bool {
			return len(out["locations"].([]any)) == 1
		}},
		{"search_api.get_cached_search_json", map[string]any{"searchId": "search_1"}, func(out map[string]any) bool {
			return out["search_metadata"].(map[string]any)["id"] == "search_1"
		}},
		{"search_api.get_cached_search_json", map[string]any{"searchId": "search_2"}, func(out map[string]any) bool {
			return out["search_metadata"].(map[string]any)["id"] == "search_2"
		}},
		{"search_api.get_cached_search_html", map[string]any{"searchId": "search_1"}, func(out map[string]any) bool {
			return out["html_content"] == "<html>ok</html>"
		}},
	} {
		out, err := executor.Execute(context.Background(), contract.ExecuteRequest{
			ActionID: tc.action, Credentials: searchAPITestCredentials, Input: tc.input,
		})
		if err != nil {
			t.Fatalf("%s: %v", tc.action, err)
		}
		if !tc.check(out.(map[string]any)) {
			t.Fatalf("%s = %#v", tc.action, out)
		}
	}
}

func TestSearchAPIValidationAndErrors(t *testing.T) {
	t.Parallel()

	executor := newSearchAPITestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusUnauthorized)
		_, _ = w.Write([]byte(`{"error":"bad search-secret"}`))
	})

	_, err := executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID: "search_api.get_account_info", Credentials: `bad`,
	})
	providertest.AssertRuntimeCode(t, err, contract.ErrCredentialInvalid.Code)

	_, err = executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID: "search_api.search", Credentials: searchAPITestCredentials,
		Input: map[string]any{"engine": "google", "q": "x", "location": "Taipei", "uule": "u"},
	})
	providertest.AssertRuntimeCode(t, err, contract.ErrInvalidInput.Code)

	_, err = executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID: "search_api.get_cached_search_json", Credentials: searchAPITestCredentials,
		Input: map[string]any{"searchId": "bad"},
	})
	providertest.AssertRuntimeCode(t, err, contract.ErrInvalidInput.Code)

	_, err = executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID: "search_api.get_account_info", Credentials: searchAPITestCredentials,
	})
	providertest.AssertRuntimeCode(t, err, contract.ErrProviderRequest.Code)
	if !strings.Contains(err.Error(), "[REDACTED]") || strings.Contains(err.Error(), "search-secret") {
		t.Fatalf("secret leaked: %v", err)
	}

	_, err = executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID: "search_api.unknown", Credentials: searchAPITestCredentials,
	})
	providertest.AssertRuntimeCode(t, err, contract.ErrActionNotFound.Code)
}
