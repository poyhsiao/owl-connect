package ai

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"strings"
	"testing"

	"app/services/contract"
	"app/services/providers/providertest"
)

const groqcloudTestCredentials = `{"apiKey":"gsk_secret_token"}`

func newGroqcloudTestExecutor(t *testing.T, handler http.HandlerFunc) *groqcloudExecutor {
	t.Helper()

	server := providertest.NewProviderTestServer(t, handler)
	executor := NewGroqcloudExecutor()
	executor.client, executor.baseURL = server.Client(), server.URL

	return executor
}

func TestGroqcloudListModelsAndGetModel(t *testing.T) {
	t.Parallel()

	var paths []string
	executor := newGroqcloudTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		paths = append(paths, r.Method+" "+r.URL.EscapedPath())
		if r.Header.Get("Authorization") != "Bearer gsk_secret_token" {
			t.Errorf("authorization = %q", r.Header.Get("Authorization"))
		}
		_, _ = io.WriteString(w, `{"object":"list","data":[{"id":"llama3"}]}`)
	})

	out, err := executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID:    "groqcloud.list_models",
		Credentials: groqcloudTestCredentials,
	})
	if err != nil {
		t.Fatalf("list_models: %v", err)
	}
	if record, ok := out.(map[string]any); !ok || record["object"] != "list" {
		t.Fatalf("list_models output = %#v", out)
	}

	out, err = executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID:    "groqcloud.get_model",
		Credentials: groqcloudTestCredentials,
		Input:       map[string]any{"model": "llama 3/70b"},
	})
	if err != nil {
		t.Fatalf("get_model: %v", err)
	}
	if record, ok := out.(map[string]any); !ok || record["object"] != "list" {
		t.Fatalf("get_model output = %#v", out)
	}
	if len(paths) != 2 || paths[0] != "GET /models" || paths[1] != "GET /models/llama%203%2F70b" {
		t.Fatalf("paths = %#v", paths)
	}
}

func TestGroqcloudCreateChatCompletion(t *testing.T) {
	t.Parallel()

	var body map[string]any
	executor := newGroqcloudTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodPost || r.URL.Path != "/chat/completions" {
			t.Errorf("request = %s %s", r.Method, r.URL.Path)
		}
		_ = json.NewDecoder(r.Body).Decode(&body)
		_, _ = io.WriteString(w, `{"id":"chatcmpl_1","choices":[]}`)
	})

	out, err := executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID:    "groqcloud.create_chat_completion",
		Credentials: groqcloudTestCredentials,
		Input: map[string]any{
			"model":    "llama-3.1-8b-instant",
			"messages": []any{map[string]any{"role": "user", "content": "hi"}},
		},
	})
	if err != nil {
		t.Fatalf("create_chat_completion: %v", err)
	}
	if body["model"] != "llama-3.1-8b-instant" {
		t.Fatalf("body = %#v", body)
	}
	if record, ok := out.(map[string]any); !ok || record["id"] != "chatcmpl_1" {
		t.Fatalf("output = %#v", out)
	}

	_, err = executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID:    "groqcloud.create_chat_completion",
		Credentials: groqcloudTestCredentials,
		Input:       map[string]any{"stream": true},
	})
	providertest.AssertRuntimeCode(t, err, contract.ErrInvalidInput.Code)
}

func TestGroqcloudAudioTranscription(t *testing.T) {
	t.Parallel()

	var gotContentType, gotField, gotFileName, gotPayload string
	executor := newGroqcloudTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/audio/transcriptions" {
			t.Errorf("path = %s", r.URL.Path)
		}
		gotContentType = r.Header.Get("Content-Type")
		if err := r.ParseMultipartForm(1 << 20); err != nil {
			t.Errorf("parse multipart: %v", err)
		}
		gotField = r.FormValue("model")
		file, header, err := r.FormFile("file")
		if err == nil {
			defer file.Close()
			gotFileName = header.Filename
			data, _ := io.ReadAll(file)
			gotPayload = string(data)
		}
		_, _ = io.WriteString(w, `{"text":"hello"}`)
	})

	out, err := executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID:    "groqcloud.create_audio_transcription",
		Credentials: groqcloudTestCredentials,
		Input: map[string]any{
			"model": "whisper-large-v3",
			"file": map[string]any{
				"name":           "audio.mp3",
				"content_base64": "aGVsbG8=",
			},
		},
	})
	if err != nil {
		t.Fatalf("create_audio_transcription: %v", err)
	}
	if !strings.HasPrefix(gotContentType, "multipart/form-data;") || gotField != "whisper-large-v3" ||
		gotFileName != "audio.mp3" || gotPayload != "hello" {
		t.Fatalf("multipart = %q %q %q %q", gotContentType, gotField, gotFileName, gotPayload)
	}
	if record, ok := out.(map[string]any); !ok || record["text"] != "hello" {
		t.Fatalf("output = %#v", out)
	}
}

func TestGroqcloudCredentialAndUpstreamErrors(t *testing.T) {
	t.Parallel()

	executor := newGroqcloudTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusUnauthorized)
		_, _ = io.WriteString(w, `{"error":{"message":"invalid key gsk_secret_token"}}`)
	})

	for _, credentials := range []string{"", "not-json", `{"apiKey":""}`} {
		_, err := executor.Execute(context.Background(), contract.ExecuteRequest{
			ActionID: "groqcloud.list_models", Credentials: credentials,
		})
		providertest.RequireRuntimeStatus(t, err, contract.ErrCredentialInvalid.Code, http.StatusUnprocessableEntity)
	}
	_, err := executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID: "groqcloud.list_models", Credentials: groqcloudTestCredentials,
	})
	var runtimeError *contract.RuntimeError
	providertest.RequireRuntimeStatus(t, err, "provider_error", http.StatusBadGateway)
	if !errors.As(err, &runtimeError) || !strings.Contains(runtimeError.Message, "[REDACTED]") ||
		strings.Contains(runtimeError.Message, "gsk_secret_token") {
		t.Fatalf("error leaked secret: %v", err)
	}

	_, err = executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID: "groqcloud.does_not_exist", Credentials: groqcloudTestCredentials,
	})
	providertest.AssertRuntimeCode(t, err, contract.ErrActionNotFound.Code)
}
