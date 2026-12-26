package devtools

import (
	"context"
	"errors"
	"io"
	"net/http"
	"strings"
	"testing"

	"app/services/contract"
	"app/services/providers/providertest"
)

const humorAPICredentials = `{"apiKey":"humor-secret"}`

func newHumorAPITestExecutor(t *testing.T, handler http.HandlerFunc) *humorAPIExecutor {
	t.Helper()

	server := providertest.NewProviderTestServer(t, handler)
	executor := NewHumorAPIExecutor()
	executor.client, executor.baseURL = server.Client(), server.URL

	return executor
}

func TestHumorAPIActions(t *testing.T) {
	t.Parallel()

	var gotKey string
	var gotPath, gotQuery string
	executor := newHumorAPITestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		gotKey, gotPath, gotQuery = r.Header.Get("x-api-key"), r.URL.Path, r.URL.RawQuery
		_, _ = io.WriteString(w, `{"jokes":[{"id":1}]}`)
	})

	for _, test := range []struct {
		action string
		path   string
		input  map[string]any
		query  string
	}{
		{"humor_api.random_joke", "/jokes/random", map[string]any{"min-rating": float64(3)}, "min-rating=3"},
		{"humor_api.search_jokes", "/jokes/search", map[string]any{"keywords": "cat", "number": float64(2), "offset": float64(1)}, "keywords=cat&number=2&offset=1"},
		{"humor_api.random_meme", "/memes/random", map[string]any{"media-type": "image"}, "media-type=image"},
		{"humor_api.search_memes", "/memes/search", map[string]any{"keywords": "dog"}, "keywords=dog"},
		{"humor_api.search_gifs", "/gif/search", map[string]any{"query": "laugh"}, "query=laugh"},
	} {
		t.Run(test.action, func(t *testing.T) {
			gotPath, gotQuery = "", ""
			out, err := executor.Execute(context.Background(), contract.ExecuteRequest{
				ActionID: test.action, Input: test.input, Credentials: humorAPICredentials,
			})
			if err != nil {
				t.Fatalf("%s: %v", test.action, err)
			}
			if gotKey != "humor-secret" || gotPath != test.path || gotQuery != test.query {
				t.Fatalf("%s request = %s?%s key=%q", test.action, gotPath, gotQuery, gotKey)
			}
			if out.(map[string]any)["jokes"] == nil {
				t.Fatalf("payload = %#v", out)
			}
		})
	}
}

func TestHumorAPIInputValidation(t *testing.T) {
	t.Parallel()

	executor := newHumorAPITestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		t.Errorf("unexpected request %s", r.URL.Path)
	})
	for _, test := range []struct {
		name   string
		action string
		input  map[string]any
	}{
		{"missing query", "humor_api.search_gifs", map[string]any{}},
		{"rating too high", "humor_api.random_joke", map[string]any{"min-rating": float64(11)}},
		{"offset too high", "humor_api.search_jokes", map[string]any{"offset": float64(1001)}},
		{"number out of range", "humor_api.search_memes", map[string]any{"number": float64(-1)}},
	} {
		t.Run(test.name, func(t *testing.T) {
			t.Parallel()
			_, err := executor.Execute(context.Background(), contract.ExecuteRequest{
				ActionID: test.action, Input: test.input, Credentials: humorAPICredentials,
			})
			providertest.RequireRuntimeStatus(t, err, "invalid_input", http.StatusUnprocessableEntity)
		})
	}
}

func TestHumorAPICredentialAndUpstreamErrors(t *testing.T) {
	t.Parallel()

	executor := newHumorAPITestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		t.Errorf("unexpected request %s", r.URL.Path)
	})
	for _, credentials := range []string{"", "not json", `{"apiKey":" "}`} {
		_, err := executor.Execute(context.Background(), contract.ExecuteRequest{
			ActionID: "humor_api.random_joke", Input: map[string]any{}, Credentials: credentials,
		})
		providertest.RequireRuntimeStatus(t, err, "connection_credential_invalid", http.StatusUnprocessableEntity)
	}

	for _, test := range []struct {
		name   string
		status int
		body   string
		code   string
		want   int
	}{
		{"rate limited", http.StatusTooManyRequests, `{"message":"slow humor-secret"}`, "rate_limited", 429},
		{"unauthorized", http.StatusUnauthorized, `{"error":"bad humor-secret"}`, "provider_error", 502},
		{"bad request", http.StatusBadRequest, `{"message":"invalid"}`, "provider_error", 400},
		{"server error", http.StatusInternalServerError, ``, "provider_error", 502},
	} {
		t.Run(test.name, func(t *testing.T) {
			t.Parallel()
			server := newHumorAPITestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
				w.WriteHeader(test.status)
				_, _ = io.WriteString(w, test.body)
			})
			_, err := server.Execute(context.Background(), contract.ExecuteRequest{
				ActionID: "humor_api.random_joke", Input: map[string]any{}, Credentials: humorAPICredentials,
			})
			providertest.RequireRuntimeStatus(t, err, test.code, test.want)
			var runtimeError *contract.RuntimeError
			if errors.As(err, &runtimeError) && strings.Contains(runtimeError.Message, "humor-secret") {
				t.Fatalf("error leaked key: %v", err)
			}
		})
	}
}

func TestHumorAPIUnknownAction(t *testing.T) {
	t.Parallel()

	_, err := NewHumorAPIExecutor().Execute(context.Background(), contract.ExecuteRequest{ActionID: "humor_api.nope"})
	providertest.RequireRuntimeStatus(t, err, "action_not_found", http.StatusNotFound)
}
