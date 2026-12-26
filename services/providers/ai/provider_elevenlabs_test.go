package ai

import (
	"context"
	"encoding/base64"
	"io"
	"net/http"
	"strings"
	"testing"

	"app/models"
	"app/services/contract"
	"app/services/providers/providertest"
)

func newElevenLabsTestExecutor(t *testing.T, handler http.HandlerFunc, stored *[]byte) *elevenlabsExecutor {
	t.Helper()

	server := providertest.NewProviderTestServer(t, handler)
	executor := NewElevenLabsExecutor(nil)
	executor.client, executor.baseURL, executor.v2URL = server.Client(), server.URL, server.URL
	executor.upload = func(_ context.Context, _ *models.RuntimeToken, _ string, body []byte, _ string) (*models.FileRecord, error) {
		*stored = append([]byte(nil), body...)
		return &models.FileRecord{ID: 9, Filename: "audio.mp3", Size: int64(len(body))}, nil
	}

	return executor
}

func TestElevenLabsActions(t *testing.T) {
	t.Parallel()

	var apiKey string
	var stored []byte
	executor := newElevenLabsTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		apiKey = r.Header.Get("xi-api-key")
		switch {
		case r.URL.Path == "/user":
			_, _ = io.WriteString(w, `{"user_id":"u1","first_name":"Ada","xi_api_key":"s3cr3t-key"}`)
		case r.URL.Path == "/user/subscription":
			_, _ = io.WriteString(w, `{"tier":"pro","status":"active"}`)
		case r.URL.Path == "/models":
			_, _ = io.WriteString(w, `{"models":[{"model_id":"m1","name":"Model"}]}`)
		case r.URL.Path == "/voices" && r.Method == http.MethodGet:
			_, _ = io.WriteString(w, `{"voices":[{"voice_id":"v1","name":"Voice"}],"has_more":true,"next_page_token":"n1","total_count":1}`)
		case r.URL.Path == "/voices/v1/settings":
			_, _ = io.WriteString(w, `{"stability":0.5,"similarity_boost":0.8}`)
		case r.URL.Path == "/voices/v1":
			_, _ = io.WriteString(w, `{"voice_id":"v1","name":"Voice"}`)
		case r.URL.Path == "/history" && r.Method == http.MethodGet:
			_, _ = io.WriteString(w, `{"history":[{"history_item_id":"h1"}],"has_more":false,"last_history_item_id":"h1"}`)
		case r.URL.Path == "/history/h1/audio":
			w.Header().Set("Content-Type", "audio/mpeg")
			_, _ = io.WriteString(w, "AUDIO-BYTES")
		case r.URL.Path == "/history/h1" && r.Method == http.MethodDelete:
			_, _ = io.WriteString(w, `{"status":"deleted"}`)
		case r.URL.Path == "/history/h1":
			_, _ = io.WriteString(w, `{"history_item_id":"h1"}`)
		case r.URL.Path == "/text-to-speech/v1/with-timestamps":
			_, _ = io.WriteString(w, `{"audio_base64":"`+base64.StdEncoding.EncodeToString([]byte("TIMED-AUDIO"))+`","alignment":{"characters":["a"]}}`)
		case r.URL.Path == "/text-to-speech/v1":
			w.Header().Set("Content-Type", "audio/mpeg")
			_, _ = io.WriteString(w, "TTS-AUDIO")
		case r.URL.Path == "/sound-generation":
			w.Header().Set("Content-Type", "audio/mpeg")
			_, _ = io.WriteString(w, "SFX-AUDIO")
		default:
			w.WriteHeader(http.StatusNotFound)
			_, _ = io.WriteString(w, `{"detail":"s3cr3t-key not found"}`)
		}
	}, &stored)

	credentials := `{"apiKey":"s3cr3t-key"}`
	cases := []struct {
		action string
		input  map[string]any
	}{
		{"elevenlabs.get_user_info", nil},
		{"elevenlabs.get_user_subscription_info", nil},
		{"elevenlabs.get_models", nil},
		{"elevenlabs.get_voices", nil},
		{"elevenlabs.get_voice", map[string]any{"voiceId": "v1", "withSettings": true}},
		{"elevenlabs.search_voices", map[string]any{"search": "a", "pageSize": 10}},
		{"elevenlabs.get_voice_settings", map[string]any{"voiceId": "v1"}},
		{"elevenlabs.get_generated_items", map[string]any{"pageSize": 10}},
		{"elevenlabs.get_history_item_by_id", map[string]any{"historyItemId": "h1"}},
		{"elevenlabs.text_to_speech", map[string]any{"voiceId": "v1", "text": "hello"}},
		{"elevenlabs.text_to_speech_with_timestamps", map[string]any{"voiceId": "v1", "text": "hello"}},
		{"elevenlabs.create_sound_effect", map[string]any{"text": "boom"}},
		{"elevenlabs.get_audio_from_history_item", map[string]any{"historyItemId": "h1"}},
		{"elevenlabs.delete_history_item", map[string]any{"historyItemId": "h1"}},
	}
	for _, tc := range cases {
		result, err := executor.Execute(context.Background(), contract.ExecuteRequest{
			ActionID: tc.action, Credentials: credentials, Input: tc.input,
		})
		if err != nil {
			t.Fatalf("%s: %v", tc.action, err)
		}
		if result == nil {
			t.Fatalf("%s: nil result", tc.action)
		}
	}
	if apiKey != "s3cr3t-key" {
		t.Fatalf("xi-api-key = %q", apiKey)
	}
	if string(stored) != "AUDIO-BYTES" {
		t.Fatalf("stored audio = %q", string(stored))
	}
}

