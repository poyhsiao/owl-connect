package marketing

import (
	"context"
	"net/http"
	"strings"
	"testing"

	"app/services/contract"
	"app/services/providers/providertest"
)

func ghostTestExecutor(t *testing.T, handler http.HandlerFunc) *ghostExecutor {
	t.Helper()
	server := providertest.NewProviderTestServer(t, handler)
	executor := NewGhostExecutor()
	executor.siteURL = server.URL
	return executor
}

func TestGhostActions(t *testing.T) {
	t.Parallel()
	credentials := `{"apiKey":"ghost-secret"}`

	t.Run("list posts", func(t *testing.T) {
		t.Parallel()
		var gotPath, gotQuery string
		executor := ghostTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
			gotPath, gotQuery = r.URL.Path, r.URL.Query().Get("limit")
			if r.URL.Query().Get("key") != "ghost-secret" {
				t.Errorf("key = %q", r.URL.Query().Get("key"))
			}
			_, _ = w.Write([]byte(`{"posts":[{"id":"p1","title":"Hello"}],"meta":{"pagination":{"page":1}}}`))
		})
		out, err := executor.Execute(context.Background(), contract.ExecuteRequest{
			ActionID: "ghost.list_posts", Credentials: credentials, Input: map[string]any{"limit": float64(5)},
		})
		if err != nil {
			t.Fatalf("list_posts: %v", err)
		}
		if gotPath != "/ghost/api/content/v5.0/posts/" || gotQuery != "5" {
			t.Fatalf("upstream = %s limit=%q", gotPath, gotQuery)
		}
		result := out.(map[string]any)
		posts := result["posts"].([]any)
		if len(posts) != 1 || posts[0].(map[string]any)["title"] != "Hello" {
			t.Fatalf("posts = %#v", posts)
		}
		if result["meta"] == nil {
			t.Fatalf("meta missing: %#v", result)
		}
	})

	t.Run("get post by id or slug", func(t *testing.T) {
		t.Parallel()
		var gotPath string
		executor := ghostTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
			gotPath = r.URL.EscapedPath()
			_, _ = w.Write([]byte(`{"posts":[{"id":"p1","title":"Hello"}]}`))
		})
		out, err := executor.Execute(context.Background(), contract.ExecuteRequest{
			ActionID: "ghost.get_post", Credentials: credentials, Input: map[string]any{"id": "p/1"},
		})
		if err != nil {
			t.Fatalf("get_post: %v", err)
		}
		if gotPath != "/ghost/api/content/v5.0/posts/p%2F1/" {
			t.Fatalf("path = %q", gotPath)
		}
		if out.(map[string]any)["post"].(map[string]any)["id"] != "p1" {
			t.Fatalf("output = %#v", out)
		}
		_, err = executor.Execute(context.Background(), contract.ExecuteRequest{
			ActionID: "ghost.get_post", Credentials: credentials, Input: map[string]any{"slug": "my-post"},
		})
		if err != nil {
			t.Fatalf("get_post by slug: %v", err)
		}
		if gotPath != "/ghost/api/content/v5.0/posts/slug/my-post/" {
			t.Fatalf("path = %q", gotPath)
		}
	})

	t.Run("collections and settings", func(t *testing.T) {
		t.Parallel()
		seen := map[string]bool{}
		executor := ghostTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
			path := r.URL.Path
			seen[path] = true
			switch {
			case strings.HasSuffix(path, "/settings/"):
				_, _ = w.Write([]byte(`{"settings":{"title":"My Ghost"}}`))
			default:
				_, _ = w.Write([]byte(`{}`))
			}
		})
		for action, wantSuffix := range map[string]string{
			"ghost.list_pages":    "/pages/",
			"ghost.list_tags":     "/tags/",
			"ghost.list_authors":  "/authors/",
			"ghost.get_page":      "/pages/p1/",
			"ghost.get_tag":       "/tags/t1/",
			"ghost.get_author":    "/authors/a1/",
			"ghost.read_settings": "/settings/",
		} {
			input := map[string]any{}
			switch action {
			case "ghost.get_page":
				input["id"] = "p1"
			case "ghost.get_tag":
				input["id"] = "t1"
			case "ghost.get_author":
				input["id"] = "a1"
			}
			_, err := executor.Execute(context.Background(), contract.ExecuteRequest{
				ActionID: action, Credentials: credentials, Input: input,
			})
			if err != nil {
				t.Fatalf("%s: %v", action, err)
			}
			if !seen["/ghost/api/content/v5.0"+wantSuffix] {
				t.Fatalf("%s did not call %s", action, wantSuffix)
			}
		}
	})
}

func TestGhostErrors(t *testing.T) {
	t.Parallel()
	credentials := `{"apiKey":"ghost-secret"}`

	t.Run("input validation", func(t *testing.T) {
		t.Parallel()
		executor := NewGhostExecutor()
		for _, tc := range []struct {
			action string
			input  map[string]any
		}{
			{"ghost.get_post", map[string]any{}},
			{"ghost.get_page", map[string]any{}},
			{"ghost.list_posts", map[string]any{"limit": "five"}},
			{"ghost.unknown", map[string]any{}},
		} {
			_, err := executor.Execute(context.Background(), contract.ExecuteRequest{ActionID: tc.action, Credentials: credentials, Input: tc.input})
			if tc.action == "ghost.unknown" {
				providertest.AssertRuntimeCode(t, err, "action_not_found")
			} else {
				providertest.AssertRuntimeCode(t, err, "invalid_input")
			}
		}
	})

	t.Run("credential errors", func(t *testing.T) {
		t.Parallel()
		executor := NewGhostExecutor()
		for _, cred := range []string{"", "not-json", `{"apiKey":""}`} {
			_, err := executor.Execute(context.Background(), contract.ExecuteRequest{
				ActionID: "ghost.read_settings", Credentials: cred, Input: map[string]any{},
			})
			providertest.AssertRuntimeCode(t, err, "connection_credential_invalid")
		}
	})

	t.Run("upstream errors and secret redaction", func(t *testing.T) {
		t.Parallel()
		executor := ghostTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
			w.WriteHeader(http.StatusUnauthorized)
			_, _ = w.Write([]byte(`{"errors":[{"message":"bad key ghost-secret"}]}`))
		})
		_, err := executor.Execute(context.Background(), contract.ExecuteRequest{
			ActionID: "ghost.read_settings", Credentials: credentials, Input: map[string]any{},
		})
		if err == nil || strings.Contains(err.Error(), "ghost-secret") {
			t.Fatalf("expected redacted error, got %v", err)
		}
		providertest.RequireRuntimeStatus(t, err, "provider_error", http.StatusBadGateway)

		server := providertest.NewProviderTestServer(t, func(w http.ResponseWriter, r *http.Request) {
			w.WriteHeader(http.StatusInternalServerError)
			_, _ = w.Write([]byte(`{"errors":[{"message":"upstream down"}]}`))
		})
		rateLimited := NewGhostExecutor()
		rateLimited.siteURL = server.URL
		_, err = rateLimited.Execute(context.Background(), contract.ExecuteRequest{
			ActionID: "ghost.read_settings", Credentials: credentials, Input: map[string]any{},
		})
		providertest.RequireRuntimeStatus(t, err, "provider_error", http.StatusBadGateway)
	})
}
