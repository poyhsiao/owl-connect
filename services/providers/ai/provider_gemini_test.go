package ai

import (
	"context"
	"encoding/base64"
	"net/http"
	"strings"
	"testing"

	"app/models"
	"app/services/contract"
	"app/services/providers/providertest"
)

func geminiTestExecutor(t *testing.T, handler http.HandlerFunc) *geminiExecutor {
	t.Helper()
	server := providertest.NewProviderTestServer(t, handler)
	upload := func(_ context.Context, _ *models.RuntimeToken, filename string, body []byte, mimeType string) (*models.FileRecord, error) {
		return &models.FileRecord{ID: 42, Filename: filename, Size: int64(len(body)), Mime: &mimeType}, nil
	}
	executor := NewGeminiExecutor(upload)
	executor.baseURL = server.URL + "/v1beta"
	executor.mediaBaseURL = server.URL
	return executor
}

func TestGeminiActions(t *testing.T) {
	t.Parallel()
	credentials := `{"apiKey":"gemini-secret"}`

	t.Run("list models with filter", func(t *testing.T) {
		t.Parallel()
		var gotPath, gotKey string
		executor := geminiTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
			gotPath, gotKey = r.URL.RequestURI(), r.Header.Get("x-goog-api-key")
			_, _ = w.Write([]byte(`{"models":[{"name":"models/gemini-2.5-flash","displayName":"Flash"},{"name":"models/embedding-001"}]}`))
		})
		out, err := executor.Execute(context.Background(), contract.ExecuteRequest{
			ActionID: "gemini.list_models", Credentials: credentials,
			Input: map[string]any{"filter_prefix": "models/gemini"},
		})
		if err != nil {
			t.Fatalf("list_models: %v", err)
		}
		if gotPath != "/v1beta/models?pageSize=1000" || gotKey != "gemini-secret" {
			t.Fatalf("upstream = %s key=%q", gotPath, gotKey)
		}
		models := out.(map[string]any)["models"].([]any)
		if len(models) != 1 || models[0].(map[string]any)["name"] != "models/gemini-2.5-flash" {
			t.Fatalf("models = %#v", models)
		}
	})

	t.Run("generate content", func(t *testing.T) {
		t.Parallel()
		var gotPath, gotBody string
		executor := geminiTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
			gotPath = r.URL.Path
			buf := make([]byte, r.ContentLength)
			_, _ = r.Body.Read(buf)
			gotBody = string(buf)
			_, _ = w.Write([]byte(`{"candidates":[{"content":{"parts":[{"text":"Hello back"}]}}],"usageMetadata":{"promptTokenCount":3}}`))
		})
		out, err := executor.Execute(context.Background(), contract.ExecuteRequest{
			ActionID: "gemini.generate_content", Credentials: credentials,
			Input: map[string]any{"prompt": "Hello", "temperature": 0.5},
		})
		if err != nil {
			t.Fatalf("generate_content: %v", err)
		}
		if gotPath != "/v1beta/models/gemini-2.5-flash:generateContent" || !strings.Contains(gotBody, `"text":"Hello"`) {
			t.Fatalf("upstream = %s %s", gotPath, gotBody)
		}
		result := out.(map[string]any)
		if result["text"] != "Hello back" || result["candidates"].([]any)[0].(map[string]any)["content"] == nil {
			t.Fatalf("result = %#v", result)
		}
	})

	t.Run("embed content and count tokens", func(t *testing.T) {
		t.Parallel()
		var paths []string
		executor := geminiTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
			paths = append(paths, r.URL.Path)
			switch {
			case strings.HasSuffix(r.URL.Path, ":embedContent"):
				_, _ = w.Write([]byte(`{"embedding":{"values":[0.1,0.2,0.3]}}`))
			case strings.HasSuffix(r.URL.Path, ":countTokens"):
				_, _ = w.Write([]byte(`{"totalTokens":7}`))
			}
		})
		out, err := executor.Execute(context.Background(), contract.ExecuteRequest{
			ActionID: "gemini.embed_content", Credentials: credentials, Input: map[string]any{"text": "hi"},
		})
		if err != nil {
			t.Fatalf("embed_content: %v", err)
		}
		if len(out.(map[string]any)["embedding"].([]any)) != 3 || out.(map[string]any)["dimensions"] != 3 {
			t.Fatalf("embed = %#v", out)
		}
		out, err = executor.Execute(context.Background(), contract.ExecuteRequest{
			ActionID: "gemini.count_tokens", Credentials: credentials, Input: map[string]any{"text": "hi"},
		})
		if err != nil {
			t.Fatalf("count_tokens: %v", err)
		}
		if out.(map[string]any)["total_tokens"] != float64(7) {
			t.Fatalf("count = %#v", out)
		}
		if paths[0] != "/v1beta/models/text-embedding-004:embedContent" {
			t.Fatalf("paths = %v", paths)
		}
	})

	t.Run("generate image with transit upload", func(t *testing.T) {
		t.Parallel()
		image := base64.StdEncoding.EncodeToString([]byte("png-bytes"))
		var gotPath string
		executor := geminiTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
			gotPath = r.URL.Path
			_, _ = w.Write([]byte(`{"candidates":[{"content":{"parts":[{"inlineData":{"mimeType":"image/png","data":"` + image + `"}}]}}]}`))
		})
		out, err := executor.Execute(context.Background(), contract.ExecuteRequest{
			ActionID: "gemini.generate_image", Credentials: credentials, Input: map[string]any{"prompt": "a cat"},
		})
		if err != nil {
			t.Fatalf("generate_image: %v", err)
		}
		if gotPath != "/v1beta/models/gemini-3-pro-image-preview:generateContent" {
			t.Fatalf("path = %s", gotPath)
		}
		file := out.(map[string]any)["image"].(map[string]any)
		if file["name"] != "gemini-image.png" || file["mimetype"] != "image/png" || file["downloadUrl"] != "/v1/files/42" {
			t.Fatalf("image file = %#v", file)
		}
	})

	t.Run("videos operation and wait", func(t *testing.T) {
		t.Parallel()
		var paths []string
		server := providertest.NewProviderTestServer(t, func(w http.ResponseWriter, r *http.Request) {
			paths = append(paths, r.URL.Path)
			switch {
			case strings.HasSuffix(r.URL.Path, ":predictLongRunning"):
				_, _ = w.Write([]byte(`{"name":"models/veo-3.0-generate-001/operations/op-1"}`))
			case strings.Contains(r.URL.Path, "/operations/"):
				_, _ = w.Write([]byte(`{"done":true,"response":{"generatedVideos":[{"video":{"uri":"http://` + r.Host + `/video.mp4"}}]}}`))
			case r.URL.Path == "/video.mp4":
				_, _ = w.Write([]byte("mp4-bytes"))
			}
		})
		upload := func(_ context.Context, _ *models.RuntimeToken, filename string, body []byte, mimeType string) (*models.FileRecord, error) {
			return &models.FileRecord{ID: 99, Filename: filename, Size: int64(len(body)), Mime: &mimeType}, nil
		}
		executor := NewGeminiExecutor(upload)
		executor.baseURL = server.URL
		executor.mediaBaseURL = server.URL
		out, err := executor.Execute(context.Background(), contract.ExecuteRequest{
			ActionID: "gemini.generate_videos", Credentials: credentials, Input: map[string]any{"prompt": "a cat"},
		})
		if err != nil {
			t.Fatalf("generate_videos: %v", err)
		}
		if out.(map[string]any)["operation_name"] != "models/veo-3.0-generate-001/operations/op-1" {
			t.Fatalf("operation = %#v", out)
		}
		out, err = executor.Execute(context.Background(), contract.ExecuteRequest{
			ActionID: "gemini.get_videos_operation", Credentials: credentials,
			Input: map[string]any{"operation_name": "models/veo-3.0-generate-001/operations/op-1"},
		})
		if err != nil {
			t.Fatalf("get_videos_operation: %v", err)
		}
		if out.(map[string]any)["done"] != true || len(out.(map[string]any)["video_urls"].([]any)) != 1 {
			t.Fatalf("operation result = %#v", out)
		}
		out, err = executor.Execute(context.Background(), contract.ExecuteRequest{
			ActionID: "gemini.wait_for_video", Credentials: credentials,
			Input: map[string]any{"operation_name": "models/veo-3.0-generate-001/operations/op-1"},
		})
		if err != nil {
			t.Fatalf("wait_for_video: %v", err)
		}
		file := out.(map[string]any)["video_file"].(map[string]any)
		if file["name"] != "gemini-video.mp4" || file["downloadUrl"] != "/v1/files/99" {
			t.Fatalf("video file = %#v", file)
		}
	})
}

