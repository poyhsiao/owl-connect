package ai

import (
	"encoding/base64"
	"encoding/json"
	"io"
	"net/http"
	"strings"
	"testing"

	"app/services/contract"
	"app/services/providers/providertest"
)

const openaiCredentials = `{"apiKey":"sk-openai-secret"}`

func newOpenaiTestExecutor(t *testing.T, handler http.HandlerFunc) *openaiExecutor {
	t.Helper()

	server := providertest.NewProviderTestServer(t, handler)
	executor := NewOpenaiExecutor()
	executor.client = server.Client()
	executor.baseURL = server.URL

	return executor
}

func TestOpenaiActions(t *testing.T) {
	t.Parallel()

	var body map[string]any
	var multipartType string
	executor := newOpenaiTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("Authorization") != "Bearer sk-openai-secret" {
			t.Errorf("missing bearer auth")
		}
		switch {
		case r.Method == http.MethodGet && r.URL.Path == "/models":
			_, _ = io.WriteString(w, `{"data":[{"id":"gpt-4o"}]}`)
		case r.Method == http.MethodGet && r.URL.Path == "/models/gpt-4o":
			_, _ = io.WriteString(w, `{"id":"gpt-4o"}`)
		case r.Method == http.MethodPost && r.URL.Path == "/responses":
			_ = json.NewDecoder(r.Body).Decode(&body)
			_, _ = io.WriteString(w, `{"id":"resp-1","output":[]}`)
		case r.Method == http.MethodGet && r.URL.Path == "/responses/resp-1":
			if r.URL.RawQuery != "include=usage" {
				t.Errorf("query = %q", r.URL.RawQuery)
			}
			_, _ = io.WriteString(w, `{"id":"resp-1"}`)
		case r.Method == http.MethodGet && r.URL.Path == "/responses/resp-1/input_items":
			if r.URL.Query().Get("limit") != "2" {
				t.Errorf("query = %q", r.URL.RawQuery)
			}
			_, _ = io.WriteString(w, `{"data":[]}`)
		case r.Method == http.MethodPost && r.URL.Path == "/responses/input_tokens":
			_, _ = io.WriteString(w, `{"input_tokens":7}`)
		case r.Method == http.MethodPost && r.URL.Path == "/embeddings":
			_, _ = io.WriteString(w, `{"data":[{"embedding":[0.1]}]}`)
		case r.Method == http.MethodPost && r.URL.Path == "/moderations":
			_, _ = io.WriteString(w, `{"results":[]}`)
		case r.Method == http.MethodPost && r.URL.Path == "/images/generations":
			_, _ = io.WriteString(w, `{"data":[{"url":"https://example.com/img.png"}]}`)
		case r.Method == http.MethodPost && r.URL.Path == "/audio/speech":
			w.Header().Set("Content-Type", "audio/wav; charset=binary")
			_, _ = w.Write([]byte("RIFFaudio"))
		case r.Method == http.MethodPost && r.URL.Path == "/audio/transcriptions":
			multipartType = r.Header.Get("Content-Type")
			w.Header().Set("Content-Type", "application/json")
			_, _ = io.WriteString(w, `{"text":"hello"}`)
		case r.Method == http.MethodPost && r.URL.Path == "/audio/translations":
			w.Header().Set("Content-Type", "application/json")
			_, _ = io.WriteString(w, `{"text":"hello en"}`)
		case r.Method == http.MethodPost && r.URL.Path == "/batches":
			_, _ = io.WriteString(w, `{"id":"batch-1"}`)
		case r.Method == http.MethodGet && r.URL.Path == "/batches/batch-1":
			_, _ = io.WriteString(w, `{"id":"batch-1"}`)
		case r.Method == http.MethodPost && r.URL.Path == "/batches/batch-1/cancel":
			_, _ = io.WriteString(w, `{"id":"batch-1","status":"cancelling"}`)
		default:
			w.WriteHeader(http.StatusNotFound)
			_, _ = io.WriteString(w, `{"error":{"message":"missing"}}`)
		}
	})

	cases := []struct {
		action string
		input  map[string]any
	}{
		{"openai.list_models", map[string]any{}},
		{"openai.get_model", map[string]any{"model": "gpt-4o"}},
		{"openai.create_response", map[string]any{"model": "gpt-4o", "input": "hi"}},
		{"openai.get_response", map[string]any{"response_id": "resp-1", "include": []any{"usage"}}},
		{"openai.list_input_items", map[string]any{"response_id": "resp-1", "limit": 2}},
		{"openai.get_input_token_counts", map[string]any{"model": "gpt-4o", "input": "hi"}},
		{"openai.create_embeddings", map[string]any{"model": "text-embedding-3-small", "input": "hi"}},
		{"openai.create_moderation", map[string]any{"input": "hi"}},
		{"openai.create_image", map[string]any{"prompt": "a cat"}},
		{"openai.create_batch", map[string]any{"input_file_id": "file-1", "endpoint": "/v1/chat/completions", "completion_window": "24h"}},
		{"openai.get_batch", map[string]any{"batch_id": "batch-1"}},
		{"openai.cancel_batch", map[string]any{"batch_id": "batch-1"}},
	}
	for _, tc := range cases {
		t.Run(tc.action, func(t *testing.T) {
			out, err := executor.Execute(t.Context(), contract.ExecuteRequest{
				ActionID: tc.action, Input: tc.input, Credentials: openaiCredentials,
			})
			if err != nil || out == nil {
				t.Fatalf("Execute: %v, out=%v", err, out)
			}
		})
	}
	if body["model"] != "gpt-4o" {
		t.Fatalf("create_response body = %v", body)
	}

	audio := map[string]any{"file": map[string]any{"name": "a.wav", "content_base64": base64.StdEncoding.EncodeToString([]byte("RIFF"))}}
	out, err := executor.Execute(t.Context(), contract.ExecuteRequest{
		ActionID: "openai.create_audio_transcription", Input: audio, Credentials: openaiCredentials,
	})
	if err != nil || out.(map[string]any)["text"] != "hello" || !strings.HasPrefix(multipartType, "multipart/form-data") {
		t.Fatalf("create_audio_transcription: %v, %v, type=%q", err, out, multipartType)
	}
	out, err = executor.Execute(t.Context(), contract.ExecuteRequest{
		ActionID: "openai.create_audio_translation", Input: audio, Credentials: openaiCredentials,
	})
	if err != nil || out.(map[string]any)["text"] != "hello en" {
		t.Fatalf("create_audio_translation: %v, %v", err, out)
	}

	out, err = executor.Execute(t.Context(), contract.ExecuteRequest{
		ActionID: "openai.create_speech", Input: map[string]any{"model": "tts-1", "input": "hi", "voice": "alloy"}, Credentials: openaiCredentials,
	})
	if err != nil {
		t.Fatalf("create_speech: %v", err)
	}
	result := out.(map[string]any)
	if result["content_type"] != "audio/wav" || result["content_base64"] != base64.StdEncoding.EncodeToString([]byte("RIFFaudio")) {
		t.Fatalf("create_speech result = %v", result)
	}
}

