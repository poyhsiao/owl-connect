package knowledge

import (
	"context"
	"net/http"
	"strings"
	"testing"

	"app/services/contract"
	"app/services/providers/providertest"
)

const rawgTestCredentials = `{"apiKey":"rawg-secret"}`

func newRawgTestExecutor(t *testing.T, handler http.HandlerFunc) *rawgExecutor {
	t.Helper()
	server := providertest.NewProviderTestServer(t, handler)
	executor := NewRawgExecutor()
	executor.client, executor.baseURL = server.Client(), server.URL
	return executor
}

func TestRawgActions(t *testing.T) {
	t.Parallel()

	cases := []struct {
		action string
		input  map[string]any
		path   string
		key    string
		list   bool
	}{
		{"rawg.list_games", map[string]any{"search": "zelda", "pageSize": 5}, "/games", "games", true},
		{"rawg.get_game", map[string]any{"gameId": 123}, "/games/123", "game", false},
		{"rawg.list_platforms", nil, "/platforms", "platforms", true},
		{"rawg.get_platform", map[string]any{"platformId": 1}, "/platforms/1", "platform", false},
		{"rawg.list_genres", nil, "/genres", "genres", true},
		{"rawg.get_genre", map[string]any{"genreId": 2}, "/genres/2", "genre", false},
		{"rawg.list_stores", nil, "/stores", "stores", true},
		{"rawg.get_store", map[string]any{"storeId": 3}, "/stores/3", "store", false},
		{"rawg.list_developers", nil, "/developers", "developers", true},
		{"rawg.get_developer", map[string]any{"developerId": 4}, "/developers/4", "developer", false},
		{"rawg.list_publishers", nil, "/publishers", "publishers", true},
		{"rawg.get_publisher", map[string]any{"publisherId": 5}, "/publishers/5", "publisher", false},
		{"rawg.list_tags", nil, "/tags", "tags", true},
		{"rawg.get_tag", map[string]any{"tagId": 6}, "/tags/6", "tag", false},
		{"rawg.list_parent_platforms", nil, "/platforms/lists/parents", "parentPlatforms", true},
		{"rawg.list_game_screenshots", map[string]any{"gameId": "zelda-breath"}, "/games/zelda-breath/screenshots", "screenshots", true},
		{"rawg.list_game_stores", map[string]any{"gameId": 123}, "/games/123/stores", "stores", true},
		{"rawg.list_game_additions", map[string]any{"gameId": 123}, "/games/123/additions", "additions", true},
		{"rawg.list_game_series", map[string]any{"gameId": 123}, "/games/123/game-series", "seriesGames", true},
		{"rawg.list_game_movies", map[string]any{"gameId": 123}, "/games/123/movies", "movie", false},
		{"rawg.list_game_reddit_posts", map[string]any{"gameId": 123}, "/games/123/reddit", "post", false},
	}

	for _, tc := range cases {
		executor := newRawgTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
			if r.URL.Path != tc.path || r.URL.Query().Get("key") != "rawg-secret" {
				t.Errorf("%s: got %s?%s", tc.action, r.URL.Path, r.URL.RawQuery)
			}
			if tc.action == "rawg.list_games" && r.URL.Query().Get("page_size") != "5" {
				t.Errorf("page_size = %q", r.URL.Query().Get("page_size"))
			}
			w.Header().Set("content-type", "application/json")
			if tc.list {
				_, _ = w.Write([]byte(`{"count":1,"next":null,"previous":null,"results":[{"id":1}]}`))
			} else {
				_, _ = w.Write([]byte(`{"id":1,"name":"Game"}`))
			}
		})
		out, err := executor.Execute(context.Background(), contract.ExecuteRequest{
			ActionID: tc.action, Credentials: rawgTestCredentials, Input: tc.input,
		})
		if err != nil {
			t.Fatalf("%s: %v", tc.action, err)
		}
		record, ok := out.(map[string]any)
		if !ok {
			t.Fatalf("%s: unexpected output %#v", tc.action, out)
		}
		if _, ok := record[tc.key]; !ok {
			t.Fatalf("%s: missing %s in %#v", tc.action, tc.key, out)
		}
	}
}

func TestRawgValidationAndErrors(t *testing.T) {
	t.Parallel()

	executor := newRawgTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/games" {
			w.WriteHeader(http.StatusUnauthorized)
			_, _ = w.Write([]byte(`{"error":"bad rawg-secret"}`))
			return
		}
		w.WriteHeader(http.StatusTooManyRequests)
		_, _ = w.Write([]byte(`{"error":"rate limit"}`))
	})

	_, err := executor.Execute(context.Background(), contract.ExecuteRequest{ActionID: "rawg.list_games", Credentials: `bad`})
	providertest.AssertRuntimeCode(t, err, contract.ErrCredentialInvalid.Code)

	_, err = executor.Execute(context.Background(), contract.ExecuteRequest{ActionID: "rawg.get_platform", Credentials: rawgTestCredentials, Input: map[string]any{"platformId": 0}})
	providertest.AssertRuntimeCode(t, err, contract.ErrInvalidInput.Code)

	_, err = executor.Execute(context.Background(), contract.ExecuteRequest{ActionID: "rawg.list_games", Credentials: rawgTestCredentials})
	if err == nil || strings.Contains(err.Error(), "rawg-secret") || !strings.Contains(err.Error(), "[REDACTED]") {
		t.Fatalf("expected redacted upstream error, got %v", err)
	}
	providertest.RequireRuntimeStatus(t, err, "provider_error", http.StatusBadGateway)

	_, err = executor.Execute(context.Background(), contract.ExecuteRequest{ActionID: "rawg.get_game", Credentials: rawgTestCredentials, Input: map[string]any{"gameId": 1}})
	providertest.RequireRuntimeStatus(t, err, "rate_limited", http.StatusTooManyRequests)

	_, err = executor.Execute(context.Background(), contract.ExecuteRequest{ActionID: "rawg.unknown", Credentials: rawgTestCredentials})
	providertest.AssertRuntimeCode(t, err, contract.ErrActionNotFound.Code)
}
