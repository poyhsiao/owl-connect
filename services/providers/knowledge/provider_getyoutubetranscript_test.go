package knowledge

import (
	"context"
	"net/http"
	"strings"
	"testing"

	"app/services/contract"
	"app/services/providers/providertest"
)

func getYouTubeTranscriptTestExecutor(t *testing.T, handler http.HandlerFunc) *getYouTubeTranscriptExecutor {
	t.Helper()
	server := providertest.NewProviderTestServer(t, handler)
	executor := NewGetyoutubetranscriptExecutor()
	executor.baseURL = server.URL
	return executor
}

func TestGetyoutubetranscriptActions(t *testing.T) {
	t.Parallel()
	credentials := `{"apiKey":"yt-secret"}`

	t.Run("get credits and transcript", func(t *testing.T) {
		t.Parallel()
		var paths []string
		executor := getYouTubeTranscriptTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
			paths = append(paths, r.URL.Path)
			if r.Header.Get("Authorization") != "Bearer yt-secret" {
				t.Errorf("auth = %q", r.Header.Get("Authorization"))
			}
			switch r.URL.Path {
			case "/credits":
				_, _ = w.Write([]byte(`{"success":true,"data":{"plan":"pro","plan_credits_left":100}}`))
			case "/transcript":
				if r.URL.Query().Get("v") != "dQw4w9WgXcQ" || r.URL.Query().Get("timestamps") != "true" {
					t.Errorf("query = %s", r.URL.RawQuery)
				}
				_, _ = w.Write([]byte(`{"success":true,"data":[{"text":"Hello"}]}`))
			}
		})
		out, err := executor.Execute(context.Background(), contract.ExecuteRequest{
			ActionID: "getyoutubetranscript.get_credits", Credentials: credentials, Input: map[string]any{},
		})
		if err != nil {
			t.Fatalf("get_credits: %v", err)
		}
		if out.(map[string]any)["plan"] != "pro" {
			t.Fatalf("credits = %#v", out)
		}
		out, err = executor.Execute(context.Background(), contract.ExecuteRequest{
			ActionID: "getyoutubetranscript.get_youtube_transcript", Credentials: credentials,
			Input: map[string]any{"video": "dQw4w9WgXcQ", "timestamps": true},
		})
		if err != nil {
			t.Fatalf("get_youtube_transcript: %v", err)
		}
		if len(out.([]any)) != 1 || paths[1] != "/transcript" {
			t.Fatalf("out = %#v paths = %v", out, paths)
		}
	})

	t.Run("search, channel, playlist", func(t *testing.T) {
		t.Parallel()
		seen := map[string]string{}
		executor := getYouTubeTranscriptTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
			seen[r.URL.Path] = r.URL.RawQuery
			_, _ = w.Write([]byte(`{"success":true,"data":[]}`))
		})
		for _, tc := range []struct {
			action, path string
			input        map[string]any
		}{
			{"getyoutubetranscript.search_youtube", "/search", map[string]any{"query": "go", "type": "video"}},
			{"getyoutubetranscript.list_youtube_channel_videos", "/channel/videos", map[string]any{"channel": "UC123"}},
			{"getyoutubetranscript.get_youtube_playlist", "/playlist", map[string]any{"list": "PL123"}},
		} {
			_, err := executor.Execute(context.Background(), contract.ExecuteRequest{
				ActionID: tc.action, Credentials: credentials, Input: tc.input,
			})
			if err != nil {
				t.Fatalf("%s: %v", tc.action, err)
			}
			if seen[tc.path] == "" {
				t.Fatalf("%s did not call %s", tc.action, tc.path)
			}
		}
		if !strings.Contains(seen["/search"], "q=go") {
			t.Fatalf("search query = %s", seen["/search"])
		}
	})
}

func TestGetyoutubetranscriptErrors(t *testing.T) {
	t.Parallel()
	credentials := `{"apiKey":"yt-secret"}`

	t.Run("input validation", func(t *testing.T) {
		t.Parallel()
		executor := NewGetyoutubetranscriptExecutor()
		for _, tc := range []struct {
			action string
			input  map[string]any
		}{
			{"getyoutubetranscript.get_youtube_transcript", map[string]any{}},
			{"getyoutubetranscript.search_youtube", map[string]any{}},
			{"getyoutubetranscript.list_youtube_channel_videos", map[string]any{}},
			{"getyoutubetranscript.get_youtube_playlist", map[string]any{}},
			{"getyoutubetranscript.unknown", map[string]any{}},
		} {
			_, err := executor.Execute(context.Background(), contract.ExecuteRequest{ActionID: tc.action, Credentials: credentials, Input: tc.input})
			if tc.action == "getyoutubetranscript.unknown" {
				providertest.AssertRuntimeCode(t, err, "action_not_found")
			} else {
				providertest.AssertRuntimeCode(t, err, "invalid_input")
			}
		}
	})

	t.Run("credential errors", func(t *testing.T) {
		t.Parallel()
		executor := NewGetyoutubetranscriptExecutor()
		for _, cred := range []string{"", "not-json", `{"apiKey":""}`} {
			_, err := executor.Execute(context.Background(), contract.ExecuteRequest{
				ActionID: "getyoutubetranscript.get_credits", Credentials: cred, Input: map[string]any{},
			})
			providertest.AssertRuntimeCode(t, err, "connection_credential_invalid")
		}
	})

	t.Run("upstream errors and secret redaction", func(t *testing.T) {
		t.Parallel()
		executor := getYouTubeTranscriptTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
			w.WriteHeader(http.StatusTooManyRequests)
			_, _ = w.Write([]byte(`{"success":false,"message":"slow down yt-secret"}`))
		})
		_, err := executor.Execute(context.Background(), contract.ExecuteRequest{
			ActionID: "getyoutubetranscript.get_credits", Credentials: credentials, Input: map[string]any{},
		})
		if err == nil || strings.Contains(err.Error(), "yt-secret") {
			t.Fatalf("expected redacted error, got %v", err)
		}
		providertest.AssertRuntimeCode(t, err, "rate_limited")

		upstream := getYouTubeTranscriptTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
			w.WriteHeader(http.StatusUnauthorized)
			_, _ = w.Write([]byte(`{"success":false,"code":"INVALID_API_KEY","message":"bad key"}`))
		})
		_, err = upstream.Execute(context.Background(), contract.ExecuteRequest{
			ActionID: "getyoutubetranscript.get_credits", Credentials: credentials, Input: map[string]any{},
		})
		providertest.RequireRuntimeStatus(t, err, "provider_error", http.StatusBadGateway)
	})
}
