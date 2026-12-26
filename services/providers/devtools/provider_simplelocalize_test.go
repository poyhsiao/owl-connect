package devtools

import (
	"context"
	"encoding/json"
	"net/http"
	"strings"
	"testing"

	"app/services/contract"
	"app/services/providers/providertest"
)

const simplelocalizeTestCredentials = `{"apiKey":"sl-secret"}`

func newSimplelocalizeTestExecutor(t *testing.T, handler http.HandlerFunc) *simplelocalizeExecutor {
	t.Helper()
	server := providertest.NewProviderTestServer(t, handler)
	executor := NewSimplelocalizeExecutor()
	executor.client, executor.baseURL = server.Client(), server.URL
	return executor
}

func TestSimplelocalizeActions(t *testing.T) {
	t.Parallel()
	var gotMethod, gotPath, gotKey, gotQuery, gotBody string
	executor := newSimplelocalizeTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		gotMethod, gotPath, gotKey, gotQuery = r.Method, r.URL.Path, r.Header.Get("x-simplelocalize-token"), r.URL.RawQuery
		var body map[string]any
		_ = json.NewDecoder(r.Body).Decode(&body)
		raw, _ := json.Marshal(body)
		gotBody = string(raw)
		_, _ = w.Write([]byte(`{"data":[{"key":"hello"}],"pageDetails":{"page":1}}`))
	})

	for _, tc := range []struct {
		action, method, path string
		input                map[string]any
	}{
		{"simplelocalize.get_project", http.MethodGet, "/api/v2/project", nil},
		{"simplelocalize.list_translations", http.MethodGet, "/api/v2/translations", map[string]any{"language": "en"}},
		{"simplelocalize.list_translation_keys", http.MethodGet, "/api/v1/translation-keys", map[string]any{"page": float64(2)}},
		{"simplelocalize.list_languages", http.MethodGet, "/api/v1/languages", nil},
		{"simplelocalize.update_translation", http.MethodPatch, "/api/v2/translations", map[string]any{"key": "hello", "language": "en", "text": "Hi"}},
		{"simplelocalize.create_translation_key", http.MethodPost, "/api/v1/translation-keys", map[string]any{"key": "hello"}},
		{"simplelocalize.create_language", http.MethodPost, "/api/v1/languages", map[string]any{"key": "en", "name": "English"}},
		{"simplelocalize.update_language", http.MethodPatch, "/api/v1/languages/en", map[string]any{"languageKey": "en", "name": "English"}},
		{"simplelocalize.delete_language", http.MethodDelete, "/api/v1/languages/en", map[string]any{"languageKey": "en"}},
	} {
		out, err := executor.Execute(context.Background(), contract.ExecuteRequest{
			ActionID: tc.action, Input: tc.input, Credentials: simplelocalizeTestCredentials,
		})
		if err != nil {
			t.Fatalf("%s: %v", tc.action, err)
		}
		if gotMethod != tc.method || gotPath != tc.path || gotKey != "sl-secret" {
			t.Fatalf("%s got %s %s key=%s", tc.action, gotMethod, gotPath, gotKey)
		}
		if out == nil {
			t.Fatalf("%s out is nil", tc.action)
		}
		if tc.action == "simplelocalize.list_translations" && !strings.Contains(gotQuery, "language=en") {
			t.Fatalf("query=%s", gotQuery)
		}
		if tc.action == "simplelocalize.update_language" && strings.Contains(gotBody, "languageKey") {
			t.Fatalf("languageKey leaked into body: %s", gotBody)
		}
	}
}

func TestSimplelocalizeValidationAndErrors(t *testing.T) {
	t.Parallel()
	executor := newSimplelocalizeTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusUnauthorized)
		_, _ = w.Write([]byte(`{"message":"bad sl-secret"}`))
	})

	_, err := executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID: "simplelocalize.update_language", Input: map[string]any{"languageKey": "en"}, Credentials: simplelocalizeTestCredentials,
	})
	providertest.AssertRuntimeCode(t, err, "invalid_input")
	_, err = executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID: "simplelocalize.get_project", Credentials: simplelocalizeTestCredentials,
	})
	providertest.RequireRuntimeStatus(t, err, "provider_error", http.StatusBadGateway)
	if strings.Contains(err.Error(), "sl-secret") || !strings.Contains(err.Error(), "[REDACTED]") {
		t.Fatalf("secret leaked: %v", err)
	}
	for _, credentials := range []string{"", "not-json", `{"apiKey":" "}`} {
		_, err = executor.Execute(context.Background(), contract.ExecuteRequest{
			ActionID: "simplelocalize.get_project", Credentials: credentials,
		})
		providertest.AssertRuntimeCode(t, err, "connection_credential_invalid")
	}
	_, err = executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID: "simplelocalize.unknown", Credentials: simplelocalizeTestCredentials,
	})
	providertest.AssertRuntimeCode(t, err, "action_not_found")
}
