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

const winstonAiTestCredentials = `{"apiKey":"winston-secret"}`

func newWinstonAiTestExecutor(t *testing.T, handler http.HandlerFunc) *winstonAiExecutor {
	t.Helper()
	server := providertest.NewProviderTestServer(t, handler)
	executor := NewWinstonAiExecutor()
	executor.client, executor.baseURL = server.Client(), server.URL
	return executor
}

func TestWinstonAiActions(t *testing.T) {
	t.Parallel()
	var gotPath, gotAuth, gotBody string
	executor := newWinstonAiTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		gotPath, gotAuth = r.URL.Path, r.Header.Get("Authorization")
		var body map[string]any
		_ = json.NewDecoder(r.Body).Decode(&body)
		encoded, _ := json.Marshal(body)
		gotBody = string(encoded)
		w.Header().Set("content-type", "application/json")
		_, _ = w.Write([]byte(`{"score":0.99}`))
	})

	for _, tc := range []struct {
		action string
		input  map[string]any
		path   string
		check  string
	}{
		{"winston_ai.detect_ai_text", map[string]any{"text": "hello", "fileUrl": "https://example/f", "websiteUrl": "https://example", "language": "en"}, "/v2/ai-content-detection", `"file":"https://example/f"`},
		{"winston_ai.check_plagiarism", map[string]any{"text": "hello"}, "/v2/plagiarism", `"text":"hello"`},
		{"winston_ai.fact_check", map[string]any{"text": "hello"}, "/v2/fact-checker", `"text":"hello"`},
		{"winston_ai.compare_texts", map[string]any{"first_text": "a", "second_text": "b"}, "/v2/text-compare", `"second_text":"b"`},
	} {
		t.Run(tc.action, func(t *testing.T) {
			out, err := executor.Execute(context.Background(), contract.ExecuteRequest{
				ActionID: tc.action, Input: tc.input, Credentials: winstonAiTestCredentials,
			})
			if err != nil || gotAuth != "Bearer winston-secret" || gotPath != tc.path ||
				!strings.Contains(gotBody, tc.check) || out.(map[string]any)["score"] != 0.99 {
				t.Fatalf("out=%#v err=%v path=%s auth=%s body=%s", out, err, gotPath, gotAuth, gotBody)
			}
		})
	}
}

func TestWinstonAiValidationAndErrors(t *testing.T) {
	t.Parallel()
	executor := newWinstonAiTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("content-type", "application/json")
		w.WriteHeader(http.StatusBadRequest)
		_, _ = w.Write([]byte(`{"description":"bad winston-secret","error":"invalid"}`))
	})

	_, err := executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID: "winston_ai.compare_texts", Input: map[string]any{"first_text": "a"},
		Credentials: winstonAiTestCredentials,
	})
	providertest.AssertRuntimeCode(t, err, contract.ErrInvalidInput.Code)

	_, err = executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID: "winston_ai.detect_ai_text", Input: map[string]any{"text": "a"},
		Credentials: winstonAiTestCredentials,
	})
	if err == nil || strings.Contains(err.Error(), "winston-secret") {
		t.Fatalf("secret leaked or no error: %v", err)
	}
	providertest.AssertRuntimeCode(t, err, contract.ErrInvalidInput.Code)

	for _, credentials := range []string{"", "not-json", `{"apiKey":" "}`} {
		_, err = executor.Execute(context.Background(), contract.ExecuteRequest{
			ActionID: "winston_ai.detect_ai_text", Credentials: credentials,
		})
		providertest.AssertRuntimeCode(t, err, contract.ErrCredentialInvalid.Code)
	}
	_, err = executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID: "winston_ai.unknown", Credentials: winstonAiTestCredentials,
	})
	providertest.AssertRuntimeCode(t, err, contract.ErrActionNotFound.Code)
}
