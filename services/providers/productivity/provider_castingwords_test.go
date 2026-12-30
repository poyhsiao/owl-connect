package productivity

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"testing"

	"app/services/contract"
	"app/services/providers/providertest"
)

func allowPrivateTestContext(ctx context.Context) context.Context {
	return contract.WithNetworkPolicy(ctx, contract.NetworkPolicy{AllowPrivateNetwork: true})
}

func castingwordsTestExecutor(t *testing.T, handler http.HandlerFunc) *castingwordsExecutor {
	t.Helper()
	server := providertest.NewProviderTestServer(t, handler)
	executor := NewCastingWordsExecutor()
	executor.client = server.Client()
	executor.baseURL = server.URL

	return executor
}

func castingwordsExecute(executor *castingwordsExecutor, action string, input map[string]any, credentials string) (any, error) {
	return executor.Execute(allowPrivateTestContext(context.Background()), contract.ExecuteRequest{ActionID: action, Input: input, Credentials: credentials})
}

func TestCastingWordsExecutorPrepayBalance(t *testing.T) {
	t.Parallel()
	executor := castingwordsTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/prepay_balance" || r.URL.Query().Get("api_key") != "secret" {
			t.Errorf("request = %s", r.URL)
		}
		_, _ = io.WriteString(w, `{"balance":"12.50"}`)
	})

	out, err := castingwordsExecute(executor, "castingwords.get_prepay_balance", nil, `{"apiKey":"secret"}`)
	if err != nil {
		t.Fatalf("execute: %v", err)
	}
	result, _ := out.(map[string]any)
	if result["balance"] != "12.50" {
		t.Fatalf("result = %#v", result)
	}
}

func TestCastingWordsExecutorSubmitTranscription(t *testing.T) {
	t.Parallel()
	executor := castingwordsTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodPost || r.URL.Path != "/order_url" {
			t.Errorf("request = %s %s", r.Method, r.URL)
		}
		var body map[string]any
		_ = json.NewDecoder(r.Body).Decode(&body)
		if body["api_key"] != "secret" || body["url"] != "https://example.com/a.mp3" {
			t.Errorf("body = %#v", body)
		}
		_, _ = io.WriteString(w, `{"order":"o1","audiofiles":[123],"message":"ok"}`)
	})

	out, err := castingwordsExecute(executor, "castingwords.submit_transcription", map[string]any{
		"mediaUrl": "https://example.com/a.mp3", "serviceTier": "TRANS2",
	}, `{"apiKey":"secret"}`)
	if err != nil {
		t.Fatalf("execute: %v", err)
	}
	result, _ := out.(map[string]any)
	if result["orderId"] != "o1" || result["audiofileId"] != 123 || result["message"] != "ok" {
		t.Fatalf("result = %#v", result)
	}
}

func TestCastingWordsExecutorTranscriptionStatus(t *testing.T) {
	t.Parallel()
	executor := castingwordsTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/audiofile/7" {
			t.Errorf("path = %s", r.URL.Path)
		}
		_, _ = io.WriteString(w, `{"audiofile":{"id":7,"statename":"Transcribing"}}`)
	})

	out, err := castingwordsExecute(executor, "castingwords.get_transcription_status", map[string]any{"audiofileId": 7}, `{"apiKey":"secret"}`)
	if err != nil {
		t.Fatalf("execute: %v", err)
	}
	result, _ := out.(map[string]any)
	if result["status"] != "running" || result["providerStatus"] != "Transcribing" {
		t.Fatalf("result = %#v", result)
	}
}

func TestCastingWordsExecutorInvalidInput(t *testing.T) {
	t.Parallel()
	executor := castingwordsTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		t.Errorf("unexpected upstream call")
	})

	for _, test := range []struct {
		action string
		input  map[string]any
	}{
		{"castingwords.get_transcription_status", map[string]any{}},
		{"castingwords.get_transcription_status", map[string]any{"audiofileId": 0}},
		{"castingwords.get_transcript", map[string]any{}},
		{"castingwords.submit_transcription", map[string]any{"serviceTier": "TRANS2"}},
		{"castingwords.submit_transcription", map[string]any{"mediaUrl": "https://example.com/a.mp3"}},
	} {
		_, err := castingwordsExecute(executor, test.action, test.input, `{"apiKey":"secret"}`)
		providertest.AssertRuntimeCode(t, err, "invalid_input")
	}

	_, err := castingwordsExecute(executor, "castingwords.unknown", nil, `{"apiKey":"secret"}`)
	providertest.AssertRuntimeCode(t, err, "action_not_found")
}

func TestCastingWordsRejectsPrivateMediaURL(t *testing.T) {
	t.Parallel()

	var reachedUpstream bool
	executor := castingwordsTestExecutor(t, func(w http.ResponseWriter, _ *http.Request) {
		reachedUpstream = true
		_, _ = io.WriteString(w, `{"order":"o1","audiofiles":[123],"message":"ok"}`)
	})

	for _, mediaURL := range []string{
		"http://127.0.0.1/internal",
		"http://169.254.169.254/latest/meta-data",
		"http://[::1]/internal",
		"https://user:pass@example.com/a.mp3",
		"file:///etc/passwd",
		"/relative/a.mp3",
	} {
		_, err := executor.Execute(context.Background(), contract.ExecuteRequest{
			ActionID:    "castingwords.submit_transcription",
			Input:       map[string]any{"mediaUrl": mediaURL, "serviceTier": "TRANS2"},
			Credentials: `{"apiKey":"secret"}`,
		})
		providertest.AssertRuntimeCode(t, err, "invalid_input")
	}
	if reachedUpstream {
		t.Fatal("invalid mediaUrl reached CastingWords")
	}
}

func TestCastingWordsRejectsUnsupportedSKUs(t *testing.T) {
	t.Parallel()

	executor := castingwordsTestExecutor(t, func(w http.ResponseWriter, _ *http.Request) {
		t.Errorf("unexpected upstream call")
	})

	for _, input := range []map[string]any{
		{"mediaUrl": "https://example.com/a.mp3", "serviceTier": "TRANS99"},
		{"mediaUrl": "https://example.com/a.mp3", "serviceTier": "TRANS2", "addons": []any{"BOGUS"}},
		{"mediaUrl": "https://example.com/a.mp3", "serviceTier": "TRANS2", "addons": []any{123}},
		{"mediaUrl": "https://example.com/a.mp3", "serviceTier": "TRANS2", "addons": []any{}},
	} {
		_, err := castingwordsExecute(executor, "castingwords.submit_transcription", input, `{"apiKey":"secret"}`)
		providertest.AssertRuntimeCode(t, err, "invalid_input")
	}
}

func TestCastingWordsExecutorUpstreamError(t *testing.T) {
	t.Parallel()
	executor := castingwordsTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusInternalServerError)
		_, _ = io.WriteString(w, `{"message":"boom"}`)
	})

	_, err := castingwordsExecute(executor, "castingwords.get_prepay_balance", nil, `{"apiKey":"secret"}`)
	providertest.AssertRuntimeCode(t, err, "provider_error")
}

func TestCastingWordsExecutorCredentialError(t *testing.T) {
	t.Parallel()
	executor := castingwordsTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		t.Errorf("unexpected upstream call")
	})

	for _, credentials := range []string{"", `{}`, `{"apiKey":""}`, `not-json`} {
		_, err := castingwordsExecute(executor, "castingwords.get_prepay_balance", nil, credentials)
		providertest.AssertRuntimeCode(t, err, "connection_credential_invalid")
	}
}
