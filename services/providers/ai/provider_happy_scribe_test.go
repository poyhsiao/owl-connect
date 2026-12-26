package ai

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"strings"
	"testing"

	"app/services/contract"
	"app/services/providers/providertest"
)

const happyScribeTestCredentials = `{"apiKey":"hs_secret"}`

func newHappyScribeTestExecutor(t *testing.T, handler http.HandlerFunc) *happyScribeExecutor {
	t.Helper()

	server := providertest.NewProviderTestServer(t, handler)
	executor := NewHappyScribeExecutor()
	executor.client, executor.baseURL = server.Client(), server.URL

	return executor
}

func TestHappyScribeActions(t *testing.T) {
	t.Parallel()

	var seen []string
	var body map[string]any
	executor := newHappyScribeTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		seen = append(seen, r.Method+" "+r.URL.RequestURI())
		if r.Header.Get("Authorization") != "Bearer hs_secret" {
			t.Errorf("authorization = %q", r.Header.Get("Authorization"))
		}
		if r.Method == http.MethodPost || r.Method == http.MethodPatch {
			_ = json.NewDecoder(r.Body).Decode(&body)
		}
		if r.URL.Path == "/organizations" {
			_, _ = io.WriteString(w, `{"organizations":[{"id":1,"name":"Acme"}]}`)
			return
		}
		if r.URL.Path == "/transcriptions" {
			_, _ = io.WriteString(w, `{"results":[{"id":"tr_1"}]}`)
			return
		}
		_, _ = io.WriteString(w, `{"id":"res_1"}`)
	})

	out, err := executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID: "happy_scribe.list_organizations", Credentials: happyScribeTestCredentials,
	})
	if err != nil || len(out.(map[string]any)["organizations"].([]any)) != 1 {
		t.Fatalf("list_organizations = %#v, %v", out, err)
	}
	out, err = executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID: "happy_scribe.create_transcription_order", Credentials: happyScribeTestCredentials,
		Input: map[string]any{"mediaUrl": "https://example.com/a.mp3", "language": "en", "service": "transcription"},
	})
	if err != nil || out.(map[string]any)["order"].(map[string]any)["id"] != "res_1" {
		t.Fatalf("create_transcription_order = %#v, %v", out, err)
	}
	order := body["order"].(map[string]any)
	if order["url"] != "https://example.com/a.mp3" || order["language"] != "en" {
		t.Fatalf("body = %#v", body)
	}
	out, err = executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID: "happy_scribe.list_transcriptions", Credentials: happyScribeTestCredentials,
		Input: map[string]any{"organizationId": 1, "tags": []any{"interview"}},
	})
	if err != nil || len(out.(map[string]any)["transcriptions"].([]any)) != 1 {
		t.Fatalf("list_transcriptions = %#v, %v", out, err)
	}
	_, err = executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID: "happy_scribe.delete_transcription", Credentials: happyScribeTestCredentials,
		Input: map[string]any{"transcriptionId": "tr 1", "permanent": true},
	})
	if err != nil {
		t.Fatalf("delete_transcription: %v", err)
	}
	if len(seen) != 4 || seen[0] != "GET /organizations" || seen[1] != "POST /orders" ||
		!strings.Contains(seen[2], "organization_id=1") || seen[3] != "DELETE /transcriptions/tr%201?permanent=true" {
		t.Fatalf("seen = %#v", seen)
	}
}

func TestHappyScribeValidationAndErrors(t *testing.T) {
	t.Parallel()

	executor := newHappyScribeTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusUnauthorized)
		_, _ = io.WriteString(w, `{"error":"invalid hs_secret"}`)
	})

	_, err := executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID: "happy_scribe.create_export", Credentials: happyScribeTestCredentials,
	})
	providertest.AssertRuntimeCode(t, err, contract.ErrInvalidInput.Code)

	for _, credentials := range []string{"", "not-json", `{"apiKey":""}`} {
		_, err = executor.Execute(context.Background(), contract.ExecuteRequest{
			ActionID: "happy_scribe.list_organizations", Credentials: credentials,
		})
		providertest.RequireRuntimeStatus(t, err, contract.ErrCredentialInvalid.Code, http.StatusUnprocessableEntity)
	}
	_, err = executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID: "happy_scribe.list_organizations", Credentials: happyScribeTestCredentials,
	})
	providertest.RequireRuntimeStatus(t, err, "provider_error", http.StatusBadGateway)
	var runtimeError *contract.RuntimeError
	if !errors.As(err, &runtimeError) || strings.Contains(runtimeError.Message, "hs_secret") ||
		!strings.Contains(runtimeError.Message, "[REDACTED]") {
		t.Fatalf("error leaked secret: %v", err)
	}
	_, err = executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID: "happy_scribe.unknown", Credentials: happyScribeTestCredentials,
	})
	providertest.AssertRuntimeCode(t, err, contract.ErrActionNotFound.Code)
}
