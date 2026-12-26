package productivity

import (
	"context"
	"net/http"
	"strings"
	"sync/atomic"
	"testing"

	"app/services/contract"
	"app/services/providers/providertest"
)

func gammaTestExecutor(t *testing.T, handler http.HandlerFunc) *gammaExecutor {
	t.Helper()
	server := providertest.NewProviderTestServer(t, handler)
	executor := NewGammaExecutor()
	executor.baseURL = server.URL
	return executor
}

func TestGammaActions(t *testing.T) {
	t.Parallel()
	credentials := `{"apiKey":"gamma-secret"}`

	t.Run("create generation", func(t *testing.T) {
		t.Parallel()
		var gotMethod, gotPath, gotKey, gotBody string
		executor := gammaTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
			gotMethod, gotPath, gotKey = r.Method, r.URL.Path, r.Header.Get("x-api-key")
			buf := make([]byte, r.ContentLength)
			_, _ = r.Body.Read(buf)
			gotBody = string(buf)
			_, _ = w.Write([]byte(`{"generationId":"gen-1","status":"completed","gammaUrl":"https://gamma.app/docs/1","credits":{"deducted":5,"remaining":95}}`))
		})
		out, err := executor.Execute(context.Background(), contract.ExecuteRequest{
			ActionID:    "gamma.create_generation",
			Credentials: credentials,
			Input:       map[string]any{"inputText": "Hello", "textMode": "generate", "numCards": float64(5), "format": "presentation"},
		})
		if err != nil {
			t.Fatalf("create_generation: %v", err)
		}
		if gotMethod != http.MethodPost || gotPath != "/v1.0/generations" || gotKey != "gamma-secret" {
			t.Fatalf("upstream = %s %s key=%q", gotMethod, gotPath, gotKey)
		}
		if !strings.Contains(gotBody, `"inputText":"Hello"`) || !strings.Contains(gotBody, `"textMode":"generate"`) || !strings.Contains(gotBody, `"numCards":5`) {
			t.Fatalf("body = %s", gotBody)
		}
		generation, _ := out.(map[string]any)["generation"].(map[string]any)
		if generation["generationId"] != "gen-1" || generation["status"] != "completed" {
			t.Fatalf("generation = %#v", generation)
		}
	})

	t.Run("get generation", func(t *testing.T) {
		t.Parallel()
		var gotPath string
		executor := gammaTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
			gotPath = r.URL.EscapedPath()
			_, _ = w.Write([]byte(`{"generationId":"gen/1","status":"completed","gammaId":"g-1"}`))
		})
		out, err := executor.Execute(context.Background(), contract.ExecuteRequest{
			ActionID: "gamma.get_generation", Credentials: credentials, Input: map[string]any{"generationId": "gen/1"},
		})
		if err != nil {
			t.Fatalf("get_generation: %v", err)
		}
		if gotPath != "/v1.0/generations/gen%2F1" {
			t.Fatalf("path = %q", gotPath)
		}
		generation := out.(map[string]any)["generation"].(map[string]any)
		if generation["generationId"] != "gen/1" || generation["gammaId"] != "g-1" {
			t.Fatalf("generation = %#v", generation)
		}
	})

	t.Run("create generation and wait polls until terminal", func(t *testing.T) {
		t.Parallel()
		var polls atomic.Int32
		executor := gammaTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
			if r.Method == http.MethodPost {
				_, _ = w.Write([]byte(`{"generationId":"gen-2","status":"pending"}`))
				return
			}
			if polls.Add(1) == 1 {
				_, _ = w.Write([]byte(`{"generationId":"gen-2","status":"in_progress"}`))
				return
			}
			_, _ = w.Write([]byte(`{"generationId":"gen-2","status":"completed","gammaUrl":"https://gamma.app/docs/2"}`))
		})
		out, err := executor.Execute(context.Background(), contract.ExecuteRequest{
			ActionID: "gamma.create_generation_and_wait", Credentials: credentials,
			Input: map[string]any{
				"inputText": "Hello", "textMode": "generate",
				"timeoutSeconds": 5, "pollIntervalSeconds": 0.01,
			},
		})
		if err != nil {
			t.Fatalf("create_generation_and_wait: %v", err)
		}
		if out.(map[string]any)["timedOut"] != false {
			t.Fatalf("timedOut = %#v", out)
		}
		generation := out.(map[string]any)["generation"].(map[string]any)
		if generation["status"] != "completed" || polls.Load() < 2 {
			t.Fatalf("generation = %#v polls = %d", generation, polls.Load())
		}
	})

	t.Run("create generation from template", func(t *testing.T) {
		t.Parallel()
		var gotPath, gotBody string
		executor := gammaTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
			gotPath = r.URL.Path
			buf := make([]byte, r.ContentLength)
			_, _ = r.Body.Read(buf)
			gotBody = string(buf)
			_, _ = w.Write([]byte(`{"generationId":"gen-3","status":"completed"}`))
		})
		out, err := executor.Execute(context.Background(), contract.ExecuteRequest{
			ActionID: "gamma.create_generation_from_template", Credentials: credentials,
			Input: map[string]any{"prompt": "Update", "gammaId": "g-3"},
		})
		if err != nil {
			t.Fatalf("create_generation_from_template: %v", err)
		}
		if gotPath != "/v1.0/generations/from-template" || !strings.Contains(gotBody, `"gammaId":"g-3"`) {
			t.Fatalf("upstream = %s %s", gotPath, gotBody)
		}
		if out.(map[string]any)["generation"].(map[string]any)["generationId"] != "gen-3" {
			t.Fatalf("output = %#v", out)
		}
	})

	t.Run("list themes and folders", func(t *testing.T) {
		t.Parallel()
		executor := gammaTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
			switch r.URL.Path {
			case "/v1.0/themes":
				if r.URL.Query().Get("limit") != "5" || r.URL.Query().Get("after") != "c1" {
					t.Errorf("themes query = %s", r.URL.RawQuery)
				}
				_, _ = w.Write([]byte(`{"data":[{"id":"t1","name":" Bold ","type":"custom","toneKeywords":["clean"]}],"hasMore":true,"nextCursor":"c2"}`))
			case "/v1.0/folders":
				_, _ = w.Write([]byte(`{"data":[{"id":"f1","name":"Sales"}],"hasMore":false}`))
			default:
				t.Errorf("unexpected path %s", r.URL.Path)
			}
		})
		out, err := executor.Execute(context.Background(), contract.ExecuteRequest{
			ActionID: "gamma.list_themes", Credentials: credentials,
			Input: map[string]any{"limit": float64(5), "after": "c1"},
		})
		if err != nil {
			t.Fatalf("list_themes: %v", err)
		}
		themes := out.(map[string]any)["themes"].([]any)
		if len(themes) != 1 || themes[0].(map[string]any)["name"] != "Bold" {
			t.Fatalf("themes = %#v", themes)
		}
		pageInfo := out.(map[string]any)["pageInfo"].(map[string]any)
		if pageInfo["hasMore"] != true || pageInfo["nextCursor"] != "c2" {
			t.Fatalf("pageInfo = %#v", pageInfo)
		}
		out, err = executor.Execute(context.Background(), contract.ExecuteRequest{
			ActionID: "gamma.list_folders", Credentials: credentials, Input: map[string]any{},
		})
		if err != nil {
			t.Fatalf("list_folders: %v", err)
		}
		if len(out.(map[string]any)["folders"].([]any)) != 1 {
			t.Fatalf("folders = %#v", out)
		}
	})
}

