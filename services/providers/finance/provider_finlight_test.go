package finance

import (
	"context"
	"encoding/json"
	"net/http"
	"strings"
	"testing"

	"app/services/contract"
	"app/services/providers/providertest"
)

func finlightTestExecutor(t *testing.T, handler http.HandlerFunc) *finlightExecutor {
	t.Helper()
	server := providertest.NewProviderTestServer(t, handler)
	return &finlightExecutor{client: server.Client(), baseURL: server.URL}
}

func finlightExecute(e *finlightExecutor, action string, input map[string]any) (any, error) {
	return e.Execute(context.Background(), contract.ExecuteRequest{
		ActionID:    action,
		Input:       input,
		Credentials: `{"apiKey":"finlight-secret"}`,
	})
}

func TestFinlightExecutorActions(t *testing.T) {
	t.Parallel()
	var method, path, key, rawQuery string
	var body map[string]any
	e := finlightTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		method, path, key, rawQuery = r.Method, r.URL.Path, r.Header.Get("X-API-KEY"), r.URL.RawQuery
		switch path {
		case "/sources":
			_, _ = w.Write([]byte(`{"sources":[{"domain":"reuters.com"}]}`))
		case "/articles":
			_ = json.NewDecoder(r.Body).Decode(&body)
			_, _ = w.Write([]byte(`{"status":"ok","articles":[{"title":"t"}]}`))
		default:
			_, _ = w.Write([]byte(`{"status":"ok","article":{"title":"t"}}`))
		}
	})

	out, err := finlightExecute(e, "finlight.list_sources", nil)
	if err != nil || method != http.MethodGet || key != "finlight-secret" || out.(map[string]any)["sources"] == nil {
		t.Fatalf("list_sources: %v %s %s %#v", err, method, key, out)
	}

	out, err = finlightExecute(e, "finlight.search_articles", map[string]any{"query": "earnings", "pageSize": 10})
	if err != nil || method != http.MethodPost || path != "/articles" || body["query"] != "earnings" {
		t.Fatalf("search_articles: %v %s %s %#v", err, method, path, body)
	}
	if out.(map[string]any)["articles"] == nil {
		t.Fatalf("search output = %#v", out)
	}

	out, err = finlightExecute(e, "finlight.get_article_by_link", map[string]any{"link": "https://example.com/news"})
	if err != nil || path != "/articles/by-link" || !strings.Contains(rawQuery, "link=https%3A%2F%2Fexample.com%2Fnews") {
		t.Fatalf("get_article_by_link: %v %s %#v", err, rawQuery, out)
	}
	if out.(map[string]any)["article"] == nil {
		t.Fatalf("article output = %#v", out)
	}
}

func TestFinlightExecutorValidation(t *testing.T) {
	t.Parallel()
	e := finlightTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		t.Errorf("unexpected upstream request: %s", r.URL)
	})
	cases := []struct {
		action string
		input  map[string]any
	}{
		{"finlight.unknown", nil},
		{"finlight.get_article_by_link", map[string]any{"link": ""}},
		{"finlight.get_article_by_link", map[string]any{"link": "not-a-url"}},
		{"finlight.search_articles", map[string]any{"pageSize": 101}},
		{"finlight.search_articles", map[string]any{"page": 0}},
		{"finlight.search_articles", map[string]any{"order": "SIDEWAYS"}},
		{"finlight.search_articles", map[string]any{"categories": []any{"unknown"}}},
	}
	_, err := finlightExecute(e, "finlight.unknown", nil)
	providertest.AssertRuntimeCode(t, err, "action_not_found")
	for _, tc := range cases[1:] {
		_, err = finlightExecute(e, tc.action, tc.input)
		providertest.AssertRuntimeCode(t, err, "invalid_input")
	}
	_, err = finlightExecute(e, "finlight.search_articles", map[string]any{"orderBy": "invalid"})
	providertest.AssertRuntimeCode(t, err, "invalid_input")
}

func TestFinlightExecutorErrorsAndRedaction(t *testing.T) {
	t.Parallel()
	e := finlightTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusUnauthorized)
		_, _ = w.Write([]byte(`{"statusCode":401,"message":"Unauthorized for finlight-secret"}`))
	})
	_, err := finlightExecute(e, "finlight.list_sources", nil)
	providertest.RequireRuntimeStatus(t, err, "provider_error", 502)
	if strings.Contains(err.Error(), "finlight-secret") {
		t.Fatalf("secret leaked in error: %v", err)
	}

	e429 := finlightTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusTooManyRequests)
		_, _ = w.Write([]byte(`{"message":"slow down"}`))
	})
	_, err = finlightExecute(e429, "finlight.list_sources", nil)
	providertest.RequireRuntimeStatus(t, err, "rate_limited", 429)

	bad := finlightTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		_, _ = w.Write([]byte(`{"articles":"not-array"}`))
	})
	_, err = bad.Execute(context.Background(), contract.ExecuteRequest{
		ActionID: "finlight.search_articles", Credentials: `{"apiKey":"k"}`,
	})
	providertest.AssertRuntimeCode(t, err, "provider_error")
}

func TestFinlightExecutorCredentialErrors(t *testing.T) {
	t.Parallel()
	e := finlightTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {})
	for _, credentials := range []string{"", "not-json", `{"apiKey":""}`} {
		_, err := e.Execute(context.Background(), contract.ExecuteRequest{
			ActionID: "finlight.list_sources", Credentials: credentials,
		})
		providertest.AssertRuntimeCode(t, err, "connection_credential_invalid")
	}
}
