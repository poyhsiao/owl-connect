package ai

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"strings"
	"testing"

	"app/services/contract"
	"app/services/providers/providertest"
)

const exaTestCredentials = `{"apiKey":"secret-exa-key"}`

func newExaTestExecutor(t *testing.T, handler http.HandlerFunc) *exaExecutor {
	t.Helper()

	server := providertest.NewProviderTestServer(t, handler)
	executor := NewExaExecutor()
	executor.client, executor.baseURL = server.Client(), server.URL

	return executor
}

func TestExaActions(t *testing.T) {
	t.Parallel()

	cases := []struct {
		action string
		input  map[string]any
		path   string
	}{
		{"exa.search", map[string]any{"query": "go runtime", "numResults": float64(3)}, "/search"},
		{"exa.get_contents", map[string]any{"urls": []any{"https://example.com"}}, "/contents"},
		{"exa.answer", map[string]any{"query": "what is exa"}, "/answer"},
		{"exa.find_similar", map[string]any{"url": "https://example.com"}, "/findSimilar"},
	}
	for _, tc := range cases {
		t.Run(tc.action, func(t *testing.T) {
			var gotMethod, gotPath, gotKey string
			var gotBody map[string]any
			executor := newExaTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
				gotMethod, gotPath, gotKey = r.Method, r.URL.Path, r.Header.Get("x-api-key")
				_ = json.NewDecoder(r.Body).Decode(&gotBody)
				_, _ = io.WriteString(w, `{"results":[{"title":"A"}]}`)
			})
			out, err := executor.Execute(context.Background(), contract.ExecuteRequest{
				ActionID: tc.action, Input: tc.input, Credentials: exaTestCredentials,
			})
			if err != nil {
				t.Fatalf("%s: %v", tc.action, err)
			}
			if gotMethod != http.MethodPost || gotPath != tc.path || gotKey != "secret-exa-key" {
				t.Errorf("request = %s %s key=%q, want POST %s", gotMethod, gotPath, gotKey, tc.path)
			}
			for key, want := range tc.input {
				if _, ok := gotBody[key]; !ok {
					t.Errorf("body missing %s (want %#v): %#v", key, want, gotBody)
				}
			}
			if _, ok := out.(map[string]any)["results"]; !ok {
				t.Fatalf("output = %#v", out)
			}
		})
	}
}

func TestExaValidationCredentialErrorsAndRedaction(t *testing.T) {
	t.Parallel()

	executor := newExaTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		_, _ = io.WriteString(w, `{}`)
	})

	_, err := executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID: "exa.search", Input: map[string]any{}, Credentials: exaTestCredentials,
	})
	providertest.AssertRuntimeCode(t, err, "invalid_input")

	_, err = executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID: "exa.search",
		Input: map[string]any{
			"query": "q", "includeDomains": []any{"a.com"}, "excludeDomains": []any{"b.com"},
		},
		Credentials: exaTestCredentials,
	})
	providertest.AssertRuntimeCode(t, err, "invalid_input")

	_, err = executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID: "exa.get_contents", Input: map[string]any{"urls": []any{}}, Credentials: exaTestCredentials,
	})
	providertest.AssertRuntimeCode(t, err, "invalid_input")

	_, err = executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID: "exa.search", Input: map[string]any{"query": "q"}, Credentials: `{}`,
	})
	providertest.AssertRuntimeCode(t, err, "connection_credential_invalid")

	_, err = executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID: "exa.unknown", Credentials: exaTestCredentials,
	})
	providertest.AssertRuntimeCode(t, err, "action_not_found")

	bad := newExaTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusUnauthorized)
		_, _ = io.WriteString(w, `{"error":"invalid secret-exa-key"}`)
	})
	_, err = bad.Execute(context.Background(), contract.ExecuteRequest{
		ActionID: "exa.search", Input: map[string]any{"query": "q"}, Credentials: exaTestCredentials,
	})
	providertest.RequireRuntimeStatus(t, err, "provider_error", http.StatusBadGateway)
	if strings.Contains(err.Error(), "secret-exa-key") {
		t.Fatalf("secret leaked in error: %v", err)
	}
}
