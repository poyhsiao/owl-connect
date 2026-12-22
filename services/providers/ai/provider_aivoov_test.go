package ai

import (
	"context"
	"io"
	"net/http"
	"net/url"
	"testing"

	"app/services/contract"
	"app/services/providers/providertest"
)

const aivoovTestCredentials = `{"apiKey":"test-key"}`

func newAivoovTestExecutor(t *testing.T, handler http.HandlerFunc) *aivoovExecutor {
	t.Helper()

	server := providertest.NewProviderTestServer(t, handler)
	executor := NewAivoovExecutor()
	executor.client, executor.baseURL = server.Client(), server.URL

	return executor
}

func TestAivoovListVoices(t *testing.T) {
	t.Parallel()

	var gotKey string
	var gotQuery url.Values
	executor := newAivoovTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		gotKey, gotQuery = r.Header.Get("x-api-key"), r.URL.Query()
		if r.URL.Path != "/voices" {
			t.Errorf("path = %q", r.URL.Path)
		}
		_, _ = io.WriteString(w, `[{"voice_id":"v1","name":"Ada","language":"en-US"}]`)
	})

	out, err := executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID:    "aivoov.list_voices",
		Input:       map[string]any{"languageCode": "en-US"},
		Credentials: aivoovTestCredentials,
	})
	if err != nil {
		t.Fatalf("list_voices: %v", err)
	}
	if gotKey != "test-key" || gotQuery.Get("language_code") != "en-US" {
		t.Fatalf("key = %q, query = %#v", gotKey, gotQuery)
	}
	voices := out.([]any)
	if len(voices) != 1 || voices[0].(map[string]any)["voice_id"] != "v1" {
		t.Fatalf("voices = %#v", voices)
	}
}

func TestAivoovCreateAudio(t *testing.T) {
	t.Parallel()

	var gotContentType string
	var gotForm url.Values
	executor := newAivoovTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		gotContentType = r.Header.Get("content-type")
		if r.Method != http.MethodPost || r.URL.Path != "/create" {
			t.Errorf("request = %s %s", r.Method, r.URL.Path)
		}
		raw, _ := io.ReadAll(r.Body)
		gotForm, _ = url.ParseQuery(string(raw))
		_, _ = io.WriteString(w, `{"status":true,"message":"ok","audio":"AAAA"}`)
	})

	out, err := executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID: "aivoov.create_audio",
		Input: map[string]any{"segments": []any{
			map[string]any{"voiceId": "v1", "text": "hello", "pitchRate": "default", "speakingRate": float64(120), "volume": float64(-5)},
			map[string]any{"voiceId": "v2", "text": "world"},
		}},
		Credentials: aivoovTestCredentials,
	})
	if err != nil {
		t.Fatalf("create_audio: %v", err)
	}
	if gotContentType != "application/x-www-form-urlencoded" {
		t.Fatalf("content-type = %q", gotContentType)
	}
	if voices := gotForm["voice_id[]"]; len(voices) != 2 || voices[0] != "v1" || voices[1] != "v2" {
		t.Fatalf("voice ids = %#v", voices)
	}
	if rates := gotForm["transcribe_ssml_spk_rate[]"]; len(rates) != 2 || rates[0] != "120" || rates[1] != "default" {
		t.Fatalf("speaking rates = %#v", rates)
	}
	if volumes := gotForm["transcribe_ssml_volume[]"]; len(volumes) != 2 || volumes[0] != "-5" {
		t.Fatalf("volumes = %#v", volumes)
	}
	payload := out.(map[string]any)
	if payload["status"] != true || payload["audio"] != "AAAA" {
		t.Fatalf("payload = %#v", payload)
	}
}

