package ai

import (
	"context"
	"encoding/json"
	"net/http"
	"strings"
	"testing"

	"app/services/contract"
	"app/services/providers/providertest"
)

const jigsawstackTestCredentials = `{"apiKey":"secret"}`

func newJigsawstackTestExecutor(t *testing.T, handler http.HandlerFunc) *JigsawstackExecutor {
	t.Helper()

	server := providertest.NewProviderTestServer(t, handler)
	return &JigsawstackExecutor{Client: server.Client(), BaseURL: server.URL}
}

func TestJigsawstackActions(t *testing.T) {
	t.Parallel()

	executor := newJigsawstackTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		if got := r.Header.Get("x-api-key"); got != "secret" {
			t.Errorf("x-api-key = %q", got)
		}
		switch r.URL.Path {
		case "/v1/web/search":
			var body map[string]any
			_ = json.NewDecoder(r.Body).Decode(&body)
			if body["query"] != "owl" || body["ai_overview"] != true {
				t.Errorf("body = %#v", body)
			}
			_, _ = w.Write([]byte(`{"success":true,"query":"owl","results":[{"url":"https://example.test"}]}`))
		case "/v1/web/search/suggest":
			if r.URL.Query().Get("query") != "ow" {
				t.Errorf("query = %s", r.URL.RawQuery)
			}
			_, _ = w.Write([]byte(`{"suggestions":["owl"]}`))
		case "/v1/ai/translate":
			_, _ = w.Write([]byte(`{"translated_text":" cats"}`))
		case "/v1/ai/summary":
			_, _ = w.Write([]byte(`{"summary":"short"}`))
		case "/v1/validate/spam_check":
			_, _ = w.Write([]byte(`{"check":false}`))
		case "/v1/validate/profanity":
			_, _ = w.Write([]byte(`{"message":"clean","profanities_found":false}`))
		default:
			t.Errorf("path = %s", r.URL.Path)
			w.WriteHeader(http.StatusNotFound)
		}
	})

	cases := []struct {
		action string
		input  map[string]any
		key    string
	}{
		{"jigsawstack.search_web", map[string]any{"query": "owl", "aiOverview": true}, "results"},
		{"jigsawstack.get_search_suggestions", map[string]any{"query": "ow"}, "suggestions"},
		{"jigsawstack.translate_text", map[string]any{"text": "貓", "targetLanguage": "en"}, "translatedText"},
		{"jigsawstack.summarize_text", map[string]any{"text": "long text"}, "summary"},
		{"jigsawstack.check_spam", map[string]any{"text": "hello"}, "check"},
		{"jigsawstack.check_profanity", map[string]any{"text": "hello"}, "message"},
	}
	for _, test := range cases {
		out, err := executor.Execute(context.Background(), contract.ExecuteRequest{
			ActionID: test.action, Credentials: jigsawstackTestCredentials, Input: test.input,
		})
		if err != nil {
			t.Fatalf("%s: %v", test.action, err)
		}
		record, ok := out.(map[string]any)
		if !ok || record[test.key] == nil {
			t.Fatalf("%s = %#v", test.action, out)
		}
		if _, ok := record["raw"]; !ok {
			t.Fatalf("%s missing raw", test.action)
		}
	}
}

func TestJigsawstackValidationCredentialAndErrors(t *testing.T) {
	t.Parallel()

	executor := newJigsawstackTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusUnauthorized)
		_, _ = w.Write([]byte(`{"message":"bad key secret"}`))
	})
	for _, req := range []contract.ExecuteRequest{
		{ActionID: "jigsawstack.search_web", Credentials: jigsawstackTestCredentials},
		{ActionID: "jigsawstack.translate_text", Credentials: jigsawstackTestCredentials, Input: map[string]any{"text": "hi"}},
		{ActionID: "jigsawstack.summarize_text", Credentials: jigsawstackTestCredentials},
		{ActionID: "jigsawstack.check_profanity", Credentials: jigsawstackTestCredentials},
	} {
		_, err := executor.Execute(context.Background(), req)
		providertest.AssertRuntimeCode(t, err, contract.ErrInvalidInput.Code)
	}
	for _, credentials := range []string{"", "not json", `{"apiKey":" "}`} {
		_, err := executor.Execute(context.Background(), contract.ExecuteRequest{
			ActionID: "jigsawstack.get_search_suggestions", Credentials: credentials,
		})
		providertest.RequireRuntimeStatus(t, err, "connection_credential_invalid", http.StatusUnprocessableEntity)
	}
	_, err := executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID: "jigsawstack.search_web", Credentials: jigsawstackTestCredentials,
		Input: map[string]any{"query": "owl"},
	})
	providertest.AssertRuntimeCode(t, err, contract.ErrProviderRequest.Code)
	if strings.Contains(err.Error(), "secret") {
		t.Fatalf("secret leaked: %v", err)
	}
	_, err = executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID: "jigsawstack.unknown", Credentials: jigsawstackTestCredentials,
	})
	providertest.RequireRuntimeStatus(t, err, contract.ErrActionNotFound.Code, http.StatusNotFound)
}
