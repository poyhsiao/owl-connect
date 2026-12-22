package ai

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"testing"

	"app/services/contract"
	"app/services/providers/providertest"
)

func TestVoicemakerExecutor(t *testing.T) {
	t.Parallel()

	var authorization string
	var body map[string]any
	server := providertest.NewProviderTestServer(t, func(w http.ResponseWriter, r *http.Request) {
		authorization = r.Header.Get("Authorization")
		_ = json.NewDecoder(r.Body).Decode(&body)
		switch r.URL.Path {
		case "/api/v1/voice/list":
			_, _ = io.WriteString(w, `{"data":{"voices_list":[{"voiceId":"v1"}]}}`)
		case "/api/v1/voice/convert":
			_, _ = io.WriteString(w, `{"path":"https://cdn.example/audio.mp3","usedChars":10,"remainChars":90,"remainKeyChars":1000}`)
		default:
			w.WriteHeader(http.StatusNotFound)
			_, _ = io.WriteString(w, `{"message":"missing"}`)
		}
	})

	executor := NewVoicemakerExecutor()
	executor.client, executor.baseURL = server.Client(), server.URL

	out, err := executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID:    "voicemaker.list_voices",
		Credentials: `{"apiKey":"secret"}`,
		Input:       map[string]any{"language": "en-US"},
	})
	if err != nil {
		t.Fatalf("list_voices: %v", err)
	}
	if authorization != "Bearer secret" || body["language"] != "en-US" {
		t.Fatalf("authorization = %q, body = %#v", authorization, body)
	}
	if voices := out.(map[string]any)["voices"].([]any); len(voices) != 1 {
		t.Fatalf("voices = %#v", voices)
	}

	out, err = executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID:    "voicemaker.generate_tts",
		Credentials: `{"apiKey":"secret"}`,
		Input:       map[string]any{"text": "hello"},
	})
	if err != nil {
		t.Fatalf("generate_tts: %v", err)
	}
	audio := out.(map[string]any)
	if audio["audioUrl"] != "https://cdn.example/audio.mp3" || audio["usedChars"] != float64(10) {
		t.Fatalf("audio = %#v", audio)
	}

	_, err = executor.Execute(context.Background(), contract.ExecuteRequest{ActionID: "voicemaker.list_voices"})
	providertest.AssertRuntimeCode(t, err, "connection_credential_invalid")

	_, err = executor.Execute(context.Background(), contract.ExecuteRequest{ActionID: "voicemaker.unknown", Credentials: `{"apiKey":"secret"}`})
	providertest.AssertRuntimeCode(t, err, "action_not_found")

	errorServer := providertest.NewProviderTestServer(t, func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusUnauthorized)
		_, _ = io.WriteString(w, `{"message":"bad key"}`)
	})
	executor.client, executor.baseURL = errorServer.Client(), errorServer.URL
	_, err = executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID:    "voicemaker.list_voices",
		Credentials: `{"apiKey":"secret"}`,
		Input:       map[string]any{"language": "en-US"},
	})
	providertest.AssertRuntimeCode(t, err, "provider_error")
}
