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

const personalAITestCredentials = `{"apiKey":"personalaisecret"}`

func newPersonalAITestExecutor(t *testing.T, handler http.HandlerFunc) *personalAIExecutor {
	t.Helper()
	server := providertest.NewProviderTestServer(t, handler)
	executor := NewPersonalAIExecutor()
	executor.client, executor.baseURL = server.Client(), server.URL
	return executor
}

func TestPersonalAIActions(t *testing.T) {
	t.Parallel()

	cases := []struct {
		name     string
		action   string
		input    map[string]any
		wantPath string
		wantBody string
	}{
		{"send message", "personal_ai.send_message", map[string]any{"text": "hi", "domainName": "d1", "isDraft": true}, "/v1/message", `"is_draft":true`},
		{"send instruction", "personal_ai.send_instruction", map[string]any{"text": "hi", "domainName": "d1", "command": "remember"}, "/v1/instruction", `cmd=remember`},
		{"upload memory", "personal_ai.upload_memory", map[string]any{"text": "hi", "domainName": "d1", "sourceName": "src"}, "/v1/memory", `"SourceName":"src"`},
		{"upload text", "personal_ai.upload_text_document", map[string]any{"text": "hi", "domainName": "d1", "title": "T"}, "/v1/upload-text", `"Title":"T"`},
		{"upload url", "personal_ai.upload_url", map[string]any{"url": "https://example.com", "domainName": "d1"}, "/v1/upload-url", `"Url":"https://example.com"`},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			executor := newPersonalAITestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
				if r.Method != http.MethodPost {
					t.Errorf("method = %s", r.Method)
				}
				if r.URL.Path != tc.wantPath {
					t.Errorf("path = %s, want %s", r.URL.Path, tc.wantPath)
				}
				if r.Header.Get("x-api-key") != "personalaisecret" {
					t.Errorf("x-api-key = %q", r.Header.Get("x-api-key"))
				}
				requestBody, _ := io.ReadAll(r.Body)
				if !strings.Contains(r.URL.RawQuery+string(requestBody), tc.wantBody) {
					t.Errorf("request = %s %s, want %q", r.URL.RawQuery, requestBody, tc.wantBody)
				}
				_, _ = w.Write([]byte(`{"ai_message":"hello","ai_score":0.9,"message":"stored","type":"memory","payload":[{"data":[{"start_time_utc":"2026-01-01","text":"m"}]}]}`))
			})
			_, err := executor.Execute(context.Background(), contract.ExecuteRequest{
				ActionID: tc.action, Credentials: personalAITestCredentials, Input: tc.input,
			})
			if err != nil {
				t.Fatalf("Execute(%s) error = %v", tc.action, err)
			}
		})
	}
}

func TestPersonalAIValidationAndErrors(t *testing.T) {
	t.Parallel()

	executor := newPersonalAITestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusUnauthorized)
		_, _ = w.Write([]byte(`{"detail":"bad personalaisecret"}`))
	})

	_, err := executor.Execute(context.Background(), contract.ExecuteRequest{ActionID: "personal_ai.send_message", Credentials: `bad`})
	providertest.AssertRuntimeCode(t, err, contract.ErrCredentialInvalid.Code)

	_, err = executor.Execute(context.Background(), contract.ExecuteRequest{ActionID: "personal_ai.send_message", Credentials: personalAITestCredentials})
	providertest.AssertRuntimeCode(t, err, contract.ErrInvalidInput.Code)

	_, err = executor.Execute(context.Background(), contract.ExecuteRequest{ActionID: "personal_ai.upload_memory", Credentials: personalAITestCredentials, Input: map[string]any{"text": "hi", "domainName": "d1"}})
	providertest.AssertRuntimeCode(t, err, contract.ErrInvalidInput.Code)

	_, err = executor.Execute(context.Background(), contract.ExecuteRequest{ActionID: "personal_ai.unknown", Credentials: personalAITestCredentials})
	providertest.AssertRuntimeCode(t, err, contract.ErrActionNotFound.Code)

	_, err = executor.Execute(context.Background(), contract.ExecuteRequest{ActionID: "personal_ai.send_message", Credentials: personalAITestCredentials, Input: map[string]any{"text": "hi", "domainName": "d1"}})
	providertest.AssertRuntimeCode(t, err, contract.ErrInvalidInput.Code)
	if strings.Contains(err.Error(), "personalaisecret") {
		t.Fatalf("secret leaked: %v", err)
	}

	limited := newPersonalAITestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusTooManyRequests)
		_, _ = w.Write([]byte(`{"detail":"slow down"}`))
	})
	_, err = limited.Execute(context.Background(), contract.ExecuteRequest{
		ActionID: "personal_ai.send_message", Credentials: personalAITestCredentials,
		Input: map[string]any{"text": "hi", "domainName": "d1"},
	})
	providertest.RequireRuntimeStatus(t, err, "rate_limited", http.StatusTooManyRequests)
}
