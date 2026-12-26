package marketing

import (
	"context"
	"net/http"
	"strings"
	"testing"

	"app/services/contract"
	"app/services/providers/providertest"
)

const ritekitTestCredentials = `{"apiKey":"ritekit-secret"}`

func newRitekitTestExecutor(t *testing.T, handler http.HandlerFunc) *ritekitExecutor {
	t.Helper()
	server := providertest.NewProviderTestServer(t, handler)
	executor := NewRitekitExecutor()
	executor.baseURL = server.URL
	return executor
}

func TestRitekitActions(t *testing.T) {
	t.Parallel()

	cases := []struct {
		action    string
		input     map[string]any
		wantPath  string
		wantQuery map[string]string
		response  string
		check     func(t *testing.T, out any)
	}{
		{
			action: "ritekit.auto_hashtag", input: map[string]any{"post": "hello", "maxHashtags": 3},
			wantPath:  "/v1/stats/auto-hashtag",
			wantQuery: map[string]string{"client_id": "ritekit-secret", "post": "hello", "maxHashtags": "3"},
			response:  `{"code":200,"message":"ok","post":"hello #sun"}`,
			check: func(t *testing.T, out any) {
				result := out.(map[string]any)
				if result["post"] != "hello #sun" || result["code"] != 200 {
					t.Fatalf("unexpected result: %v", result)
				}
			},
		},
		{
			action: "ritekit.get_hashtag_stats", input: map[string]any{"tags": []any{"sun", "sea"}},
			wantPath:  "/v1/stats/multiple-hashtags",
			wantQuery: map[string]string{"tags": "sun,sea"},
			response:  `{"code":200,"hashtags":["sun","sea"],"stats":[{"tag":"sun","tweets":12}]}`,
			check: func(t *testing.T, out any) {
				stats := out.(map[string]any)["stats"].([]map[string]any)
				if len(stats) != 1 || stats[0]["tag"] != "sun" || stats[0]["tweets"] != float64(12) {
					t.Fatalf("unexpected stats: %#v", stats)
				}
			},
		},
		{
			action: "ritekit.list_trending_hashtags", input: map[string]any{"green": true, "latin": false},
			wantPath:  "/v1/search/trending",
			wantQuery: map[string]string{"green": "1", "latin": "0"},
			response:  `{"code":200,"tags":[{"tag":"sun","tweets":5}]}`,
			check: func(t *testing.T, out any) {
				tags := out.(map[string]any)["hashtags"].([]map[string]any)
				if len(tags) != 1 || tags[0]["tag"] != "sun" {
					t.Fatalf("unexpected trending: %#v", tags)
				}
			},
		},
		{
			action: "ritekit.suggest_hashtags_for_text", input: map[string]any{"text": "a sunny day"},
			wantPath:  "/v1/stats/hashtag-suggestions",
			wantQuery: map[string]string{"text": "a sunny day"},
			response:  `{"code":200,"data":[{"hashtag":"sunny"}]}`,
			check: func(t *testing.T, out any) {
				tags := out.(map[string]any)["hashtags"].([]map[string]any)
				if len(tags) != 1 || tags[0]["hashtag"] != "sunny" {
					t.Fatalf("unexpected suggestions: %#v", tags)
				}
			},
		},
	}

	for _, tc := range cases {
		t.Run(tc.action, func(t *testing.T) {
			t.Parallel()
			executor := newRitekitTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
				if r.Method != http.MethodGet || r.URL.Path != tc.wantPath {
					t.Errorf("request = %s %s, want GET %s", r.Method, r.URL.Path, tc.wantPath)
				}
				for key, want := range tc.wantQuery {
					if got := r.URL.Query().Get(key); got != want {
						t.Errorf("query[%s] = %q, want %q", key, got, want)
					}
				}
				_, _ = w.Write([]byte(tc.response))
			})
			out, err := executor.Execute(context.Background(), contract.ExecuteRequest{
				ActionID: tc.action, Credentials: ritekitTestCredentials, Input: tc.input,
			})
			if err != nil {
				t.Fatalf("Execute: %v", err)
			}
			tc.check(t, out)
		})
	}
}

func TestRitekitValidationAndErrors(t *testing.T) {
	t.Parallel()

	executor := newRitekitTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusTooManyRequests)
		_, _ = w.Write([]byte(`{"message":"ritekit-secret rate limited"}`))
	})
	_, err := executor.Execute(context.Background(), contract.ExecuteRequest{ActionID: "ritekit.auto_hashtag", Credentials: `bad`})
	providertest.AssertRuntimeCode(t, err, contract.ErrCredentialInvalid.Code)

	_, err = executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID: "ritekit.auto_hashtag", Credentials: ritekitTestCredentials,
	})
	providertest.AssertRuntimeCode(t, err, contract.ErrInvalidInput.Code)

	_, err = executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID: "ritekit.auto_hashtag", Credentials: ritekitTestCredentials, Input: map[string]any{"post": "hi"},
	})
	providertest.RequireRuntimeStatus(t, err, "rate_limited", http.StatusTooManyRequests)
	if !strings.Contains(err.Error(), "[REDACTED]") || strings.Contains(err.Error(), "ritekit-secret") {
		t.Fatalf("secret leaked: %v", err)
	}

	_, err = executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID: "ritekit.unknown", Credentials: ritekitTestCredentials,
	})
	providertest.AssertRuntimeCode(t, err, contract.ErrActionNotFound.Code)

	failed := newRitekitTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		_, _ = w.Write([]byte(`{"result":false,"code":401,"message":"bad client_id ritekit-secret"}`))
	})
	_, err = failed.Execute(context.Background(), contract.ExecuteRequest{
		ActionID: "ritekit.auto_hashtag", Credentials: ritekitTestCredentials, Input: map[string]any{"post": "hi"},
	})
	providertest.AssertRuntimeCode(t, err, "provider_error")
	if strings.Contains(err.Error(), "ritekit-secret") {
		t.Fatalf("secret leaked: %v", err)
	}
}
