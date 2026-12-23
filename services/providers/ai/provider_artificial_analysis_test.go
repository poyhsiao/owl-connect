package ai

import (
	"context"
	"io"
	"net/http"
	"net/url"
	"testing"

	"app/services/contract"
	"app/services/providers/providertest"
)

const artificialAnalysisTestCredentials = `{"apiKey":"test-key"}`

func newArtificialAnalysisTestExecutor(t *testing.T, handler http.HandlerFunc) *artificialAnalysisExecutor {
	t.Helper()

	server := providertest.NewProviderTestServer(t, handler)
	executor := NewArtificialAnalysisExecutor()
	executor.client, executor.baseURL = server.Client(), server.URL

	return executor
}

func TestArtificialAnalysisGetModel(t *testing.T) {
	t.Parallel()

	var gotPath, gotKey string
	var gotQuery url.Values
	executor := newArtificialAnalysisTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		gotPath, gotKey, gotQuery = r.URL.EscapedPath(), r.Header.Get("x-api-key"), r.URL.Query()
		_, _ = io.WriteString(w, `{"tier":"free","data":{"id":"model-1","name":"Model One"}}`)
	})

	out, err := executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID:    "artificial_analysis.get_model",
		Input:       map[string]any{"slug": " model one ", "prompt_type": "medium"},
		Credentials: artificialAnalysisTestCredentials,
	})
	if err != nil {
		t.Fatalf("get_model: %v", err)
	}
	if gotPath != "/language/models/model%20one" {
		t.Errorf("path = %q", gotPath)
	}
	if gotKey != "test-key" || gotQuery.Get("prompt_type") != "medium" {
		t.Errorf("key = %q, query = %v", gotKey, gotQuery)
	}
	payload := out.(map[string]any)
	if payload["tier"] != "free" || payload["data"].(map[string]any)["id"] != "model-1" {
		t.Fatalf("payload = %#v", payload)
	}
}

func TestArtificialAnalysisInputErrors(t *testing.T) {
	t.Parallel()

	executor := newArtificialAnalysisTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		t.Errorf("unexpected request %s", r.URL.Path)
	})

	for _, test := range []struct {
		name  string
		input map[string]any
	}{
		{"missing slug", map[string]any{}},
		{"dot slug", map[string]any{"slug": "."}},
		{"parent slug", map[string]any{"slug": ".."}},
	} {
		t.Run(test.name, func(t *testing.T) {
			t.Parallel()
			_, err := executor.Execute(context.Background(), contract.ExecuteRequest{
				ActionID: "artificial_analysis.get_model", Input: test.input, Credentials: artificialAnalysisTestCredentials,
			})
			providertest.AssertRuntimeCode(t, err, "invalid_input")
		})
	}
}

func TestArtificialAnalysisUpstreamErrors(t *testing.T) {
	t.Parallel()

	executor := newArtificialAnalysisTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusInternalServerError)
		_, _ = io.WriteString(w, `{"error":"boom test-key"}`)
	})

	_, err := executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID:    "artificial_analysis.list_free_models",
		Input:       map[string]any{"page": float64(2)},
		Credentials: artificialAnalysisTestCredentials,
	})
	providertest.RequireRuntimeStatus(t, err, "provider_error", http.StatusBadGateway)
	if got := err.Error(); got != "Artificial Analysis request failed (500): boom [REDACTED]" {
		t.Fatalf("message = %q", got)
	}
}

func TestArtificialAnalysisCredentialErrors(t *testing.T) {
	t.Parallel()

	executor := newArtificialAnalysisTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		t.Errorf("unexpected request %s", r.URL.Path)
	})

	for _, credentials := range []string{"", "not json", `{"apiKey":" "}`} {
		_, err := executor.Execute(context.Background(), contract.ExecuteRequest{
			ActionID: "artificial_analysis.list_free_models", Credentials: credentials,
		})
		providertest.RequireRuntimeStatus(t, err, "connection_credential_invalid", http.StatusUnprocessableEntity)
	}
}

func TestArtificialAnalysisUnknownAction(t *testing.T) {
	t.Parallel()

	executor := NewArtificialAnalysisExecutor()
	_, err := executor.Execute(context.Background(), contract.ExecuteRequest{ActionID: "artificial_analysis.nope"})
	providertest.AssertRuntimeCode(t, err, "action_not_found")
}
