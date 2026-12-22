package social

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"testing"

	"app/services/contract"
	"app/services/providers/providertest"
)

const postizTestCredentials = `{"apiKey":"secret"}`

func newPostizTestExecutor(t *testing.T, handler http.HandlerFunc) *PostizExecutor {
	t.Helper()

	server := providertest.NewProviderTestServer(t, handler)
	return &PostizExecutor{Client: server.Client(), BaseURL: server.URL}
}

func TestPostizActions(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name    string
		action  string
		input   map[string]any
		method  string
		path    string
		query   map[string]string
		body    map[string]any
		payload string
		check   func(*testing.T, any)
	}{
		{
			name:    "list integrations",
			action:  "postiz.list_integrations",
			input:   map[string]any{"group": "g1"},
			method:  http.MethodGet,
			path:    "/integrations",
			query:   map[string]string{"group": "g1"},
			payload: `[{"id":"i1","name":"X"}]`,
			check: func(t *testing.T, out any) {
				if items := out.([]any); len(items) != 1 {
					t.Errorf("integrations = %#v", items)
				}
			},
		},
		{
			name:    "list posts",
			action:  "postiz.list_posts",
			input:   map[string]any{"startDate": "2026-01-01T00:00:00Z", "endDate": "2026-01-02T00:00:00Z", "customer": "c1"},
			method:  http.MethodGet,
			path:    "/posts",
			query:   map[string]string{"startDate": "2026-01-01T00:00:00Z", "endDate": "2026-01-02T00:00:00Z", "customer": "c1"},
			payload: `{"posts":[{"id":"p1"}]}`,
			check: func(t *testing.T, out any) {
				if record := out.(map[string]any); record["posts"] == nil {
					t.Errorf("posts = %#v", record["posts"])
				}
			},
		},
		{
			name:    "upload from url",
			action:  "postiz.upload_from_url",
			input:   map[string]any{"url": "https://example.test/a.png"},
			method:  http.MethodPost,
			path:    "/upload-from-url",
			body:    map[string]any{"url": "https://example.test/a.png"},
			payload: `{"id":"m1","path":"https://cdn.test/a.png"}`,
			check: func(t *testing.T, out any) {
				if record := out.(map[string]any); record["id"] != "m1" {
					t.Errorf("output = %#v", record)
				}
			},
		},
		{
			name:    "create post",
			action:  "postiz.create_post",
			input:   map[string]any{"type": "draft", "posts": []any{map[string]any{"integration": map[string]any{"id": "i1"}}}},
			method:  http.MethodPost,
			path:    "/posts",
			payload: `[{"postId":"p1","integration":"i1"}]`,
			check: func(t *testing.T, out any) {
				if items := out.([]any); len(items) != 1 {
					t.Errorf("created = %#v", items)
				}
			},
		},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			t.Parallel()

			var body map[string]any
			executor := newPostizTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
				if r.Method != test.method || r.URL.Path != test.path {
					t.Errorf("request = %s %s", r.Method, r.URL.Path)
				}
				if got := r.Header.Get("Authorization"); got != "secret" {
					t.Errorf("Authorization = %q", got)
				}
				for name, want := range test.query {
					if got := r.URL.Query().Get(name); got != want {
						t.Errorf("query %s = %q, want %q", name, got, want)
					}
				}
				if r.Body != nil {
					raw, _ := io.ReadAll(r.Body)
					_ = json.Unmarshal(raw, &body)
				}
				_, _ = w.Write([]byte(test.payload))
			})

			out, err := executor.Execute(context.Background(), contract.ExecuteRequest{
				ActionID:    test.action,
				Credentials: postizTestCredentials,
				Input:       test.input,
			})
			if err != nil {
				t.Fatalf("%s: %v", test.action, err)
			}
			if test.body != nil {
				for key, want := range test.body {
					if body[key] != want {
						t.Errorf("body %s = %#v, want %#v", key, body[key], want)
					}
				}
			}
			test.check(t, out)
		})
	}
}

func TestPostizErrors(t *testing.T) {
	t.Parallel()

	tests := []struct {
		status     int
		payload    string
		wantCode   string
		wantStatus int
	}{
		{http.StatusTooManyRequests, `{"message":"slow down"}`, "rate_limited", http.StatusTooManyRequests},
		{http.StatusUnauthorized, `{"message":"bad key"}`, "provider_error", http.StatusBadGateway},
		{http.StatusBadRequest, `{"error":"bad"}`, "provider_error", http.StatusBadRequest},
		{http.StatusInternalServerError, ``, "provider_error", http.StatusBadGateway},
		{http.StatusOK, `not json`, "provider_error", http.StatusBadGateway},
		{http.StatusOK, `{}`, "provider_error", http.StatusBadGateway},
	}
	for _, test := range tests {
		t.Run(http.StatusText(test.status), func(t *testing.T) {
			t.Parallel()

			executor := newPostizTestExecutor(t, func(w http.ResponseWriter, _ *http.Request) {
				w.WriteHeader(test.status)
				_, _ = w.Write([]byte(test.payload))
			})
			_, err := executor.Execute(context.Background(), contract.ExecuteRequest{
				ActionID:    "postiz.list_integrations",
				Credentials: postizTestCredentials,
			})
			providertest.RequireRuntimeStatus(t, err, test.wantCode, test.wantStatus)
		})
	}
}

func TestPostizCredentialErrors(t *testing.T) {
	t.Parallel()

	executor := newPostizTestExecutor(t, func(http.ResponseWriter, *http.Request) {
		t.Error("credential failures must not reach the upstream")
	})

	for _, credentials := range []string{"", "not json", `{"apiKey":""}`} {
		_, err := executor.Execute(context.Background(), contract.ExecuteRequest{
			ActionID:    "postiz.list_integrations",
			Credentials: credentials,
		})
		providertest.RequireRuntimeStatus(t, err, "connection_credential_invalid", http.StatusUnprocessableEntity)
	}
}

func TestPostizUnknownAction(t *testing.T) {
	t.Parallel()

	executor := newPostizTestExecutor(t, func(http.ResponseWriter, *http.Request) {
		t.Error("unknown actions must not reach the upstream")
	})
	_, err := executor.Execute(context.Background(), contract.ExecuteRequest{ActionID: "postiz.other"})
	providertest.AssertRuntimeCode(t, err, "action_not_found")
}
