package ai

import (
	"context"
	"encoding/json"
	"net/http"
	"strings"
	"testing"

	"app/services/contract"
	"app/services/providers/providertest"
)

const qwenTestCredentials = `{"apiKey":"qwen-secret"}`

func newQwenTestExecutor(t *testing.T, handler http.HandlerFunc) *qwenExecutor {
	t.Helper()
	server := providertest.NewProviderTestServer(t, handler)
	executor := NewQwenExecutor()
	executor.client, executor.baseURL = server.Client(), server.URL+"/api/v1/"
	return executor
}

func TestQwenActions(t *testing.T) {
	t.Parallel()

	cases := []struct {
		action     string
		input      map[string]any
		wantMethod string
		wantPath   string
		wantAsync  bool
		wantBody   map[string]any
	}{
		{action: "qwen.extract_text", input: map[string]any{"fileUrl": "https://img/a.png"}, wantMethod: http.MethodPost, wantPath: "/api/v1/services/aigc/multimodal-generation/generation", wantBody: map[string]any{"model": "qwen3.5-ocr"}},
		{action: "qwen.translate_text", input: map[string]any{"text": "Hello", "targetLanguage": "zh"}, wantMethod: http.MethodPost, wantPath: "/api/v1/services/aigc/text-generation/generation", wantBody: map[string]any{"model": "qwen-mt-flash"}},
		{action: "qwen.create_voice_clone", input: map[string]any{"prefix": "p", "audioUrl": "https://a/1.wav"}, wantMethod: http.MethodPost, wantPath: "/api/v1/services/audio/tts/customization", wantBody: map[string]any{"model": "voice-enrollment"}},
		{action: "qwen.create_designed_voice", input: map[string]any{"prefix": "p", "voicePrompt": "warm", "previewText": "hi"}, wantMethod: http.MethodPost, wantPath: "/api/v1/services/audio/tts/customization", wantBody: map[string]any{"model": "voice-enrollment"}},
		{action: "qwen.list_custom_voices", wantMethod: http.MethodPost, wantPath: "/api/v1/services/audio/tts/customization"},
		{action: "qwen.get_custom_voice", input: map[string]any{"voiceId": "v1"}, wantMethod: http.MethodPost, wantPath: "/api/v1/services/audio/tts/customization"},
		{action: "qwen.delete_custom_voice", input: map[string]any{"voiceId": "v1"}, wantMethod: http.MethodPost, wantPath: "/api/v1/services/audio/tts/customization"},
		{action: "qwen.generate_image", input: map[string]any{"prompt": "a cat"}, wantMethod: http.MethodPost, wantPath: "/api/v1/services/aigc/multimodal-generation/generation"},
		{action: "qwen.generate_speech", input: map[string]any{"text": "hi"}, wantMethod: http.MethodPost, wantPath: "/api/v1/services/audio/tts/SpeechSynthesizer"},
		{action: "qwen.analyze_document", input: map[string]any{"instruction": "summarize", "text": "doc"}, wantMethod: http.MethodPost, wantPath: "/api/v1/services/aigc/text-generation/generation"},
		{action: "qwen.submit_speech_recognition", input: map[string]any{"fileUrl": "https://a/1.wav"}, wantMethod: http.MethodPost, wantPath: "/api/v1/services/audio/asr/transcription", wantAsync: true},
		{action: "qwen.get_speech_recognition", input: map[string]any{"taskId": "task-1"}, wantPath: "/api/v1/tasks/task-1"},
		{action: "qwen.submit_image_translation", input: map[string]any{"imageUrl": "https://a/1.png", "targetLanguage": "en"}, wantMethod: http.MethodPost, wantPath: "/api/v1/services/aigc/image2image/image-synthesis", wantAsync: true},
		{action: "qwen.get_image_translation", input: map[string]any{"taskId": "task-1"}, wantPath: "/api/v1/tasks/task-1"},
	}

	for _, tc := range cases {
		t.Run(tc.action, func(t *testing.T) {
			t.Parallel()
			method := tc.wantMethod
			if method == "" {
				method = http.MethodGet
			}
			executor := newQwenTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
				if r.Method != method || r.URL.Path != tc.wantPath {
					t.Errorf("request = %s %s, want %s %s", r.Method, r.URL.Path, method, tc.wantPath)
				}
				if got := r.Header.Get("Authorization"); got != "Bearer qwen-secret" {
					t.Errorf("authorization = %q", got)
				}
				if tc.wantAsync && r.Header.Get("x-dashscope-async") != "enable" {
					t.Errorf("missing async header")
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
				switch tc.action {
				case "qwen.extract_text":
					_, _ = w.Write([]byte(`{"output":{"choices":[{"message":{"content":[{"text":"hello","ocr_result":{}}]}}]},"usage":{"input_tokens":1,"output_tokens":2,"image_tokens":3}}`))
				case "qwen.translate_text":
					_, _ = w.Write([]byte(`{"output":{"choices":[{"message":{"content":"你好"}}]},"usage":{"input_tokens":1,"output_tokens":2}}`))
				case "qwen.create_voice_clone", "qwen.create_designed_voice":
					_, _ = w.Write([]byte(`{"output":{"voice_id":"v1","preview_audio":{"data":"base64","sample_rate":24000,"response_format":"wav"}}}`))
				case "qwen.list_custom_voices":
					_, _ = w.Write([]byte(`{"output":{"voice_list":[{"voice_id":"v1"}],"page_index":0,"page_size":10,"total_count":1}}`))
				case "qwen.get_custom_voice":
					_, _ = w.Write([]byte(`{"output":{"voice_id":"v1","status":"READY"}}`))
				case "qwen.generate_image":
					_, _ = w.Write([]byte(`{"output":{"choices":[{"message":{"content":[{"image":"https://img/out.png"}]}}]},"usage":{"output_image_count":1}}`))
				case "qwen.generate_speech":
					_, _ = w.Write([]byte(`{"output":{"audio":{"url":"https://audio/out.mp3","expires_at":123}}}`))
				case "qwen.analyze_document":
					_, _ = w.Write([]byte(`{"output":{"choices":[{"message":{"content":"summary"}}]},"usage":{"input_tokens":1,"output_tokens":2}}`))
				case "qwen.submit_speech_recognition", "qwen.submit_image_translation":
					_, _ = w.Write([]byte(`{"output":{"task_id":"task-1"}}`))
				case "qwen.get_speech_recognition":
					_, _ = w.Write([]byte(`{"output":{"task_id":"task-1","task_status":"RUNNING"}}`))
				case "qwen.get_image_translation":
					_, _ = w.Write([]byte(`{"output":{"task_id":"task-1","task_status":"SUCCEEDED","image_url":"https://img/translated.png"}}`))
				default:
					_, _ = w.Write([]byte(`{"output":{}}`))
				}
			})
			out, err := executor.Execute(context.Background(), contract.ExecuteRequest{
				ActionID: tc.action, Credentials: qwenTestCredentials, Input: tc.input,
			})
			if err != nil {
				t.Fatalf("Execute: %v", err)
			}
			if _, ok := out.(map[string]any); !ok {
				t.Fatalf("output = %T, want object", out)
			}
		})
	}
}

