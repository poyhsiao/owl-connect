package ai

import (
	"context"
	"net/http"
	"strings"
	"testing"

	"app/services/contract"
	"app/services/providers/providertest"
)

const tisaneTestCredentials = `{"apiKey":"tisane-secret"}`

func newTisaneTestExecutor(t *testing.T, handler http.HandlerFunc) *tisaneExecutor {
	t.Helper()

	server := providertest.NewProviderTestServer(t, handler)
	executor := NewTisaneExecutor()
	executor.client, executor.baseURL = server.Client(), server.URL
	return executor
}

func TestTisaneActions(t *testing.T) {
	t.Parallel()

	cases := []struct {
		action     string
		input      map[string]any
		wantMethod string
		wantPath   string
		wantBody   string
	}{
		{action: "tisane.analyze_text", input: map[string]any{"language": "en", "content": "Hello"}, wantMethod: http.MethodPost, wantPath: "/parse", wantBody: "Hello"},
		{action: "tisane.detect_language", input: map[string]any{"content": "Hello"}, wantMethod: http.MethodPost, wantPath: "/detectLanguage", wantBody: "Hello"},
		{action: "tisane.list_supported_languages", wantMethod: http.MethodGet, wantPath: "/languages"},
		{action: "tisane.extract_text", input: map[string]any{"content": "Hello"}, wantMethod: http.MethodPost, wantPath: "/helper/extract_text", wantBody: "Hello"},
		{action: "tisane.calculate_similarity", input: map[string]any{"language1": "en", "content1": "a", "language2": "en", "content2": "b"}, wantMethod: http.MethodPost, wantPath: "/similarity"},
		{action: "tisane.transform_text", input: map[string]any{"from": "en", "to": "en", "content": "hello"}, wantMethod: http.MethodPost, wantPath: "/transform"},
		{action: "tisane.compare_entities", input: map[string]any{"type": "person"}, wantMethod: http.MethodPost, wantPath: "/compare/entities"},
	}

	for _, tc := range cases {
		t.Run(tc.action, func(t *testing.T) {
			t.Parallel()
			executor := newTisaneTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
				if r.Method != tc.wantMethod || r.URL.Path != tc.wantPath {
					t.Errorf("request = %s %s, want %s %s", r.Method, r.URL.Path, tc.wantMethod, tc.wantPath)
				}
				if got := r.Header.Get(tisaneAPIKeyHead); got != "tisane-secret" {
					t.Errorf("api key header = %q", got)
				}
				if tc.action == "tisane.list_supported_languages" {
					_, _ = w.Write([]byte(`[{"isoCode":"en","name":"English","englishName":"English"}]`))
					return
				}
				if tc.action == "tisane.calculate_similarity" {
					_, _ = w.Write([]byte(`0.75`))
					return
				}
				if tc.action == "tisane.extract_text" || tc.action == "tisane.transform_text" {
					_, _ = w.Write([]byte("extracted text"))
					return
				}
				_, _ = w.Write([]byte(`{"text":"Hello","languages":[],"result":"match"}`))
			})
			out, err := executor.Execute(context.Background(), contract.ExecuteRequest{
				ActionID: tc.action, Credentials: tisaneTestCredentials, Input: tc.input,
			})
			if err != nil {
				t.Fatalf("Execute: %v", err)
			}
			if _, ok := out.(map[string]any); !ok {
				t.Fatalf("output = %T, want object", out)
			}
		})
	}
}

func TestTisaneValidationAndErrors(t *testing.T) {
	t.Parallel()

	executor := newTisaneTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusUnauthorized)
		_, _ = w.Write([]byte(`{"message":"tisane-secret rejected"}`))
	})

	_, err := executor.Execute(context.Background(), contract.ExecuteRequest{ActionID: "tisane.list_supported_languages", Credentials: "bad"})
	providertest.AssertRuntimeCode(t, err, contract.ErrCredentialInvalid.Code)

	_, err = executor.Execute(context.Background(), contract.ExecuteRequest{ActionID: "tisane.extract_text", Credentials: tisaneTestCredentials})
	providertest.AssertRuntimeCode(t, err, contract.ErrInvalidInput.Code)

	_, err = executor.Execute(context.Background(), contract.ExecuteRequest{ActionID: "tisane.list_supported_languages", Credentials: tisaneTestCredentials})
	providertest.AssertRuntimeCode(t, err, contract.ErrProviderRequest.Code)
	if !strings.Contains(err.Error(), "[REDACTED]") || strings.Contains(err.Error(), "tisane-secret") {
		t.Fatalf("secret leaked: %v", err)
	}

	_, err = executor.Execute(context.Background(), contract.ExecuteRequest{ActionID: "tisane.unknown", Credentials: tisaneTestCredentials})
	providertest.AssertRuntimeCode(t, err, contract.ErrActionNotFound.Code)
}