func TestGammaErrors(t *testing.T) {
	t.Parallel()
	credentials := `{"apiKey":"gamma-secret"}`

	t.Run("input validation", func(t *testing.T) {
		t.Parallel()
		executor := NewGammaExecutor()
		for _, tc := range []struct {
			action string
			input  map[string]any
		}{
			{"gamma.create_generation", map[string]any{"textMode": "generate"}},
			{"gamma.create_generation", map[string]any{"inputText": "x", "textMode": "invalid"}},
			{"gamma.create_generation_from_template", map[string]any{"prompt": "x"}},
			{"gamma.get_generation", map[string]any{}},
			{"gamma.wait_for_generation", map[string]any{"generationId": "   "}},
			{"gamma.unknown", map[string]any{}},
		} {
			_, err := executor.Execute(context.Background(), contract.ExecuteRequest{ActionID: tc.action, Credentials: credentials, Input: tc.input})
			if tc.action == "gamma.unknown" {
				providertest.AssertRuntimeCode(t, err, "action_not_found")
			} else {
				providertest.AssertRuntimeCode(t, err, "invalid_input")
			}
		}
	})

	t.Run("credential errors", func(t *testing.T) {
		t.Parallel()
		executor := NewGammaExecutor()
		for _, cred := range []string{"", "not-json", `{"apiKey":""}`} {
			_, err := executor.Execute(context.Background(), contract.ExecuteRequest{
				ActionID: "gamma.list_themes", Credentials: cred, Input: map[string]any{},
			})
			providertest.AssertRuntimeCode(t, err, "connection_credential_invalid")
		}
	})

	t.Run("upstream errors and secret redaction", func(t *testing.T) {
		t.Parallel()
		executor := gammaTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
			w.WriteHeader(http.StatusTooManyRequests)
			_, _ = w.Write([]byte(`{"message":"slow down gamma-secret"}`))
		})
		_, err := executor.Execute(context.Background(), contract.ExecuteRequest{
			ActionID: "gamma.list_themes", Credentials: credentials, Input: map[string]any{},
		})
		if err == nil || strings.Contains(err.Error(), "gamma-secret") {
			t.Fatalf("expected redacted error, got %v", err)
		}
		providertest.AssertRuntimeCode(t, err, "rate_limited")

		upstream := gammaTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
			w.WriteHeader(http.StatusUnauthorized)
			_, _ = w.Write([]byte(`{"message":"bad key"}`))
		})
		_, err = upstream.Execute(context.Background(), contract.ExecuteRequest{
			ActionID: "gamma.list_themes", Credentials: credentials, Input: map[string]any{},
		})
		providertest.RequireRuntimeStatus(t, err, "provider_error", http.StatusBadGateway)
	})
}