func TestQwenValidationAndErrors(t *testing.T) {
	t.Parallel()

	executor := newQwenTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusBadRequest)
		_, _ = w.Write([]byte(`{"message":"qwen-secret invalid"}`))
	})

	_, err := executor.Execute(context.Background(), contract.ExecuteRequest{ActionID: "qwen.list_custom_voices", Credentials: `bad`})
	providertest.AssertRuntimeCode(t, err, contract.ErrCredentialInvalid.Code)

	_, err = executor.Execute(context.Background(), contract.ExecuteRequest{ActionID: "qwen.extract_text", Credentials: qwenTestCredentials, Input: map[string]any{"fileUrl": "https://img/a.png", "resultSchema": map[string]any{}}})
	providertest.AssertRuntimeCode(t, err, contract.ErrInvalidInput.Code)

	_, err = executor.Execute(context.Background(), contract.ExecuteRequest{ActionID: "qwen.analyze_document", Credentials: qwenTestCredentials, Input: map[string]any{"instruction": "sum", "text": "a", "documentUrls": []any{"https://d/1"}}})
	providertest.AssertRuntimeCode(t, err, contract.ErrInvalidInput.Code)

	_, err = executor.Execute(context.Background(), contract.ExecuteRequest{ActionID: "qwen.generate_speech", Credentials: qwenTestCredentials, Input: map[string]any{"text": "hi", "bitRate": 64}})
	providertest.AssertRuntimeCode(t, err, contract.ErrInvalidInput.Code)

	_, err = executor.Execute(context.Background(), contract.ExecuteRequest{ActionID: "qwen.get_custom_voice", Credentials: qwenTestCredentials})
	providertest.AssertRuntimeCode(t, err, contract.ErrInvalidInput.Code)

	_, err = executor.Execute(context.Background(), contract.ExecuteRequest{ActionID: "qwen.list_custom_voices", Credentials: qwenTestCredentials})
	providertest.AssertRuntimeCode(t, err, contract.ErrInvalidInput.Code)
	if !strings.Contains(err.Error(), "[REDACTED]") || strings.Contains(err.Error(), "qwen-secret") {
		t.Fatalf("secret leaked: %v", err)
	}

	_, err = executor.Execute(context.Background(), contract.ExecuteRequest{ActionID: "qwen.unknown", Credentials: qwenTestCredentials})
	providertest.AssertRuntimeCode(t, err, contract.ErrActionNotFound.Code)

	limited := newQwenTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusTooManyRequests)
		_, _ = w.Write([]byte(`{"message":"slow down"}`))
	})
	_, err = limited.Execute(context.Background(), contract.ExecuteRequest{ActionID: "qwen.list_custom_voices", Credentials: qwenTestCredentials})
	providertest.RequireRuntimeStatus(t, err, "rate_limited", http.StatusTooManyRequests)
}
