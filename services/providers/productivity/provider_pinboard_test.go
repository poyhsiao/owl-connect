package productivity

import (
	"context"
	"net/http"
	"strings"
	"testing"

	"app/services/contract"
	"app/services/providers/providertest"
)

const pinboardTestCredentials = `{"apiKey":"alice:pinboard-secret"}`

func newPinboardTestExecutor(t *testing.T, handler http.HandlerFunc) *pinboardExecutor {
	t.Helper()
	server := providertest.NewProviderTestServer(t, handler)
	executor := NewPinboardExecutor()
	executor.client, executor.baseURL = server.Client(), server.URL
	return executor
}

func TestPinboardActions(t *testing.T) {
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
			action: "pinboard.get_last_update", wantPath: "/posts/update",
			response: `{"update_time":"2026-01-01T00:00:00Z"}`,
			check: func(t *testing.T, out any) {
				if out.(map[string]any)["updateTime"] != "2026-01-01T00:00:00Z" {
					t.Fatalf("out = %v", out)
				}
			},
		},
		{
			action: "pinboard.list_recent_bookmarks", input: map[string]any{"count": 2},
			wantPath: "/posts/recent", wantQuery: map[string]string{"count": "2"},
			response: `[{"href":"https://example.com","description":"Example","tags":"go code"}]`,
			check: func(t *testing.T, out any) {
				bookmarks := out.(map[string]any)["bookmarks"].([]any)
				if len(bookmarks) != 1 || bookmarks[0].(map[string]any)["title"] != "Example" {
					t.Fatalf("bookmarks = %v", bookmarks)
				}
			},
		},
		{
			action: "pinboard.get_bookmarks", input: map[string]any{"tags": []any{"go"}},
			wantPath: "/posts/get", wantQuery: map[string]string{"tag": "go"},
			response: `{"posts":[{"href":"https://example.com","description":"Example"}]}`,
		},
		{
			action: "pinboard.add_bookmark", input: map[string]any{"url": "https://example.com", "title": "Example", "toRead": true},
			wantPath: "/posts/add", wantQuery: map[string]string{"url": "https://example.com", "description": "Example", "toread": "yes"},
			response: `{"result_code":"done"}`,
			check: func(t *testing.T, out any) {
				if out.(map[string]any)["resultCode"] != "done" {
					t.Fatalf("out = %v", out)
				}
			},
		},
		{
			action: "pinboard.delete_bookmark", input: map[string]any{"url": "https://example.com"},
			wantPath: "/posts/delete", wantQuery: map[string]string{"url": "https://example.com"},
			response: `{"result_code":"done"}`,
		},
		{
			action: "pinboard.list_tags", wantPath: "/tags/get",
			response: `{"go":3,"rust":1}`,
			check: func(t *testing.T, out any) {
				tags := out.(map[string]any)["tags"].([]any)
				if len(tags) != 2 {
					t.Fatalf("tags = %v", tags)
				}
			},
		},
	}
	for _, tc := range cases {
		t.Run(tc.action, func(t *testing.T) {
			t.Parallel()
			executor := newPinboardTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
				if r.URL.Path != tc.wantPath || r.URL.Query().Get("auth_token") != "pinboard-secret" || r.URL.Query().Get("format") != "json" {
					t.Errorf("request = %s %s auth_token=%q", r.Method, r.URL.Path, r.URL.Query().Get("auth_token"))
				}
				for key, want := range tc.wantQuery {
					if got := r.URL.Query().Get(key); got != want {
						t.Errorf("query %s = %q, want %q", key, got, want)
					}
				}
				_, _ = w.Write([]byte(tc.response))
			})
			out, err := executor.Execute(context.Background(), contract.ExecuteRequest{
				ActionID: tc.action, Credentials: pinboardTestCredentials, Input: tc.input,
			})
			if err != nil {
				t.Fatalf("Execute: %v", err)
			}
			if tc.check != nil {
				tc.check(t, out)
			}
		})
	}
}

func TestPinboardErrors(t *testing.T) {
	t.Parallel()
	executor := newPinboardTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusForbidden)
		_, _ = w.Write([]byte(`{"error":"invalid pinboard-secret token"}`))
	})
	_, err := executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID: "pinboard.get_last_update", Credentials: pinboardTestCredentials,
	})
	providertest.RequireRuntimeStatus(t, err, "provider_error", http.StatusBadGateway)
	if !strings.Contains(err.Error(), "[REDACTED]") || strings.Contains(err.Error(), "pinboard-secret") {
		t.Fatalf("secret leaked: %v", err)
	}
	_, err = executor.Execute(context.Background(), contract.ExecuteRequest{ActionID: "pinboard.get_last_update"})
	providertest.AssertRuntimeCode(t, err, contract.ErrCredentialInvalid.Code)
	_, err = executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID: "pinboard.add_bookmark", Credentials: pinboardTestCredentials,
	})
	providertest.AssertRuntimeCode(t, err, contract.ErrInvalidInput.Code)
	_, err = executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID: "pinboard.unknown", Credentials: pinboardTestCredentials,
	})
	providertest.AssertRuntimeCode(t, err, contract.ErrActionNotFound.Code)
}
