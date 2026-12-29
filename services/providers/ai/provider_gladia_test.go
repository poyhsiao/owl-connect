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

func newGladiaTestExecutor(t *testing.T, handler http.HandlerFunc) (*gladiaExecutor, string) {
	t.Helper()

	server := providertest.NewProviderTestServer(t, handler)
	executor := NewGladiaExecutor(func(_ context.Context, _ *models.RuntimeToken, filename string, body []byte, mimeType string) (*models.FileRecord, error) {
		record := &models.FileRecord{}
		record.ID = 42
		return record, nil
	})
	executor.client = server.Client()
	executor.baseURL = server.URL

	return executor, `{"apiKey":"test-key"}`
}

func TestGladiaActions(t *testing.T) {
	t.Parallel()

	var gotKey, gotPath, gotContentType, gotBody string
	executor, credentials := newGladiaTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		gotKey, gotPath, gotContentType = r.Header.Get("x-gladia-key"), r.URL.Path, r.Header.Get("Content-Type")
		raw, _ := io.ReadAll(r.Body)
		gotBody = string(raw)
		switch {
		case r.URL.Path == "/v2/upload":
			_, _ = w.Write([]byte(`{"audio_url":"https://audio.example/a.wav","audio_metadata":{"duration":3}}`))
		case r.Method == http.MethodPost && r.URL.Path == "/v2/pre-recorded":
			_, _ = w.Write([]byte(`{"id":"job-1","result_url":"https://result.example/1"}`))
		case r.URL.Path == "/v2/pre-recorded/job-1/file":
			w.Header().Set("Content-Type", "audio/wav")
			_, _ = w.Write([]byte("RIFFdata"))
		default:
			_, _ = w.Write([]byte(`{"id":"job-1","status":"done"}`))
		}
	})

	uploadOut, err := executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID: "gladia.upload_file",
		Input: map[string]any{
			"contentBase64": base64.StdEncoding.EncodeToString([]byte("RIFFdata")),
			"fileName":      "sample.wav",
			"mimeType":      "audio/wav",
		},
		Credentials: credentials,
	})
	if err != nil {
		t.Fatalf("upload_file: %v", err)
	}
	if gotKey != "test-key" || gotPath != "/v2/upload" || !strings.HasPrefix(gotContentType, "multipart/form-data") || !strings.Contains(gotBody, "RIFFdata") {
		t.Fatalf("upload: key=%q path=%q type=%q body=%q", gotKey, gotPath, gotContentType, gotBody)
	}
	if uploadOut.(map[string]any)["audioUrl"] != "https://audio.example/a.wav" {
		t.Fatalf("uploadOut = %#v", uploadOut)
	}

	startOut, err := executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID:    "gladia.start_transcription",
		Input:       map[string]any{"audioUrl": "https://audio.example/a.wav", "model": "solaria-2"},
		Credentials: credentials,
	})
	if err != nil {
		t.Fatalf("start_transcription: %v", err)
	}
	if startOut.(map[string]any)["id"] != "job-1" || !strings.Contains(gotBody, `"audio_url":"https://audio.example/a.wav"`) {
		t.Fatalf("startOut = %#v body=%q", startOut, gotBody)
	}

	downloadOut, err := executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID: "gladia.download_transcription_audio", Input: map[string]any{"id": "job-1"}, Credentials: credentials,
	})
	if err != nil {
		t.Fatalf("download_transcription_audio: %v", err)
	}
	if downloadOut.(map[string]any)["mimeType"] != "audio/wav" || downloadOut.(map[string]any)["fileId"] != "42" {
		t.Fatalf("downloadOut = %#v", downloadOut)
	}
}

func TestGladiaValidationCredentialAndUpstreamError(t *testing.T) {
	t.Parallel()

	executor, credentials := newGladiaTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusUnauthorized)
		_, _ = w.Write([]byte(`{"message":"bad key test-key"}`))
	})

	_, err := executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID: "gladia.get_transcription", Input: map[string]any{"id": "job-1"}, Credentials: credentials,
	})
	providertest.RequireRuntimeStatus(t, err, "provider_error", http.StatusBadGateway)
	if strings.Contains(err.Error(), "test-key") || !strings.Contains(err.Error(), "[REDACTED]") {
		t.Fatalf("message = %q", err.Error())
	}
	for _, input := range []map[string]any{
		{"audioUrl": "https://audio.example/a.wav", "model": "unknown"},
		{"contentBase64": "aGVsbG8=", "sourceUrl": "https://example.com/a.wav"},
	} {
		action := "gladia.start_transcription"
		if _, ok := input["sourceUrl"]; ok {
			action = "gladia.upload_file"
		}
		_, err := executor.Execute(context.Background(), contract.ExecuteRequest{ActionID: action, Input: input, Credentials: credentials})
		providertest.AssertRuntimeCode(t, err, "invalid_input")
	}
	for _, creds := range []string{"", "not json", "{\"apiKey\":\" \"}"} {
		_, err := executor.Execute(context.Background(), contract.ExecuteRequest{ActionID: "gladia.list_transcriptions", Credentials: creds})
		providertest.AssertRuntimeCode(t, err, "connection_credential_invalid")
	}
	_, err = executor.Execute(context.Background(), contract.ExecuteRequest{ActionID: "gladia.nope"})
	providertest.AssertRuntimeCode(t, err, "action_not_found")
}