func TestGeminiErrors(t *testing.T) {
	t.Parallel()
	credentials := `{"apiKey":"gemini-secret"}`

	t.Run("input validation", func(t *testing.T) {
		t.Parallel()
		executor := NewGeminiExecutor(nil)
		for _, tc := range []struct {
			action string
			input  map[string]any
		}{
			{"gemini.generate_content", map[string]any{}},
			{"gemini.embed_content", map[string]any{}},
			{"gemini.count_tokens", map[string]any{}},
			{"gemini.generate_image", map[string]any{}},
			{"gemini.generate_videos", map[string]any{}},
			{"gemini.get_videos_operation", map[string]any{}},
			{"gemini.wait_for_video", map[string]any{}},
			{"gemini.unknown", map[string]any{}},
		} {
			_, err := executor.Execute(context.Background(), contract.ExecuteRequest{ActionID: tc.action, Credentials: credentials, Input: tc.input})
			if tc.action == "gemini.unknown" {
				providertest.AssertRuntimeCode(t, err, "action_not_found")
			} else {
				providertest.AssertRuntimeCode(t, err, "invalid_input")
			}
		}
	})

	t.Run("credential errors", func(t *testing.T) {
		t.Parallel()
		executor := NewGeminiExecutor(nil)
		for _, cred := range []string{"", "not-json", `{"apiKey":""}`} {
			_, err := executor.Execute(context.Background(), contract.ExecuteRequest{
				ActionID: "gemini.list_models", Credentials: cred, Input: map[string]any{},
			})
			providertest.AssertRuntimeCode(t, err, "connection_credential_invalid")
		}
	})

	t.Run("upstream errors and secret redaction", func(t *testing.T) {
		t.Parallel()
		executor := geminiTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
			w.WriteHeader(http.StatusTooManyRequests)
			_, _ = w.Write([]byte(`{"error":{"message":"slow down gemini-secret"}}`))
		})
		_, err := executor.Execute(context.Background(), contract.ExecuteRequest{
			ActionID: "gemini.list_models", Credentials: credentials, Input: map[string]any{},
		})
		if err == nil || strings.Contains(err.Error(), "gemini-secret") {
			t.Fatalf("expected redacted error, got %v", err)
		}
		providertest.AssertRuntimeCode(t, err, "rate_limited")

		upstream := geminiTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
			w.WriteHeader(http.StatusUnauthorized)
			_, _ = w.Write([]byte(`{"error":{"message":"bad key"}}`))
		})
		_, err = upstream.Execute(context.Background(), contract.ExecuteRequest{
			ActionID: "gemini.list_models", Credentials: credentials, Input: map[string]any{},
		})
		providertest.RequireRuntimeStatus(t, err, "provider_error", http.StatusBadGateway)

	})
}
