package social

import (
	"context"
	"net/http"
	"strings"
	"testing"

	"app/services/contract"
	"app/services/providers/providertest"
)

func giphyTestExecutor(t *testing.T, handler http.HandlerFunc) *giphyExecutor {
	t.Helper()
	server := providertest.NewProviderTestServer(t, handler)
	executor := NewGiphyExecutor()
	executor.baseURL = server.URL + "/v1"
	return executor
}

func TestGiphyActions(t *testing.T) {
	t.Parallel()
	credentials := `{"apiKey":"giphy-secret"}`

	t.Run("search gifs", func(t *testing.T) {
		t.Parallel()
		var gotPath, gotQuery, gotKey string
		executor := giphyTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
			gotPath, gotQuery, gotKey = r.URL.Path, r.URL.RawQuery, r.URL.Query().Get("api_key")
			_, _ = w.Write([]byte(`{"data":[{"id":"gif1"}],"pagination":{"total_count":1,"count":1,"offset":0}}`))
		})
		out, err := executor.Execute(context.Background(), contract.ExecuteRequest{
			ActionID: "giphy.search_gifs", Credentials: credentials,
			Input: map[string]any{"query": "cat", "limit": float64(5)},
		})
		if err != nil {
			t.Fatalf("search_gifs: %v", err)
		}
		if gotPath != "/v1/gifs/search" || gotKey != "giphy-secret" || !strings.Contains(gotQuery, "q=cat") {
			t.Fatalf("upstream = %s ?%s key=%q", gotPath, gotQuery, gotKey)
		}
		result := out.(map[string]any)
		if len(result["gifs"].([]any)) != 1 || result["pagination"].(map[string]any)["total_count"] != float64(1) {
			t.Fatalf("result = %#v", result)
		}
	})

	t.Run("single and list actions", func(t *testing.T) {
		t.Parallel()
		seen := map[string]bool{}
		executor := giphyTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
			seen[r.URL.EscapedPath()] = true
			switch r.URL.Path {
			case "/v1/randomid":
				_, _ = w.Write([]byte(`{"data":{"random_id":"r1"}}`))
			case "/v1/gifs/random", "/v1/gifs/translate", "/v1/gifs/abc", "/v1/gifs/a/b",
				"/v1/stickers/translate", "/v1/stickers/random":
				_, _ = w.Write([]byte(`{"data":{"id":"gif1"}}`))
			case "/v1/gifs":
				_, _ = w.Write([]byte(`{"data":[{"id":"gif1"}]}`))
			case "/v1/trending/searches":
				_, _ = w.Write([]byte(`{"data":["cat","dog"]}`))
			default:
				_, _ = w.Write([]byte(`{"data":[{"name":"tag1"}]}`))
			}
		})
		for _, tc := range []struct {
			action, path string
			input        map[string]any
		}{
			{"giphy.get_gif", "/v1/gifs/a%2Fb", map[string]any{"gifId": "a/b"}},
			{"giphy.get_random_gif", "/v1/gifs/random", map[string]any{}},
			{"giphy.translate_gif", "/v1/gifs/translate", map[string]any{"query": "hello"}},
			{"giphy.list_gifs_by_ids", "/v1/gifs", map[string]any{"gifIds": []any{"gif1", "gif2"}}},
			{"giphy.list_trending_gifs", "/v1/gifs/trending", map[string]any{}},
			{"giphy.list_trending_stickers", "/v1/stickers/trending", map[string]any{}},
			{"giphy.search_stickers", "/v1/stickers/search", map[string]any{"query": "cat"}},
			{"giphy.translate_sticker", "/v1/stickers/translate", map[string]any{"query": "cat"}},
			{"giphy.get_random_sticker", "/v1/stickers/random", map[string]any{}},
			{"giphy.search_tags", "/v1/gifs/search/tags", map[string]any{"query": "cat"}},
			{"giphy.list_trending_tags", "/v1/trending/searches", map[string]any{}},
			{"giphy.list_related_tags", "/v1/tags/related/cat", map[string]any{"term": "cat"}},
			{"giphy.list_categories", "/v1/gifs/categories", map[string]any{}},
			{"giphy.get_random_id", "/v1/randomid", map[string]any{}},
		} {
			_, err := executor.Execute(context.Background(), contract.ExecuteRequest{
				ActionID: tc.action, Credentials: credentials, Input: tc.input,
			})
			if err != nil {
				t.Fatalf("%s: %v", tc.action, err)
			}
			if tc.action == "giphy.get_gif" && !seen["/v1/gifs/a%2Fb"] {
				t.Fatalf("get_gif did not escape path: %v", seen)
			}
		}
	})
}

func TestGiphyErrors(t *testing.T) {
	t.Parallel()
	credentials := `{"apiKey":"giphy-secret"}`

	t.Run("input validation", func(t *testing.T) {
		t.Parallel()
		executor := NewGiphyExecutor()
		for _, tc := range []struct {
			action string
			input  map[string]any
		}{
			{"giphy.get_gif", map[string]any{}},
			{"giphy.list_gifs_by_ids", map[string]any{"gifIds": "not-array"}},
			{"giphy.search_gifs", map[string]any{"limit": "many"}},
			{"giphy.unknown", map[string]any{}},
		} {
			_, err := executor.Execute(context.Background(), contract.ExecuteRequest{ActionID: tc.action, Credentials: credentials, Input: tc.input})
			if tc.action == "giphy.unknown" {
				providertest.AssertRuntimeCode(t, err, "action_not_found")
			} else {
				providertest.AssertRuntimeCode(t, err, "invalid_input")
			}
		}
	})

	t.Run("credential errors", func(t *testing.T) {
		t.Parallel()
		executor := NewGiphyExecutor()
		for _, cred := range []string{"", "not-json", `{"apiKey":""}`} {
			_, err := executor.Execute(context.Background(), contract.ExecuteRequest{
				ActionID: "giphy.list_trending_gifs", Credentials: cred, Input: map[string]any{},
			})
			providertest.AssertRuntimeCode(t, err, "connection_credential_invalid")
		}
	})

	t.Run("upstream errors and secret redaction", func(t *testing.T) {
		t.Parallel()
		executor := giphyTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
			w.WriteHeader(http.StatusTooManyRequests)
			_, _ = w.Write([]byte(`{"meta":{"msg":"slow down giphy-secret"}}`))
		})
		_, err := executor.Execute(context.Background(), contract.ExecuteRequest{
			ActionID: "giphy.list_trending_gifs", Credentials: credentials, Input: map[string]any{},
		})
		if err == nil || strings.Contains(err.Error(), "giphy-secret") {
			t.Fatalf("expected redacted error, got %v", err)
		}
		providertest.AssertRuntimeCode(t, err, "rate_limited")

		upstream := giphyTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
			w.WriteHeader(http.StatusUnauthorized)
			_, _ = w.Write([]byte(`{"message":"bad key"}`))
		})
		_, err = upstream.Execute(context.Background(), contract.ExecuteRequest{
			ActionID: "giphy.list_trending_gifs", Credentials: credentials, Input: map[string]any{},
		})
		providertest.RequireRuntimeStatus(t, err, "provider_error", http.StatusBadGateway)
	})
}
