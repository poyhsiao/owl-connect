package ai

import (
	"context"
	"io"
	"net/http"
	"strings"
	"testing"

	"app/models"
	"app/services/contract"
	"app/services/providers/providertest"
)

func TestKlangioExecutorJobsAndDownloads(t *testing.T) {
	t.Parallel()
	const key = "klangio-secret-123"
	var requests []string
	status := http.StatusOK
	body := `{"job_id":"job-1","creation_date":"2026-01-01","deletion_date":"2026-02-01","status_endpoint_url":"https://api.klang.io/job/job-1/status","gen_midi":true}`
	server := providertest.NewProviderTestServer(t, func(w http.ResponseWriter, r *http.Request) {
		raw, _ := io.ReadAll(r.Body)
		requests = append(requests, r.Method+" "+r.URL.RequestURI()+" "+r.Header.Get("kl-api-key")+" "+string(raw))
		w.WriteHeader(status)
		_, _ = io.WriteString(w, body)
	})

	var uploaded struct {
		filename, mimeType string
		body               []byte
	}
	executor := NewKlangioExecutor(func(_ context.Context, token *models.RuntimeToken, filename string, content []byte, mimeType string) (*models.FileRecord, error) {
		uploaded.filename, uploaded.mimeType, uploaded.body = filename, mimeType, content
		return &models.FileRecord{ID: 77, Filename: filename, Size: int64(len(content))}, nil
	})
	executor.client, executor.baseURL = server.Client(), server.URL
	ctx := context.Background()
	credentials := `{"apiKey":"` + key + `"}`
	file := map[string]any{"contentBase64": "aGVsbG8=", "fileName": "song.mp3", "mimeType": "audio/mpeg"}

	out, err := executor.Execute(ctx, contract.ExecuteRequest{
		ActionID:    "klangio.create_transcription_job",
		Credentials: credentials,
		Input: map[string]any{
			"file": file, "model": "piano", "outputs": []any{"midi", "mxml"},
		},
	})
	if err != nil {
		t.Fatalf("create_transcription_job: %v", err)
	}
	record := out.(map[string]any)
	if record["jobId"] != "job-1" || record["generatedOutputs"].(map[string]any)["midi"] != true {
		t.Fatalf("out = %#v", out)
	}
	if !strings.Contains(requests[0], "POST /transcription?model=piano") ||
		!strings.Contains(requests[0], "klangio-secret-123") || !strings.Contains(requests[0], `name="outputs"`) ||
		!strings.Contains(requests[0], "midi") || !strings.Contains(requests[0], "mxml") {
		t.Fatalf("transcription request = %q", requests[0])
	}
	if !strings.Contains(requests[0], "hello") {
		t.Fatalf("multipart body missing file bytes = %q", requests[0])
	}

	body = `{"status":"completed","error":null}`
	out, err = executor.Execute(ctx, contract.ExecuteRequest{
		ActionID:    "klangio.get_job_status",
		Credentials: credentials,
		Input:       map[string]any{"jobId": "job-1"},
	})
	if err != nil {
		t.Fatalf("get_job_status: %v", err)
	}
	if record := out.(map[string]any); record["status"] != "completed" {
		t.Fatalf("out = %#v", out)
	}

	body = `{"status":"queued"}`
	for _, action := range []string{
		"klangio.create_beat_tracking_job", "klangio.create_chord_recognition_job",
		"klangio.create_chord_recognition_extended_job", "klangio.create_source_separation_job",
		"klangio.create_strum_recognition_job",
	} {
		input := map[string]any{"file": file}
		if strings.Contains(action, "chord") {
			input["vocabulary"] = "full"
		}
		if _, err := executor.Execute(ctx, contract.ExecuteRequest{
			ActionID: action, Credentials: credentials, Input: input,
		}); err != nil {
			t.Fatalf("%s: %v", action, err)
		}
	}

	body = "PK\x03\x04midi-bytes"
	if _, err := executor.Execute(ctx, contract.ExecuteRequest{
		ActionID:    "klangio.download_job_result",
		Credentials: credentials,
		Input:       map[string]any{"jobId": "job-1", "resultType": "midi"},
	}); err != nil {
		t.Fatalf("download_job_result: %v", err)
	}
	if uploaded.filename != "klangio-job-1-midi.mid" || uploaded.mimeType != "audio/midi" ||
		string(uploaded.body) != "PK\x03\x04midi-bytes" {
		t.Fatalf("upload = %#v", uploaded)
	}

	body = "audio-bytes"
	out, err = executor.Execute(ctx, contract.ExecuteRequest{
		ActionID:    "klangio.download_source_separation_audio",
		Credentials: credentials,
		Input:       map[string]any{"jobId": "job-1", "stemType": "vocals"},
	})
	if err != nil {
		t.Fatalf("download_source_separation_audio: %v", err)
	}
	if record := out.(map[string]any); record["file"].(map[string]any)["fileId"] != "77" {
		t.Fatalf("out = %#v", out)
	}
	if !strings.Contains(requests[len(requests)-1], "/job/job-1/audio?stem_type=vocals") {
		t.Fatalf("audio request = %q", requests[len(requests)-1])
	}

	_, err = executor.Execute(ctx, contract.ExecuteRequest{
		ActionID:    "klangio.create_transcription_job",
		Credentials: credentials,
		Input:       map[string]any{"file": map[string]any{}, "model": "invalid"},
	})
	providertest.AssertRuntimeCode(t, err, "invalid_input")
	_, err = executor.Execute(ctx, contract.ExecuteRequest{ActionID: "klangio.get_job_status", Credentials: "{}"})
	providertest.AssertRuntimeCode(t, err, "connection_credential_invalid")
	_, err = executor.Execute(ctx, contract.ExecuteRequest{ActionID: "klangio.unknown", Credentials: credentials})
	providertest.AssertRuntimeCode(t, err, "action_not_found")

	status, body = http.StatusTooManyRequests, `{"detail":"slow down"}`
	_, err = executor.Execute(ctx, contract.ExecuteRequest{
		ActionID: "klangio.get_job_status", Credentials: credentials, Input: map[string]any{"jobId": "job-1"},
	})
	providertest.AssertRuntimeCode(t, err, "rate_limited")

	status, body = http.StatusForbidden, `{"description":"bad `+key+`"}`
	_, err = executor.Execute(ctx, contract.ExecuteRequest{
		ActionID: "klangio.get_job_status", Credentials: credentials, Input: map[string]any{"jobId": "job-1"},
	})
	providertest.AssertRuntimeCode(t, err, "provider_error")
	if err != nil && strings.Contains(err.Error(), key) {
		t.Fatalf("secret leaked: %v", err)
	}
}