func TestOpenaiValidationAndErrors(t *testing.T) {
	t.Parallel()

	executor := newOpenaiTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusUnauthorized)
		_, _ = io.WriteString(w, `{"error":{"message":"sk-openai-secret rejected"}}`)
	})

	for _, tc := range []struct {
		action string
		input  map[string]any
	}{
		{"openai.get_model", map[string]any{}},
		{"openai.get_response", map[string]any{}},
		{"openai.get_batch", map[string]any{}},
		{"openai.create_response", map[string]any{"model": "gpt-4o", "stream": true}},
		{"openai.create_image", map[string]any{"prompt": "a cat", "stream": true}},
		{"openai.create_speech", map[string]any{"input": "hi", "stream_format": "sse"}},
		{"openai.create_audio_transcription", map[string]any{}},
		{"openai.create_audio_transcription", map[string]any{"file": map[string]any{"content_base64": "AAAA"}}},
		{"openai.create_audio_transcription", map[string]any{"file": map[string]any{"name": "a.wav", "content_base64": "not-base64!"}}},
	} {
		_, err := executor.Execute(t.Context(), contract.ExecuteRequest{
			ActionID: tc.action, Input: tc.input, Credentials: openaiCredentials,
		})
		providertest.AssertRuntimeCode(t, err, contract.ErrInvalidInput.Code)
	}

	for _, bad := range []string{"", "not-json", `{"apiKey":""}`} {
		_, err := executor.Execute(t.Context(), contract.ExecuteRequest{
			ActionID: "openai.list_models", Credentials: bad,
		})
		providertest.AssertRuntimeCode(t, err, contract.ErrCredentialInvalid.Code)
	}

	_, err := executor.Execute(t.Context(), contract.ExecuteRequest{
		ActionID: "openai.list_models", Credentials: openaiCredentials,
	})
	providertest.AssertRuntimeCode(t, err, "provider_error")
	if !strings.Contains(err.Error(), "[REDACTED]") || strings.Contains(err.Error(), "sk-openai-secret") {
		t.Fatalf("secret leaked: %v", err)
	}

	_, err = executor.Execute(t.Context(), contract.ExecuteRequest{
		ActionID: "openai.unknown", Credentials: openaiCredentials,
	})
	providertest.AssertRuntimeCode(t, err, contract.ErrActionNotFound.Code)

	limited := newOpenaiTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusTooManyRequests)
		_, _ = io.WriteString(w, `{"error":{"message":"slow down"}}`)
	})
	_, err = limited.Execute(t.Context(), contract.ExecuteRequest{
		ActionID: "openai.list_models", Credentials: openaiCredentials,
	})
	providertest.RequireRuntimeStatus(t, err, "rate_limited", http.StatusTooManyRequests)
}
