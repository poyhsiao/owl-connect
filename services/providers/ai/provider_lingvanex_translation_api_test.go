package ai

import (
	"app/services/contract"
	"app/services/providers/providertest"
	"context"
	"io"
	"net/http"
	"net/url"
	"testing"
)

func lingvanexTestExecutor(t *testing.T, handler http.HandlerFunc) *lingvanexTranslationAPIExecutor {
	t.Helper()

	server := providertest.NewProviderTestServer(t, handler)
	executor := NewLingvanexTranslationAPIExecutor()
	executor.client, executor.baseURL = server.Client(), server.URL

	return executor
}

func TestLingvanexExecutorTranslateSendsRepeatedQuery(t *testing.T) {
	t.Parallel()
	var lastMethod, lastPath string
	var lastQuery url.Values
	executor := lingvanexTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		lastMethod, lastPath, lastQuery = r.Method, r.URL.Path, r.URL.Query()
		_, _ = io.WriteString(w, `{"err":null,"data":{"translations":[{"translatedText":"你好","detectedSourceLanguage":"en","model":"x"}]}}`)
	})

	out, err := executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID:    "lingvanex_translation_api.translate_text",
		Input:       map[string]any{"q": []any{"hello", "world"}, "target": "zh-TW", "source": "en"},
		Credentials: `{"apiKey":"secret"}`,
	})
	if err != nil {
		t.Fatalf("execute: %v", err)
	}
	if lastMethod != http.MethodPost || lastPath != "/language/translate/v2" {
		t.Fatalf("request = %s %s", lastMethod, lastPath)
	}
	if got := lastQuery["q"]; len(got) != 2 || got[0] != "hello" || got[1] != "world" {
		t.Fatalf("q = %#v", got)
	}
	if lastQuery.Get("key") != "secret" || lastQuery.Get("target") != "zh-TW" {
		t.Fatalf("query = %#v", lastQuery)
	}
	translation := out.(map[string]any)["translations"].([]any)[0].(map[string]any)
	if translation["translatedText"] != "你好" || translation["detectedSourceLanguage"] != "en" {
		t.Fatalf("translation = %#v", translation)
	}
}

func TestLingvanexExecutorDetectAndLanguages(t *testing.T) {
	t.Parallel()
	paths := make(map[string]string)
	executor := lingvanexTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		paths[r.URL.Path] = r.Method
		if r.URL.Path == "/language/translate/v2/languages" {
			_, _ = io.WriteString(w, `{"data":{"languages":[{"language":"en","name":"English"}]}}`)
			return
		}
		_, _ = io.WriteString(w, `{"data":{"detections":[[{"language":"en","isReliable":true,"confidence":0.9}]]}}`)
	})

	if _, err := executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID:    "lingvanex_translation_api.detect_language",
		Input:       map[string]any{"q": "hello"},
		Credentials: `{"apiKey":"secret"}`,
	}); err != nil {
		t.Fatalf("detect: %v", err)
	}
	if _, err := executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID:    "lingvanex_translation_api.list_languages",
		Input:       map[string]any{"target": "zh-TW"},
		Credentials: `{"apiKey":"secret"}`,
	}); err != nil {
		t.Fatalf("languages: %v", err)
	}
	if paths["/language/translate/v2/detect"] != http.MethodPost || paths["/language/translate/v2/languages"] != http.MethodGet {
		t.Fatalf("paths = %#v", paths)
	}
}

func TestLingvanexExecutorInputValidation(t *testing.T) {
	t.Parallel()
	executor := lingvanexTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		t.Errorf("unexpected upstream call")
	})

	for _, test := range []struct {
		action string
		input  map[string]any
	}{
		{"lingvanex_translation_api.translate_text", map[string]any{"target": "zh"}},
		{"lingvanex_translation_api.translate_text", map[string]any{"q": []any{}, "target": "zh"}},
		{"lingvanex_translation_api.translate_text", map[string]any{"q": "hi"}},
		{"lingvanex_translation_api.detect_language", map[string]any{}},
		{"lingvanex_translation_api.detect_language", map[string]any{"q": []any{"ok", ""}}},
	} {
		_, err := executor.Execute(context.Background(), contract.ExecuteRequest{
			ActionID:    test.action,
			Input:       test.input,
			Credentials: `{"apiKey":"secret"}`,
		})
		providertest.AssertRuntimeCode(t, err, "invalid_input")
	}

	_, err := executor.Execute(context.Background(), contract.ExecuteRequest{ActionID: "lingvanex_translation_api.unknown", Credentials: `{"apiKey":"secret"}`})
	providertest.AssertRuntimeCode(t, err, "action_not_found")
}

func TestLingvanexExecutorUpstreamErrors(t *testing.T) {
	t.Parallel()
	tests := []struct {
		name   string
		status int
		body   string
		code   string
	}{
		{"rate limited", http.StatusTooManyRequests, `{"message":"quota"}`, "rate_limited"},
		{"bad request", http.StatusBadRequest, `{"message":"bad input"}`, "provider_error"},
		{"server error", http.StatusInternalServerError, `plain failure`, "provider_error"},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			t.Parallel()
			executor := lingvanexTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
				w.WriteHeader(test.status)
				_, _ = io.WriteString(w, test.body)
			})

			_, err := executor.Execute(context.Background(), contract.ExecuteRequest{
				ActionID:    "lingvanex_translation_api.list_languages",
				Credentials: `{"apiKey":"secret"}`,
			})
			providertest.AssertRuntimeCode(t, err, test.code)
		})
	}
}

func TestLingvanexExecutorCredentialValidation(t *testing.T) {
	t.Parallel()
	executor := lingvanexTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		t.Errorf("unexpected upstream call")
	})

	for _, credentials := range []string{"", "not-json", `{}`, `{"apiKey":" "}`} {
		_, err := executor.Execute(context.Background(), contract.ExecuteRequest{
			ActionID:    "lingvanex_translation_api.list_languages",
			Credentials: credentials,
		})
		providertest.AssertRuntimeCode(t, err, "connection_credential_invalid")
	}
}
