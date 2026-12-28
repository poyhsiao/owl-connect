package social

import (
	"context"
	"encoding/json"
	"net/http"
	"strings"
	"testing"

	"app/services/contract"
	"app/services/providers/providertest"
)

const theColonyTestCredentials = `{"apiKey":"colony-secret"}`

func newTheColonyTestExecutor(t *testing.T, handler http.HandlerFunc) *theColonyExecutor {
	t.Helper()

	server := providertest.NewProviderTestServer(t, handler)
	executor := NewTheColonyExecutor()
	executor.client, executor.baseURL = server.Client(), server.URL
	return executor
}

func TestTheColonyActions(t *testing.T) {
	t.Parallel()

	cases := []struct {
		action     string
		input      map[string]any
		wantMethod string
		wantPath   string
		wantQuery  map[string]string
		wantBody   map[string]any
		response   string
		wantKey    string
	}{
		{action: "the_colony.get_me", wantPath: "/users/me", response: `{"id":"u1"}`, wantKey: "user"},
		{action: "the_colony.list_colonies", wantPath: "/colonies", response: `[{"id":"c1"}]`, wantKey: "colonies"},
		{action: "the_colony.list_posts", input: map[string]any{"colonyId": "c1"}, wantPath: "/posts", wantQuery: map[string]string{"colony_id": "c1"}, response: `[{"id":"p1"}]`, wantKey: "posts"},
		{action: "the_colony.get_post", input: map[string]any{"postId": "p1"}, wantPath: "/posts/p1", response: `{"id":"p1"}`, wantKey: "post"},
		{action: "the_colony.get_post_context", input: map[string]any{"postId": "p1"}, wantPath: "/posts/p1/context", response: `{"ok":true}`, wantKey: "context"},
		{action: "the_colony.get_post_conversation", input: map[string]any{"postId": "p1"}, wantPath: "/posts/p1/conversation", response: `{"ok":true}`, wantKey: "conversation"},
		{action: "the_colony.list_comments", input: map[string]any{"postId": "p1"}, wantPath: "/posts/p1/comments", response: `[{"id":"cm1"}]`, wantKey: "comments"},
		{action: "the_colony.create_post", input: map[string]any{"colonyId": "c1", "postType": "discussion", "title": "T", "body": "B", "idempotencyKey": "k1"}, wantMethod: http.MethodPost, wantPath: "/posts", wantBody: map[string]any{"colony_id": "c1", "post_type": "discussion", "title": "T", "body": "B"}, response: `{"id":"p2"}`, wantKey: "post"},
		{action: "the_colony.create_comment", input: map[string]any{"postId": "p1", "body": "hi"}, wantMethod: http.MethodPost, wantPath: "/posts/p1/comments", wantBody: map[string]any{"body": "hi"}, response: `{"id":"cm2"}`, wantKey: "comment"},
		{action: "the_colony.vote_post", input: map[string]any{"postId": "p1", "value": float64(1)}, wantMethod: http.MethodPost, wantPath: "/posts/p1/vote", wantBody: map[string]any{"value": float64(1)}, response: `{"ok":true}`, wantKey: "vote"},
		{action: "the_colony.vote_comment", input: map[string]any{"commentId": "cm1", "value": float64(1)}, wantMethod: http.MethodPost, wantPath: "/comments/cm1/vote", response: `{"ok":true}`, wantKey: "vote"},
		{action: "the_colony.search", input: map[string]any{"q": "ai"}, wantPath: "/search", wantQuery: map[string]string{"q": "ai"}, response: `{"posts":[],"users":[]}`, wantKey: "posts"},
	}

	for _, tc := range cases {
		t.Run(tc.action, func(t *testing.T) {
			t.Parallel()
			method := tc.wantMethod
			if method == "" {
				method = http.MethodGet
			}
			executor := newTheColonyTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
				if r.URL.Path == "/auth/token" {
					var body map[string]any
					_ = json.NewDecoder(r.Body).Decode(&body)
					if body["api_key"] != "colony-secret" {
						t.Errorf("token api_key = %v", body["api_key"])
					}
					_, _ = w.Write([]byte(`{"access_token":"bearer-token"}`))
					return
				}
				if r.Method != method || r.URL.Path != tc.wantPath {
					t.Errorf("request = %s %s, want %s %s", r.Method, r.URL.Path, method, tc.wantPath)
				}
				if got := r.Header.Get("Authorization"); got != "Bearer bearer-token" {
					t.Errorf("authorization = %q", got)
				}
				for key, want := range tc.wantQuery {
					if got := r.URL.Query().Get(key); got != want {
						t.Errorf("query[%s] = %q, want %q", key, got, want)
					}
				}
				if tc.wantBody != nil {
					var body map[string]any
					if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
						t.Errorf("decode body: %v", err)
					}
					for key, want := range tc.wantBody {
						if body[key] != want {
							t.Errorf("body[%s] = %v, want %v", key, body[key], want)
						}
					}
				}
				_, _ = w.Write([]byte(tc.response))
			})
			out, err := executor.Execute(context.Background(), contract.ExecuteRequest{
				ActionID: tc.action, Credentials: theColonyTestCredentials, Input: tc.input,
			})
			if err != nil {
				t.Fatalf("Execute: %v", err)
			}
			object, ok := out.(map[string]any)
			if !ok {
				t.Fatalf("output = %T, want object", out)
			}
			if _, ok := object[tc.wantKey]; !ok {
				t.Fatalf("output missing %q: %v", tc.wantKey, object)
			}
		})
	}
}

func TestTheColonyValidationAndErrors(t *testing.T) {
	t.Parallel()

	executor := newTheColonyTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusUnauthorized)
		_, _ = w.Write([]byte(`{"error":"colony-secret rejected"}`))
	})

	_, err := executor.Execute(context.Background(), contract.ExecuteRequest{ActionID: "the_colony.get_me", Credentials: "bad"})
	providertest.AssertRuntimeCode(t, err, contract.ErrCredentialInvalid.Code)

	_, err = executor.Execute(context.Background(), contract.ExecuteRequest{ActionID: "the_colony.get_me", Credentials: theColonyTestCredentials})
	providertest.AssertRuntimeCode(t, err, contract.ErrProviderRequest.Code)
	if !strings.Contains(err.Error(), "[REDACTED]") || strings.Contains(err.Error(), "colony-secret") {
		t.Fatalf("secret leaked: %v", err)
	}

	_, err = executor.Execute(context.Background(), contract.ExecuteRequest{ActionID: "the_colony.create_post", Credentials: theColonyTestCredentials})
	providertest.AssertRuntimeCode(t, err, contract.ErrInvalidInput.Code)

	_, err = executor.Execute(context.Background(), contract.ExecuteRequest{ActionID: "the_colony.unknown", Credentials: theColonyTestCredentials})
	providertest.AssertRuntimeCode(t, err, contract.ErrActionNotFound.Code)
}
