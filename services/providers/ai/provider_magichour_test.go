package ai

import (
	"context"
	"io"
	"net/http"
	"strings"
	"testing"

	"app/services/contract"
	"app/services/providers/providertest"
)

func magichourTestExecutor(t *testing.T, handler http.HandlerFunc) *magichourExecutor {
	t.Helper()

	server := providertest.NewProviderTestServer(t, handler)
	executor := NewMagichourExecutor()
	executor.client, executor.baseURL = server.Client(), server.URL
	executor.AllowPrivateNetwork = true

	return executor
}

func TestMagichourExecutorActions(t *testing.T) {
	t.Parallel()
	var calls []string
	executor := magichourTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		calls = append(calls, r.Method+" "+r.URL.RequestURI())
		if r.Header.Get("Authorization") != "Bearer secret" {
			t.Errorf("authorization = %q", r.Header.Get("Authorization"))
		}
		if r.Method == http.MethodDelete {
			w.WriteHeader(http.StatusNoContent)
			return
		}
		_, _ = io.WriteString(w, `{"id":"p1","credits_charged":5}`)
	})
	cases := []struct {
		action string
		input  map[string]any
		want   string
	}{
		{"magichour.get_account", nil, "GET /v1/account"},
		{"magichour.list_saved_items", map[string]any{"type": "voice", "limit": 10, "cursor": "c1"}, "GET /v1/saved-items?cursor=c1&limit=10&type=voice"},
		{"magichour.create_ai_image_generator", map[string]any{"image_count": 1, "style": "anime"}, "POST /v1/ai-image-generator"},
		{"magichour.create_text_to_video", map[string]any{"end_seconds": 5, "style": "cinematic"}, "POST /v1/text-to-video"},
		{"magichour.create_ai_voice_generator", map[string]any{"duration": 10, "style": "calm"}, "POST /v1/ai-voice-generator"},
		{"magichour.create_face_detection", map[string]any{"assets": []any{"a.png"}}, "POST /v1/face-detection"},
		{"magichour.get_face_detection", map[string]any{"id": "f1"}, "GET /v1/face-detection/f1"},
		{"magichour.get_video_projects", map[string]any{"id": "v1"}, "GET /v1/video-projects/v1"},
		{"magichour.delete_video_projects", map[string]any{"id": "v1"}, "DELETE /v1/video-projects/v1"},
		{"magichour.get_image_projects", map[string]any{"id": "i1"}, "GET /v1/image-projects/i1"},
		{"magichour.delete_image_projects", map[string]any{"id": "i1"}, "DELETE /v1/image-projects/i1"},
		{"magichour.get_audio_projects", map[string]any{"id": "a1"}, "GET /v1/audio-projects/a1"},
		{"magichour.delete_audio_projects", map[string]any{"id": "a1"}, "DELETE /v1/audio-projects/a1"},
	}
	for _, test := range cases {
		out, err := executor.Execute(context.Background(), contract.ExecuteRequest{
			ActionID: test.action, Input: test.input, Credentials: `{"apiKey":"secret"}`,
		})
		if err != nil {
			t.Fatalf("%s: %v", test.action, err)
		}
		if _, ok := out.(map[string]any); !ok {
			t.Fatalf("%s output = %#v", test.action, out)
		}
	}
	want := "GET /v1/account,GET /v1/saved-items?cursor=c1&limit=10&type=voice,POST /v1/ai-image-generator,POST /v1/text-to-video,POST /v1/ai-voice-generator,POST /v1/face-detection,GET /v1/face-detection/f1,GET /v1/video-projects/v1,DELETE /v1/video-projects/v1,GET /v1/image-projects/i1,DELETE /v1/image-projects/i1,GET /v1/audio-projects/a1,DELETE /v1/audio-projects/a1"
	if strings.Join(calls, ",") != want {
		t.Fatalf("calls = %v, want %s", calls, want)
	}
}

func TestMagichourExecutorUploadAsset(t *testing.T) {
	t.Parallel()
	var uploadCalled bool
	var executor *magichourExecutor
	executor = magichourTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		switch {
		case r.URL.Path == "/source.bin":
			_, _ = io.WriteString(w, "binary")
		case r.URL.Path == "/v1/files/upload-urls":
			_, _ = io.WriteString(w, `{"items":[{"upload_url":"`+executor.baseURL+`/upload","file_path":"files/abc.png"}]}`)
		case r.URL.Path == "/upload" && r.Method == http.MethodPut:
			uploadCalled = true
			_, _ = io.WriteString(w, `{}`)
		default:
			w.WriteHeader(http.StatusNotFound)
		}
	})
	out, err := executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID:    "magichour.upload_asset",
		Input:       map[string]any{"fileUrl": executor.baseURL + "/source.bin", "type": "image", "extension": "png"},
		Credentials: `{"apiKey":"secret"}`,
	})
	if err != nil {
		t.Fatalf("upload_asset: %v", err)
	}
	if out.(map[string]any)["file_path"] != "files/abc.png" || !uploadCalled {
		t.Fatalf("upload result = %#v, called = %v", out, uploadCalled)
	}
}

func TestMagichourExecutorValidationAndErrors(t *testing.T) {
	t.Parallel()
	executor := magichourTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		t.Errorf("unexpected upstream call")
	})
	for _, credentials := range []string{"", "bad", `{}`} {
		_, err := executor.Execute(context.Background(), contract.ExecuteRequest{
			ActionID: "magichour.get_account", Credentials: credentials,
		})
		providertest.AssertRuntimeCode(t, err, "connection_credential_invalid")
	}
	executor.AllowPrivateNetwork = false
	for _, test := range []struct {
		action string
		input  map[string]any
		code   string
	}{
		{"magichour.get_video_projects", map[string]any{"id": ".."}, "invalid_input"},
		{"magichour.create_ai_image_generator", map[string]any{"image_count": 1}, "invalid_input"},
		{"magichour.create_text_to_video", map[string]any{"style": "x"}, "invalid_input"},
		{"magichour.upload_asset", map[string]any{"fileUrl": "http://127.0.0.1/x", "type": "image", "extension": "png"}, "invalid_input"},
		{"magichour.unknown", nil, "action_not_found"},
	} {
		_, err := executor.Execute(context.Background(), contract.ExecuteRequest{
			ActionID: test.action, Input: test.input, Credentials: `{"apiKey":"secret"}`,
		})
		providertest.AssertRuntimeCode(t, err, test.code)
	}

	executor = magichourTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusTooManyRequests)
		_, _ = io.WriteString(w, `{"code":"rate_limit","message":"slow down secret"}`)
	})
	_, err := executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID: "magichour.get_account", Credentials: `{"apiKey":"secret"}`,
	})
	providertest.RequireRuntimeStatus(t, err, "rate_limited", http.StatusTooManyRequests)
	if strings.Contains(err.Error(), "secret") {
		t.Fatalf("credential leaked in error: %v", err)
	}
}
