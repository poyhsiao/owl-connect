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

const assemblyaiTestCredentials = `{"apiKey":"test-key"}`

func newAssemblyaiTestExecutor(t *testing.T, handler http.HandlerFunc) *assemblyaiExecutor {
	t.Helper()

	server := providertest.NewProviderTestServer(t, handler)
	executor := NewAssemblyaiExecutor()
	executor.client, executor.baseURL = server.Client(), server.URL

	return executor
}

func TestAssemblyaiCreateTranscript(t *testing.T) {
	t.Parallel()

	var gotMethod, gotPath, gotAuth string
	var gotBody map[string]any
	executor := newAssemblyaiTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		gotMethod, gotPath, gotAuth = r.Method, r.URL.Path, r.Header.Get("Authorization")
		_ = json.NewDecoder(r.Body).Decode(&gotBody)
		_, _ = io.WriteString(w, `{"id":"tr_1","status":"queued","text":null,"confidence":0.9,"extra":"kept"}`)
	})

	out, err := executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID: "assemblyai.create_transcript",
		Input: map[string]any{
			"audioUrl":         "https://example.com/audio.mp3",
			"speakerLabels":    true,
			"speakersExpected": float64(2),
			"languageCode":     "en_us",
		},
		Credentials: assemblyaiTestCredentials,
	})
	if err != nil {
		t.Fatalf("create_transcript: %v", err)
	}
	if gotMethod != http.MethodPost || gotPath != "/transcript" || gotAuth != "test-key" {
		t.Fatalf("request = %s %s auth %q", gotMethod, gotPath, gotAuth)
	}
	if gotBody["audio_url"] != "https://example.com/audio.mp3" || gotBody["speaker_labels"] != true ||
		gotBody["speakers_expected"] != float64(2) || gotBody["language_code"] != "en_us" {
		t.Fatalf("body = %#v", gotBody)
	}
	transcript := out.(map[string]any)["transcript"].(map[string]any)
	if transcript["id"] != "tr_1" || transcript["text"] != nil || transcript["confidence"] != 0.9 ||
		transcript["extra"] != "kept" || transcript["audio_url"] != nil {
		t.Fatalf("transcript = %#v", transcript)
	}
}

func TestAssemblyaiListTranscripts(t *testing.T) {
	t.Parallel()

	var gotQuery string
	executor := newAssemblyaiTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		gotQuery = r.URL.RawQuery
		_, _ = io.WriteString(w, `{"transcripts":[{"id":"tr_1"}],"page_details":{"limit":1,"result_count":1,"next_url":null}}`)
	})

	out, err := executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID:    "assemblyai.list_transcripts",
		Input:       map[string]any{"limit": float64(2), "status": "completed"},
		Credentials: assemblyaiTestCredentials,
	})
	if err != nil {
		t.Fatalf("list_transcripts: %v", err)
	}
	if gotQuery != "limit=2&status=completed" {
		t.Fatalf("query = %q", gotQuery)
	}
	payload := out.(map[string]any)
	transcripts := payload["transcripts"].([]any)
	if len(transcripts) != 1 || transcripts[0].(map[string]any)["id"] != "tr_1" {
		t.Fatalf("transcripts = %#v", transcripts)
	}
	pageDetails := payload["pageDetails"].(map[string]any)
	if pageDetails["limit"] != 1 || pageDetails["next_url"] != nil {
		t.Fatalf("pageDetails = %#v", pageDetails)
	}
}

func TestAssemblyaiInputErrors(t *testing.T) {
	t.Parallel()

	executor := newAssemblyaiTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		t.Errorf("unexpected request %s", r.URL.Path)
	})

	for _, test := range []struct {
		name     string
		actionID string
		input    map[string]any
	}{
		{"missing audio url", "assemblyai.create_transcript", map[string]any{}},
		{"missing transcript id", "assemblyai.get_transcript", map[string]any{}},
		{"non-positive limit", "assemblyai.list_transcripts", map[string]any{"limit": float64(0)}},
	} {
		t.Run(test.name, func(t *testing.T) {
			t.Parallel()
			_, err := executor.Execute(context.Background(), contract.ExecuteRequest{
				ActionID: test.actionID, Input: test.input, Credentials: assemblyaiTestCredentials,
			})
			providertest.AssertRuntimeCode(t, err, "invalid_input")
		})
	}
}

func TestAssemblyaiUpstreamErrors(t *testing.T) {
	t.Parallel()

	executor := newAssemblyaiTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusBadRequest)
		_, _ = io.WriteString(w, `{"error":"transcript id is invalid"}`)
	})

	_, err := executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID: "assemblyai.get_transcript", Input: map[string]any{"transcriptId": "nope"}, Credentials: assemblyaiTestCredentials,
	})
	providertest.RequireRuntimeStatus(t, err, "provider_error", http.StatusBadRequest)
	if got := err.Error(); got != "transcript id is invalid" {
		t.Fatalf("message = %q", got)
	}
}

func TestAssemblyaiCredentialErrors(t *testing.T) {
	t.Parallel()

	executor := newAssemblyaiTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		t.Errorf("unexpected request %s", r.URL.Path)
	})

	for _, credentials := range []string{"", "not json", `{"apiKey":" "}`} {
		_, err := executor.Execute(context.Background(), contract.ExecuteRequest{
			ActionID: "assemblyai.get_transcript", Input: map[string]any{"transcriptId": "tr_1"}, Credentials: credentials,
		})
		providertest.RequireRuntimeStatus(t, err, "connection_credential_invalid", http.StatusUnprocessableEntity)
	}
}
