package knowledge

import (
	"context"
	"io"
	"net/http"
	"net/http/httptest"
	"testing"

	"app/services/contract"
	"app/services/providers/providertest"
)

func TestUnpaywallActions(t *testing.T) {
	t.Parallel()
	status := http.StatusOK
	var lastPath, lastQuery string
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		lastPath, lastQuery = r.URL.Path, r.URL.RawQuery
		if status != http.StatusOK {
			w.WriteHeader(status)
			_, _ = io.WriteString(w, `quota exceeded`)
			return
		}
		if lastPath == "/v2/search" {
			_, _ = io.WriteString(w, `{"results":[{"doi":"10.1/x"}],"elapsed_seconds":0.2}`)
			return
		}
		_, _ = io.WriteString(w, `{"doi":"10.1038/nature12373","is_oa":true}`)
	}))
	t.Cleanup(server.Close)
	executor := &unpaywallExecutor{client: server.Client(), apiURL: server.URL + "/v2"}
	credentials := `{"email":"researcher@example.com"}`
	ctx := context.Background()

	out, err := executor.Execute(ctx, contract.ExecuteRequest{ActionID: "unpaywall.get_doi", Input: map[string]any{"doi": "https://doi.org/10.1038/nature12373"}, Credentials: credentials})
	if err != nil {
		t.Fatalf("get doi: %v", err)
	}
	if lastPath != "/v2/10.1038/nature12373" || lastQuery != "email=researcher%40example.com" {
		t.Fatalf("request = %s?%s", lastPath, lastQuery)
	}
	if out.(map[string]any)["record"].(map[string]any)["is_oa"] != true {
		t.Fatalf("out = %#v", out)
	}

	out, err = executor.Execute(ctx, contract.ExecuteRequest{ActionID: "unpaywall.search_articles", Input: map[string]any{"query": "cancer", "page": float64(2), "isOa": true}, Credentials: credentials})
	if err != nil {
		t.Fatalf("search: %v", err)
	}
	if lastQuery != "email=researcher%40example.com&is_oa=true&page=2&query=cancer" {
		t.Fatalf("query = %q", lastQuery)
	}
	if out.(map[string]any)["elapsedSeconds"] != 0.2 || out.(map[string]any)["page"] != 2 {
		t.Fatalf("out = %#v", out)
	}

	status = http.StatusTooManyRequests
	_, err = executor.Execute(ctx, contract.ExecuteRequest{ActionID: "unpaywall.get_doi", Input: map[string]any{"doi": "10.1/x"}, Credentials: credentials})
	providertest.AssertRuntimeCode(t, err, "rate_limited")

	status = http.StatusNotFound
	_, err = executor.Execute(ctx, contract.ExecuteRequest{ActionID: "unpaywall.get_doi", Input: map[string]any{"doi": "10.1/x"}, Credentials: credentials})
	providertest.AssertRuntimeCode(t, err, "invalid_input")

	status = http.StatusOK
	_, err = executor.Execute(ctx, contract.ExecuteRequest{ActionID: "unpaywall.get_doi", Input: map[string]any{"doi": "10.1/x"}, Credentials: `{"email":"not-an-email"}`})
	providertest.AssertRuntimeCode(t, err, "connection_credential_invalid")
}

func TestUnpaywallIdentity(t *testing.T) {
	t.Parallel()
	status := http.StatusOK
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(status)
		_, _ = io.WriteString(w, `{"doi":"10.1038/nature12373"}`)
	}))
	t.Cleanup(server.Close)
	executor := &unpaywallExecutor{client: server.Client(), apiURL: server.URL + "/v2"}

	identity, err := executor.QueryIdentity(context.Background(), `{"email":"researcher@example.com"}`)
	if err != nil || identity != "researcher@example.com" {
		t.Fatalf("identity = %q, %v", identity, err)
	}

	status = http.StatusInternalServerError
	_, err = executor.QueryIdentity(context.Background(), `{"email":"researcher@example.com"}`)
	providertest.AssertRuntimeCode(t, err, "provider_error")
}
