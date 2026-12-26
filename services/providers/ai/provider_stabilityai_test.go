package ai

import (
	"context"
	"net/http"
	"strings"
	"testing"

	"app/models"
	"app/services/contract"
	"app/services/providers/providertest"
)

const stabilityAITestCredentials = `{"apiKey":"stability-secret"}`

func newStabilityAITestExecutor(t *testing.T, handler http.HandlerFunc, stored *[]byte) *stabilityAIExecutor {
	t.Helper()
	server := providertest.NewProviderTestServer(t, handler)
	executor := NewStabilityAIExecutor(nil)
	executor.client, executor.baseURL = server.Client(), server.URL
	executor.upload = func(_ context.Context, _ *models.RuntimeToken, _ string, body []byte, _ string) (*models.FileRecord, error) {
		*stored = append([]byte(nil), body...)
		return &models.FileRecord{ID: 42, Filename: "stabilityai-text-to-audio.mp3", Size: int64(len(body))}, nil
	}
	return executor
}

func TestStabilityAITextToAudio(t *testing.T) {
	t.Parallel()
	var stored []byte
	executor := newStabilityAITestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodPost || r.URL.Path != stabilityAITextToAudioPath {
			t.Errorf("request = %s %s", r.Method, r.URL.RequestURI())
		}
		if r.Header.Get("authorization") != "Bearer stability-secret" {
			t.Errorf("authorization = %q", r.Header.Get("authorization"))
		}
		if err := r.ParseMultipartForm(1 << 20); err != nil {
			t.Errorf("ParseMultipartForm: %v", err)
		} else if r.FormValue("prompt") != "a calm melody" || r.FormValue("steps") != "40" {
			t.Errorf("form = %v", r.MultipartForm.Value)
		}
		w.Header().Set("content-type", "audio/mpeg")
		w.Header().Set("seed", "123")
		w.Header().Set("finish-reason", "SUCCESS")
		_, _ = w.Write([]byte("audio-bytes"))
	}, &stored)
	out, err := executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID: "stabilityai.text_to_audio", Credentials: stabilityAITestCredentials,
		Input: map[string]any{"prompt": "a calm melody", "steps": 40},
	})
	if err != nil {
		t.Fatalf("Execute: %v", err)
	}
	result := out.(map[string]any)
	if string(stored) != "audio-bytes" {
		t.Fatalf("stored = %q, want audio-bytes", stored)
	}
	file := result["file"].(map[string]any)
	if file["fileId"] != "42" || result["seed"] != 123 || result["finishReason"] != "SUCCESS" {
		t.Fatalf("output = %v", out)
	}
}

func TestStabilityAIValidationAndErrors(t *testing.T) {
	t.Parallel()
	var stored []byte
	executor := newStabilityAITestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusUnauthorized)
		_, _ = w.Write([]byte(`{"message":"stability-secret rejected"}`))
	}, &stored)
	_, err := executor.Execute(context.Background(), contract.ExecuteRequest{ActionID: "stabilityai.text_to_audio", Credentials: `bad`})
	providertest.AssertRuntimeCode(t, err, contract.ErrCredentialInvalid.Code)
	_, err = executor.Execute(context.Background(), contract.ExecuteRequest{ActionID: "stabilityai.text_to_audio", Credentials: stabilityAITestCredentials})
	providertest.AssertRuntimeCode(t, err, contract.ErrInvalidInput.Code)
	_, err = executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID: "stabilityai.text_to_audio", Credentials: stabilityAITestCredentials,
		Input: map[string]any{"prompt": "a tune", "steps": 5},
	})
	providertest.AssertRuntimeCode(t, err, contract.ErrInvalidInput.Code)
	_, err = executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID: "stabilityai.text_to_audio", Credentials: stabilityAITestCredentials,
		Input: map[string]any{"prompt": "a tune"},
	})
	if err == nil || strings.Contains(err.Error(), "stability-secret") || !strings.Contains(err.Error(), "[REDACTED]") {
		t.Fatalf("expected redacted upstream error, got %v", err)
	}
	_, err = executor.Execute(context.Background(), contract.ExecuteRequest{ActionID: "stabilityai.unknown", Credentials: stabilityAITestCredentials})
	providertest.AssertRuntimeCode(t, err, contract.ErrActionNotFound.Code)
}
