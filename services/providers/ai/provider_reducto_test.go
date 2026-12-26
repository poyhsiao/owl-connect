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

const reductoTestCredentials = `{"apiKey":"reducto-secret"}`

func newReductoTestExecutor(t *testing.T, handler http.HandlerFunc) *reductoExecutor {
	t.Helper()
	server := providertest.NewProviderTestServer(t, handler)
	executor := NewReductoExecutor()
	executor.client, executor.baseURL = server.Client(), server.URL
	return executor
}

func TestReductoActions(t *testing.T) {
	t.Parallel()

	cases := []struct {
		action string
		input  map[string]any
		path   string
		key    string
	}{
		{"reducto.parse_document", map[string]any{"documentUrl": "https://example.com/a.pdf"}, "/parse", "jobId"},
		{"reducto.extract_data", map[string]any{"documentUrl": "https://example.com/a.pdf", "schema": map[string]any{"type": "object"}}, "/extract", "result"},
		{"reducto.split_document", map[string]any{"documentUrl": "https://example.com/a.pdf", "splitDescription": "chapters"}, "/split", "splits"},
	}

	for _, tc := range cases {
		executor := newReductoTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
			if r.Method != http.MethodPost || r.URL.Path != tc.path {
				t.Errorf("%s: got %s %s", tc.action, r.Method, r.URL.Path)
			}
			if r.Header.Get("Authorization") != "Bearer reducto-secret" {
				t.Errorf("%s: missing auth", tc.action)
			}
			var body map[string]any
			_ = json.NewDecoder(r.Body).Decode(&body)
			if body["input"] != "https://example.com/a.pdf" {
				t.Errorf("%s body = %#v", tc.action, body)
			}
			w.Header().Set("content-type", "application/json")
			if tc.action == "reducto.split_document" {
				_, _ = w.Write([]byte(`{"result":{"splits":[{"pages":[1]}]},"usage":{}}`))
			} else {
				_, _ = w.Write([]byte(`{"job_id":"j1","duration":1.5,"result":{"chunks":[]}}`))
			}
		})
		out, err := executor.Execute(context.Background(), contract.ExecuteRequest{
			ActionID: tc.action, Credentials: reductoTestCredentials, Input: tc.input,
		})
		if err != nil {
			t.Fatalf("%s: %v", tc.action, err)
		}
		record, ok := out.(map[string]any)
		if !ok || record[tc.key] == nil {
			t.Fatalf("%s: missing %s in %#v", tc.action, tc.key, out)
		}
	}
}

func TestReductoValidationAndErrors(t *testing.T) {
	t.Parallel()

	executor := newReductoTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/parse" {
			w.WriteHeader(http.StatusUnauthorized)
			_, _ = w.Write([]byte(`{"detail":"invalid reducto-secret"}`))
			return
		}
		w.WriteHeader(http.StatusTooManyRequests)
		_, _ = w.Write([]byte(`{"detail":"slow down"}`))
	})

	_, err := executor.Execute(context.Background(), contract.ExecuteRequest{ActionID: "reducto.parse_document", Credentials: `bad`})
	providertest.AssertRuntimeCode(t, err, contract.ErrCredentialInvalid.Code)

	_, err = executor.Execute(context.Background(), contract.ExecuteRequest{ActionID: "reducto.extract_data", Credentials: reductoTestCredentials})
	providertest.RequireRuntimeStatus(t, err, "rate_limited", http.StatusTooManyRequests)

	_, err = executor.Execute(context.Background(), contract.ExecuteRequest{ActionID: "reducto.parse_document", Credentials: reductoTestCredentials, Input: map[string]any{"documentUrl": "https://example.com/a.pdf"}})
	if err == nil || strings.Contains(err.Error(), "reducto-secret") || !strings.Contains(err.Error(), "[REDACTED]") {
		t.Fatalf("expected redacted upstream error, got %v", err)
	}
	providertest.RequireRuntimeStatus(t, err, "provider_error", http.StatusBadGateway)

	_, err = executor.Execute(context.Background(), contract.ExecuteRequest{ActionID: "reducto.unknown", Credentials: reductoTestCredentials})
	providertest.AssertRuntimeCode(t, err, contract.ErrActionNotFound.Code)
}
