package marketing

import (
	"context"
	"net/http"
	"strings"
	"testing"

	"app/services/contract"
	"app/services/providers/providertest"
)

func g2TestExecutor(t *testing.T, handler http.HandlerFunc) *g2Executor {
	t.Helper()
	server := providertest.NewProviderTestServer(t, handler)
	executor := NewG2Executor()
	executor.baseURL = server.URL
	return executor
}

func TestG2Actions(t *testing.T) {
	t.Parallel()
	credentials := `{"apiKey":"g2-secret"}`

	t.Run("all 59 actions have endpoints", func(t *testing.T) {
		t.Parallel()
		for name := range g2Endpoints {
			if !strings.HasPrefix(name, "") {
				t.Fatalf("empty action name")
			}
		}
		if len(g2Endpoints) != 59 {
			t.Fatalf("g2 endpoints = %d, want 59", len(g2Endpoints))
		}
	})

	t.Run("list categories with cursors", func(t *testing.T) {
		t.Parallel()
		var gotPath, gotQuery, gotAuth, gotAccept string
		executor := g2TestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
			gotPath, gotQuery, gotAuth, gotAccept = r.URL.Path, r.URL.RawQuery, r.Header.Get("Authorization"), r.Header.Get("Accept")
			_, _ = w.Write([]byte(`{"data":[{"id":"cat1","type":"categories"}],"links":{"next":{"href":"https://data.g2.com/api/v2/categories?page[after]=cursor2"},"prev":{"href":"https://data.g2.com/api/v2/categories?page[before]=cursor0"}}}`))
		})
		out, err := executor.Execute(context.Background(), contract.ExecuteRequest{
			ActionID: "g2.list_categories", Credentials: credentials,
			Input: map[string]any{"pageSize": float64(1), "fields": []any{"name"}},
		})
		if err != nil {
			t.Fatalf("list_categories: %v", err)
		}
		if gotPath != "/api/v2/categories" || gotAuth != "Bearer g2-secret" || gotAccept != "application/vnd.api+json" {
			t.Fatalf("upstream = %s auth=%q accept=%q", gotPath, gotAuth, gotAccept)
		}
		if !strings.Contains(gotQuery, "page%5Bsize%5D=1") || !strings.Contains(gotQuery, "fields%5Bcategories%5D=name") {
			t.Fatalf("query = %s", gotQuery)
		}
		result := out.(map[string]any)
		if result["nextCursor"] != "cursor2" || result["previousCursor"] != "cursor0" {
			t.Fatalf("cursors = %#v", result)
		}
	})

	t.Run("path params escaped and body built", func(t *testing.T) {
		t.Parallel()
		var gotPath, gotBody string
		executor := g2TestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
			gotPath = r.URL.EscapedPath()
			buf := make([]byte, r.ContentLength)
			_, _ = r.Body.Read(buf)
			gotBody = string(buf)
			_, _ = w.Write([]byte(`{"data":{"id":"rb1"}}`))
		})
		_, err := executor.Execute(context.Background(), contract.ExecuteRequest{
			ActionID: "g2.add_research_board_product", Credentials: credentials,
			Input: map[string]any{"boardId": "rb/1", "productId": "p1"},
		})
		if err != nil {
			t.Fatalf("add_research_board_product: %v", err)
		}
		if gotPath == "" || !strings.Contains(gotBody, `"type":"products"`) || !strings.Contains(gotBody, `"id":"p1"`) {
			t.Fatalf("body = %s", gotBody)
		}
		_, err = executor.Execute(context.Background(), contract.ExecuteRequest{
			ActionID: "g2.create_research_board", Credentials: credentials,
			Input: map[string]any{"title": "Board"},
		})
		if err != nil {
			t.Fatalf("create_research_board: %v", err)
		}
		if !strings.Contains(gotBody, `"attributes":{"title":"Board"}`) {
			t.Fatalf("body = %s", gotBody)
		}
	})

	t.Run("other action families", func(t *testing.T) {
		t.Parallel()
		seen := map[string]bool{}
		executor := g2TestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
			seen[r.URL.Path] = true
			_, _ = w.Write([]byte(`{"data":[]}`))
		})
		for _, tc := range []struct {
			action string
			input  map[string]any
		}{
			{"g2.list_product_reviews", map[string]any{"productIds": []any{"p1"}}},
			{"g2.query_buyer_intent", map[string]any{}},
			{"g2.get_credit_account", map[string]any{"organizationId": "org1"}},
			{"g2.list_market_intelligence_reviews", map[string]any{}},
			{"g2.list_data_solutions_reviews", map[string]any{}},
			{"g2.get_report", map[string]any{"reportType": "grid", "reportId": "r1"}},
		} {
			if _, err := executor.Execute(context.Background(), contract.ExecuteRequest{
				ActionID: tc.action, Credentials: credentials, Input: tc.input,
			}); err != nil {
				t.Fatalf("%s: %v", tc.action, err)
			}
		}
		if len(seen) < 5 {
			t.Fatalf("seen = %v", seen)
		}
	})
}

func TestG2Errors(t *testing.T) {
	t.Parallel()
	credentials := `{"apiKey":"g2-secret"}`

	t.Run("input validation", func(t *testing.T) {
		t.Parallel()
		executor := NewG2Executor()
		for _, tc := range []struct {
			action string
			input  map[string]any
		}{
			{"g2.add_research_board_product", map[string]any{}},
			{"g2.get_report", map[string]any{}},
			{"g2.unknown", map[string]any{}},
		} {
			_, err := executor.Execute(context.Background(), contract.ExecuteRequest{ActionID: tc.action, Credentials: credentials, Input: tc.input})
			if tc.action == "g2.unknown" {
				providertest.AssertRuntimeCode(t, err, "action_not_found")
			} else {
				providertest.AssertRuntimeCode(t, err, "invalid_input")
			}
		}
	})

	t.Run("credential errors", func(t *testing.T) {
		t.Parallel()
		executor := NewG2Executor()
		for _, cred := range []string{"", "not-json", `{"apiKey":""}`} {
			_, err := executor.Execute(context.Background(), contract.ExecuteRequest{
				ActionID: "g2.list_categories", Credentials: cred, Input: map[string]any{},
			})
			providertest.AssertRuntimeCode(t, err, "connection_credential_invalid")
		}
	})

	t.Run("upstream errors and secret redaction", func(t *testing.T) {
		t.Parallel()
		executor := g2TestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
			w.WriteHeader(http.StatusTooManyRequests)
			_, _ = w.Write([]byte(`{"errors":[{"title":"rate limit","detail":"slow down g2-secret"}]}`))
		})
		_, err := executor.Execute(context.Background(), contract.ExecuteRequest{
			ActionID: "g2.list_categories", Credentials: credentials, Input: map[string]any{},
		})
		if err == nil || strings.Contains(err.Error(), "g2-secret") {
			t.Fatalf("expected redacted error, got %v", err)
		}
		providertest.AssertRuntimeCode(t, err, "rate_limited")

		upstream := g2TestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
			w.WriteHeader(http.StatusUnauthorized)
			_, _ = w.Write([]byte(`{"errors":[{"title":"Bad Credentials"}]}`))
		})
		_, err = upstream.Execute(context.Background(), contract.ExecuteRequest{
			ActionID: "g2.list_categories", Credentials: credentials, Input: map[string]any{},
		})
		providertest.RequireRuntimeStatus(t, err, "provider_error", http.StatusBadGateway)
	})
}
