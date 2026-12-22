package knowledge

import (
	"context"
	"errors"
	"io"
	"net/http"
	"net/url"
	"testing"

	"app/services/contract"
	"app/services/providers/providertest"
)

func collegiateTestExecutor(t *testing.T, handler http.HandlerFunc) *collegiateExecutor {
	t.Helper()

	server := providertest.NewProviderTestServer(t, handler)
	executor := NewCollegiateExecutor()
	executor.client, executor.baseURL = server.Client(), server.URL

	return executor
}

func collegiateExecute(executor *collegiateExecutor, input map[string]any, credentials string) (any, error) {
	return executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID:    "collegiate.lookup_word",
		Input:       input,
		Credentials: credentials,
	})
}

func TestCollegiateExecutorLookup(t *testing.T) {
	t.Parallel()
	var lastQuery url.Values
	executor := collegiateTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/test word" {
			t.Errorf("path = %s", r.URL.Path)
		}
		lastQuery = r.URL.Query()
		_, _ = io.WriteString(w, `[
			{"meta":{"id":"test","sounds":[{"audio":"test0001"}]},"artid":"abc","tableid":"t1"},
			{"meta":{"id":"other"},"artid":"xyz","page_url":"https://kept"},
			"suggestion-one",
			"suggestion-two"
		]`)
	})

	out, err := collegiateExecute(executor, map[string]any{"term": "test word"}, `{"apiKey":"secret"}`)
	if err != nil {
		t.Fatalf("execute: %v", err)
	}
	if lastQuery.Get("key") != "secret" {
		t.Fatalf("query = %v", lastQuery)
	}
	result, ok := out.(map[string]any)
	if !ok {
		t.Fatalf("output = %#v", out)
	}
	if result["query"] != "test word" {
		t.Fatalf("query = %#v", result["query"])
	}
	entries, _ := result["entries"].([]any)
	if len(entries) != 2 {
		t.Fatalf("entries = %#v", result["entries"])
	}
	first, _ := entries[0].(map[string]any)
	if first["image_url"] != collegiateIllustrationImageBaseURL+"/abc.gif" {
		t.Fatalf("image_url = %#v", first["image_url"])
	}
	if first["page_url"] != collegiateIllustrationPageBaseURL+"/abc.htm" {
		t.Fatalf("page_url = %#v", first["page_url"])
	}
	meta, _ := first["meta"].(map[string]any)
	sounds, _ := meta["sounds"].([]any)
	sound, _ := sounds[0].(map[string]any)
	if sound["audio_url"] != collegiateAudioBaseURL+"/t/test0001.mp3" {
		t.Fatalf("audio_url = %#v", sound["audio_url"])
	}
	second, _ := entries[1].(map[string]any)
	if second["page_url"] != "https://kept" {
		t.Fatalf("page_url = %#v", second["page_url"])
	}
	suggestions, _ := result["suggestions"].([]any)
	if len(suggestions) != 2 || suggestions[0] != "suggestion-one" {
		t.Fatalf("suggestions = %#v", result["suggestions"])
	}
}

func TestCollegiateExecutorAudioSubdirectory(t *testing.T) {
	t.Parallel()
	tests := map[string]string{
		"bixabc": "bix",
		"gg123":  "gg",
		"cat":    "c",
		"Cow":    "c",
		"123":    "number",
	}
	for audio, want := range tests {
		if got := collegiateAudioSubdirectory(audio); got != want {
			t.Fatalf("collegiateAudioSubdirectory(%q) = %q, want %q", audio, got, want)
		}
	}
}

func TestCollegiateExecutorInputValidation(t *testing.T) {
	t.Parallel()
	executor := collegiateTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		t.Errorf("unexpected upstream call")
	})

	for _, input := range []map[string]any{{}, {"term": ""}, {"term": 42}} {
		_, err := collegiateExecute(executor, input, `{"apiKey":"secret"}`)
		providertest.AssertRuntimeCode(t, err, "invalid_input")
	}

	_, err := executor.Execute(context.Background(), contract.ExecuteRequest{ActionID: "collegiate.unknown"})
	providertest.AssertRuntimeCode(t, err, "action_not_found")
}

func TestCollegiateExecutorUpstreamErrors(t *testing.T) {
	t.Parallel()
	tests := []struct {
		name   string
		status int
		body   string
		code   string
	}{
		{"rate limited", http.StatusTooManyRequests, `{"message":"slow down"}`, "rate_limited"},
		{"unauthorized", http.StatusUnauthorized, `{"message":"bad key"}`, "provider_error"},
		{"bad request", http.StatusBadRequest, `{"message":"bad term"}`, "provider_error"},
		{"server error", http.StatusInternalServerError, ``, "provider_error"},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			t.Parallel()
			executor := collegiateTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
				w.WriteHeader(test.status)
				_, _ = io.WriteString(w, test.body)
			})

			_, err := collegiateExecute(executor, map[string]any{"term": "test"}, `{"apiKey":"secret"}`)
			providertest.AssertRuntimeCode(t, err, test.code)
		})
	}
}

func TestCollegiateExecutorInvalidResponses(t *testing.T) {
	t.Parallel()
	for name, body := range map[string]string{
		"non-json": `not json`,
		"object":   `{"a":1}`,
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			executor := collegiateTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
				_, _ = io.WriteString(w, body)
			})

			_, err := collegiateExecute(executor, map[string]any{"term": "test"}, `{"apiKey":"secret"}`)
			providertest.AssertRuntimeCode(t, err, "provider_error")
		})
	}
}

func TestCollegiateExecutorCredentialValidation(t *testing.T) {
	t.Parallel()
	executor := collegiateTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		t.Errorf("unexpected upstream call")
	})

	for _, credentials := range []string{"", "not-json", `{}`, `{"apiKey":"  "}`} {
		_, err := collegiateExecute(executor, map[string]any{"term": "test"}, credentials)
		var runtimeError *contract.RuntimeError
		if !errors.As(err, &runtimeError) || runtimeError.Code != "connection_credential_invalid" || runtimeError.Status != http.StatusUnprocessableEntity {
			t.Fatalf("credentials %q: error = %v, want connection_credential_invalid/422", credentials, err)
		}
	}
}