func TestAivoovInputValidation(t *testing.T) {
	t.Parallel()

	executor := newAivoovTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		t.Errorf("unexpected request %s", r.URL.Path)
	})

	for _, test := range []struct {
		name  string
		input map[string]any
	}{
		{"missing segments", map[string]any{}},
		{"empty segments", map[string]any{"segments": []any{}}},
		{"segment not object", map[string]any{"segments": []any{1}}},
		{"missing voice", map[string]any{"segments": []any{map[string]any{"text": "x"}}}},
		{"missing text", map[string]any{"segments": []any{map[string]any{"voiceId": "v"}}}},
		{"bad ssml control", map[string]any{"segments": []any{map[string]any{"voiceId": "v", "text": "x", "volume": 1.5}}}},
	} {
		t.Run(test.name, func(t *testing.T) {
			t.Parallel()
			_, err := executor.Execute(context.Background(), contract.ExecuteRequest{
				ActionID: "aivoov.create_audio", Input: test.input, Credentials: aivoovTestCredentials,
			})
			providertest.RequireRuntimeStatus(t, err, "invalid_input", http.StatusUnprocessableEntity)
		})
	}
}

func TestAivoovMalformedResponses(t *testing.T) {
	t.Parallel()

	for _, test := range []struct {
		name   string
		action string
		input  map[string]any
		body   string
	}{
		{"invalid json", "aivoov.list_voices", map[string]any{}, `nope`},
		{"empty body", "aivoov.list_voices", map[string]any{}, ``},
		{"create invalid json", "aivoov.create_audio", map[string]any{"segments": []any{map[string]any{"voiceId": "v", "text": "x"}}}, `nope`},
	} {
		t.Run(test.name, func(t *testing.T) {
			t.Parallel()
			executor := newAivoovTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
				_, _ = io.WriteString(w, test.body)
			})
			_, err := executor.Execute(context.Background(), contract.ExecuteRequest{
				ActionID: test.action, Input: test.input, Credentials: aivoovTestCredentials,
			})
			providertest.RequireRuntimeStatus(t, err, "provider_error", http.StatusBadGateway)
		})
	}
}

func TestAivoovUpstreamErrors(t *testing.T) {
	t.Parallel()

	for _, test := range []struct {
		name   string
		status int
		body   string
		code   string
		want   int
	}{
		{"rate limited", http.StatusTooManyRequests, `{"message":"slow down"}`, "rate_limited", 429},
		{"unauthorized", http.StatusUnauthorized, `{"message":"bad key"}`, "provider_error", 502},
		{"bad request", http.StatusBadRequest, `{"error":"bad voice"}`, "provider_error", 400},
		{"not found", http.StatusNotFound, `plain`, "provider_error", 400},
		{"server error", http.StatusInternalServerError, ``, "provider_error", 502},
	} {
		t.Run(test.name, func(t *testing.T) {
			t.Parallel()
			executor := newAivoovTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
				w.WriteHeader(test.status)
				_, _ = io.WriteString(w, test.body)
			})
			_, err := executor.Execute(context.Background(), contract.ExecuteRequest{
				ActionID: "aivoov.list_voices", Credentials: aivoovTestCredentials,
			})
			providertest.RequireRuntimeStatus(t, err, test.code, test.want)
		})
	}
}

func TestAivoovCredentialErrors(t *testing.T) {
	t.Parallel()

	executor := newAivoovTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		t.Errorf("unexpected request %s", r.URL.Path)
	})

	for _, credentials := range []string{"", "not json", `{"apiKey":" "}`} {
		_, err := executor.Execute(context.Background(), contract.ExecuteRequest{
			ActionID: "aivoov.list_voices", Credentials: credentials,
		})
		providertest.RequireRuntimeStatus(t, err, "connection_credential_invalid", http.StatusUnprocessableEntity)
	}
}

func TestAivoovUnknownAction(t *testing.T) {
	t.Parallel()

	executor := NewAivoovExecutor()
	_, err := executor.Execute(context.Background(), contract.ExecuteRequest{ActionID: "aivoov.nope"})
	providertest.RequireRuntimeStatus(t, err, "action_not_found", http.StatusNotFound)
}
