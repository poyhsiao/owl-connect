package knowledge

import (
	"context"
	"net/http"
	"strings"
	"testing"

	"app/services/contract"
	"app/services/providers/providertest"
)

const tmdbTestCredentials = `{"apiKey":"tmdb-secret"}`

func newTmdbTestExecutor(t *testing.T, handler http.HandlerFunc) *tmdbExecutor {
	t.Helper()
	server := providertest.NewProviderTestServer(t, handler)
	executor := NewTmdbExecutor()
	executor.client, executor.baseURL = server.Client(), server.URL
	return executor
}

func TestTmdbActions(t *testing.T) {
	t.Parallel()

	cases := []struct {
		action    string
		input     map[string]any
		wantPath  string
		wantQuery map[string]string
	}{
		{action: "tmdb.get_configuration", wantPath: "/3/configuration"},
		{action: "tmdb.get_movie", input: map[string]any{"movieId": 550, "language": "en-US"}, wantPath: "/3/movie/550", wantQuery: map[string]string{"language": "en-US"}},
		{action: "tmdb.get_tv", input: map[string]any{"tvId": 1396}, wantPath: "/3/tv/1396"},
		{action: "tmdb.get_person", input: map[string]any{"personId": 287}, wantPath: "/3/person/287"},
		{action: "tmdb.list_trending", wantPath: "/3/trending/all/day"},
		{action: "tmdb.list_trending", input: map[string]any{"mediaType": "movie", "timeWindow": "week"}, wantPath: "/3/trending/movie/week"},
		{
			action:    "tmdb.search_movie",
			input:     map[string]any{"query": "Fight Club", "includeAdult": true, "primaryReleaseYear": 1999, "page": 2},
			wantPath:  "/3/search/movie",
			wantQuery: map[string]string{"query": "Fight Club", "include_adult": "true", "primary_release_year": "1999", "page": "2"},
		},
		{
			action:    "tmdb.search_tv",
			input:     map[string]any{"query": "Breaking Bad", "firstAirDateYear": 2008},
			wantPath:  "/3/search/tv",
			wantQuery: map[string]string{"query": "Breaking Bad", "first_air_date_year": "2008"},
		},
	}

	for _, tc := range cases {
		t.Run(tc.action+"_"+tc.wantPath, func(t *testing.T) {
			t.Parallel()
			executor := newTmdbTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
				if r.Method != http.MethodGet || r.URL.Path != tc.wantPath {
					t.Errorf("request = %s %s, want GET %s", r.Method, r.URL.Path, tc.wantPath)
				}
				if got := r.Header.Get("Authorization"); got != "Bearer tmdb-secret" {
					t.Errorf("authorization = %q", got)
				}
				for key, want := range tc.wantQuery {
					if got := r.URL.Query().Get(key); got != want {
						t.Errorf("query %s = %q, want %q", key, got, want)
					}
				}
				_, _ = w.Write([]byte(`{"results":[]}`))
			})
			out, err := executor.Execute(context.Background(), contract.ExecuteRequest{
				ActionID: tc.action, Credentials: tmdbTestCredentials, Input: tc.input,
			})
			if err != nil {
				t.Fatalf("Execute: %v", err)
			}
			if _, ok := out.(map[string]any); !ok {
				t.Fatalf("output = %T, want object", out)
			}
		})
	}
}

func TestTmdbValidationAndErrors(t *testing.T) {
	t.Parallel()

	executor := newTmdbTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusUnauthorized)
		_, _ = w.Write([]byte(`{"status_message":"tmdb-secret is invalid"}`))
	})

	_, err := executor.Execute(context.Background(), contract.ExecuteRequest{ActionID: "tmdb.get_configuration", Credentials: "bad"})
	providertest.AssertRuntimeCode(t, err, contract.ErrCredentialInvalid.Code)

	_, err = executor.Execute(context.Background(), contract.ExecuteRequest{ActionID: "tmdb.get_movie", Credentials: tmdbTestCredentials, Input: map[string]any{"movieId": 0}})
	providertest.AssertRuntimeCode(t, err, contract.ErrInvalidInput.Code)

	_, err = executor.Execute(context.Background(), contract.ExecuteRequest{ActionID: "tmdb.search_movie", Credentials: tmdbTestCredentials})
	providertest.AssertRuntimeCode(t, err, contract.ErrInvalidInput.Code)

	_, err = executor.Execute(context.Background(), contract.ExecuteRequest{ActionID: "tmdb.list_trending", Credentials: tmdbTestCredentials, Input: map[string]any{"mediaType": "invalid"}})
	providertest.AssertRuntimeCode(t, err, contract.ErrInvalidInput.Code)

	_, err = executor.Execute(context.Background(), contract.ExecuteRequest{ActionID: "tmdb.get_configuration", Credentials: tmdbTestCredentials})
	providertest.AssertRuntimeCode(t, err, contract.ErrInvalidInput.Code)
	if !strings.Contains(err.Error(), "[REDACTED]") || strings.Contains(err.Error(), "tmdb-secret") {
		t.Fatalf("secret leaked: %v", err)
	}

	_, err = executor.Execute(context.Background(), contract.ExecuteRequest{ActionID: "tmdb.unknown", Credentials: tmdbTestCredentials})
	providertest.AssertRuntimeCode(t, err, contract.ErrActionNotFound.Code)
}