func TestElevenLabsValidationAndErrors(t *testing.T) {
	t.Parallel()

	executor := newElevenLabsTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusUnauthorized)
		_, _ = io.WriteString(w, `{"detail":"s3cr3t-key invalid"}`)
	}, new([]byte))
	credentials := `{"apiKey":"s3cr3t-key"}`

	for _, tc := range []struct {
		action string
		input  map[string]any
	}{
		{"elevenlabs.get_voice", nil},
		{"elevenlabs.text_to_speech", map[string]any{"voiceId": "v1"}},
		{"elevenlabs.create_sound_effect", nil},
	} {
		_, err := executor.Execute(context.Background(), contract.ExecuteRequest{
			ActionID: tc.action, Credentials: credentials, Input: tc.input,
		})
		providertest.AssertRuntimeCode(t, err, "invalid_input")
	}
	_, err := executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID: "elevenlabs.unknown", Credentials: credentials,
	})
	providertest.AssertRuntimeCode(t, err, "action_not_found")
	for _, invalid := range []string{"", "not-json", `{"apiKey":""}`} {
		_, err := executor.Execute(context.Background(), contract.ExecuteRequest{
			ActionID: "elevenlabs.get_voices", Credentials: invalid,
		})
		providertest.AssertRuntimeCode(t, err, "connection_credential_invalid")
	}
	_, err = executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID: "elevenlabs.get_voices", Credentials: credentials,
	})
	providertest.RequireRuntimeStatus(t, err, "provider_error", 502)
	if strings.Contains(err.Error(), "s3cr3t-key") {
		t.Fatalf("secret leaked: %v", err)
	}
}

func TestElevenLabsProxy(t *testing.T) {
	t.Parallel()

	server := providertest.NewProviderTestServer(t, func(w http.ResponseWriter, r *http.Request) {
		_, _ = io.WriteString(w, `{"key":"s3cr3t-key"}`)
	})
	proxy := NewElevenLabsProxy()
	proxy.baseURL = strings.Replace(server.URL, "127.0.0.1", "localhost", 1)
	proxy.forward.Resolve = providertest.PublicResolve

	response, err := proxy.Proxy(providertest.ProxyTestContext(t), contract.ProxyRequest{
		Method: http.MethodGet, Path: "/v1/user", Credentials: `{"apiKey":"s3cr3t-key"}`,
	})
	if err != nil {
		t.Fatalf("proxy: %v", err)
	}
	if strings.Contains(string(response.Body), "s3cr3t-key") {
		t.Fatalf("proxy leaked key: %s", response.Body)
	}
}
