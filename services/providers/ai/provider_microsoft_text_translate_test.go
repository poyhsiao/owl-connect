package ai

import (
	"context"
	"io"
	"net/http"
	"strings"
	"testing"

	"app/services/contract"
	"app/services/providers/providertest"
)

const microsoftTranslateTestCredentials = `{"apiKey":"azure-secret","region":"eastus"}`

func TestMicrosoftTextTranslateExecutorActions(t *testing.T) {
	t.Parallel()

	var lastRequest *http.Request
	var lastBody string
	status := http.StatusOK
	body := `[]`
	server := providertest.NewProviderTestServer(t, func(w http.ResponseWriter, r *http.Request) {
		lastRequest = r
		raw, _ := io.ReadAll(r.Body)
		lastBody = string(raw)
		w.WriteHeader(status)
		_, _ = io.WriteString(w, body)
	})

	executor := NewMicrosoftTextTranslateExecutor()
	executor.client, executor.baseURL = server.Client(), server.URL
	execute := func(action string, creds string, input map[string]any) (any, error) {
		t.Helper()

		return executor.Execute(context.Background(), contract.ExecuteRequest{
			ActionID:    action,
			Input:       input,
			Credentials: creds,
		})
	}

	status, body = http.StatusOK, `[{"translations":[{"to":"fr","text":"bonjour"}]}]`
	out, err := execute("microsoft_text_translate.translate_text", microsoftTranslateTestCredentials, map[string]any{
		"texts": []any{"hello"}, "to": []any{"fr"},
	})
	if err != nil {
		t.Fatalf("translate_text: %v", err)
	}
	if lastRequest.Method != http.MethodPost || lastRequest.URL.Path != "/translate" || lastRequest.URL.Query().Get("api-version") != "3.0" {
		t.Fatalf("translate_text = %s %s %s", lastRequest.Method, lastRequest.URL.Path, lastRequest.URL.RawQuery)
	}
	if lastRequest.Header.Get("Ocp-Apim-Subscription-Key") != "azure-secret" || lastRequest.Header.Get("Ocp-Apim-Subscription-Region") != "eastus" {
		t.Fatalf("translate_text headers = %#v", lastRequest.Header)
	}
	if lastBody != `[{"Text":"hello"}]` {
		t.Fatalf("translate_text body = %s", lastBody)
	}
	if len(out.(map[string]any)["results"].([]any)) != 1 {
		t.Fatalf("translate_text = %#v", out)
	}

	status, body = http.StatusOK, `[{"language":"en","score":0.99}]`
	if _, err := execute("microsoft_text_translate.detect_language", microsoftTranslateTestCredentials, map[string]any{"texts": []any{"hello"}}); err != nil {
		t.Fatalf("detect_language: %v", err)
	}
	if lastRequest.URL.Path != "/detect" {
		t.Fatalf("detect_language path = %s", lastRequest.URL.Path)
	}

	status, body = http.StatusOK, `[{"text":"konnichiwa"}]`
	if _, err := execute("microsoft_text_translate.transliterate_text", microsoftTranslateTestCredentials, map[string]any{
		"texts": []any{"hello"}, "language": "ja", "fromScript": "Latn", "toScript": "Jpan",
	}); err != nil {
		t.Fatalf("transliterate_text: %v", err)
	}
	if lastRequest.URL.Path != "/transliterate" || lastRequest.URL.Query().Get("fromScript") != "Latn" {
		t.Fatalf("transliterate_text = %s %s", lastRequest.URL.Path, lastRequest.URL.RawQuery)
	}

	status, body = http.StatusOK, `[{"sentLen":[5]}]`
	if _, err := execute("microsoft_text_translate.break_sentences", microsoftTranslateTestCredentials, map[string]any{"texts": []any{"hello"}}); err != nil {
		t.Fatalf("break_sentences: %v", err)
	}
	if lastRequest.URL.Path != "/breaksentence" {
		t.Fatalf("break_sentences path = %s", lastRequest.URL.Path)
	}

	status, body = http.StatusOK, `[{"translations":[]}]`
	if _, err := execute("microsoft_text_translate.dictionary_lookup", microsoftTranslateTestCredentials, map[string]any{
		"texts": []any{"hello"}, "from": "en", "to": "fr",
	}); err != nil {
		t.Fatalf("dictionary_lookup: %v", err)
	}
	if lastRequest.URL.Path != "/dictionary/lookup" {
		t.Fatalf("dictionary_lookup path = %s", lastRequest.URL.Path)
	}

	status, body = http.StatusOK, `[{"examples":[]}]`
	if _, err := execute("microsoft_text_translate.dictionary_examples", microsoftTranslateTestCredentials, map[string]any{
		"entries": []any{map[string]any{"sourceText": "hello", "translationText": "bonjour"}}, "from": "en", "to": "fr",
	}); err != nil {
		t.Fatalf("dictionary_examples: %v", err)
	}
	if lastRequest.URL.Path != "/dictionary/examples" || !strings.Contains(lastBody, `"Text":"hello"`) {
		t.Fatalf("dictionary_examples = %s %s", lastRequest.URL.Path, lastBody)
	}

	status, body = http.StatusOK, `{"translation":{"languages":{}}}`
	if _, err := execute("microsoft_text_translate.get_languages", microsoftTranslateTestCredentials, map[string]any{"scopes": []any{"translation"}}); err != nil {
		t.Fatalf("get_languages: %v", err)
	}
	if lastRequest.Method != http.MethodGet || lastRequest.URL.Path != "/languages" || lastRequest.URL.Query().Get("scope") != "translation" {
		t.Fatalf("get_languages = %s %s %s", lastRequest.Method, lastRequest.URL.Path, lastRequest.URL.RawQuery)
	}

	status, body = http.StatusUnauthorized, `{"error":{"message":"bad key azure-secret"}}`
	_, err = execute("microsoft_text_translate.detect_language", microsoftTranslateTestCredentials, map[string]any{"texts": []any{"hi"}})
	providertest.RequireRuntimeStatus(t, err, "provider_error", http.StatusBadGateway)
	if strings.Contains(err.Error(), "azure-secret") {
		t.Fatalf("secret leaked: %v", err)
	}
	status, body = http.StatusTooManyRequests, `{"error":{"message":"slow"}}`
	_, err = execute("microsoft_text_translate.detect_language", microsoftTranslateTestCredentials, map[string]any{"texts": []any{"hi"}})
	providertest.AssertRuntimeCode(t, err, "rate_limited")
	_, err = execute("microsoft_text_translate.detect_language", `{}`, nil)
	providertest.AssertRuntimeCode(t, err, "connection_credential_invalid")
	_, err = execute("microsoft_text_translate.translate_text", microsoftTranslateTestCredentials, nil)
	providertest.AssertRuntimeCode(t, err, "invalid_input")
	_, err = execute("microsoft_text_translate.transliterate_text", microsoftTranslateTestCredentials, map[string]any{"texts": []any{"hi"}})
	providertest.AssertRuntimeCode(t, err, "invalid_input")
}
