package security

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

func evervaultTestCredentials(baseURL string) string {
	_ = baseURL
	return `{"apiKey":"secret-evervault-key","appId":"app_test"}`
}

func newEvervaultTestExecutor(t *testing.T, handler http.HandlerFunc) *evervaultExecutor {
	t.Helper()

	server := providertest.NewProviderTestServer(t, handler)
	executor := NewEvervaultExecutor()
	executor.client, executor.baseURL = server.Client(), server.URL

	return executor
}

func TestEvervaultActions(t *testing.T) {
	t.Parallel()

	cases := []struct {
		action string
		input  map[string]any
		path   string
		body   any
	}{
		{"evervault.encrypt_json", map[string]any{"value": map[string]any{"card": "4111"}}, "/encrypt", map[string]any{"card": "4111"}},
		{"evervault.decrypt_json", map[string]any{"value": "ev:abc"}, "/decrypt", "ev:abc"},
		{"evervault.inspect_token", map[string]any{"token": "tok_1"}, "/inspect", map[string]any{"token": "tok_1"}},
	}
	for _, tc := range cases {
		t.Run(tc.action, func(t *testing.T) {
			var gotMethod, gotPath, gotAuth string
			var gotBody any
			executor := newEvervaultTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
				gotMethod, gotPath, gotAuth = r.Method, r.URL.Path, r.Header.Get("Authorization")
				_ = json.NewDecoder(r.Body).Decode(&gotBody)
				_, _ = io.WriteString(w, `{"value":"ev:encrypted"}`)
			})
			out, err := executor.Execute(context.Background(), contract.ExecuteRequest{
				ActionID: tc.action, Input: tc.input, Credentials: evervaultTestCredentials(""),
			})
			if err != nil {
				t.Fatalf("%s: %v", tc.action, err)
			}
			if gotMethod != http.MethodPost || gotPath != tc.path {
				t.Errorf("request = %s %s, want POST %s", gotMethod, gotPath, tc.path)
			}
			if gotAuth != "Basic YXBwX3Rlc3Q6c2VjcmV0LWV2ZXJ2YXVsdC1rZXk=" {
				t.Errorf("auth = %q", gotAuth)
			}
			want, _ := json.Marshal(tc.body)
			got, _ := json.Marshal(gotBody)
			if string(got) != string(want) {
				t.Errorf("body = %s, want %s", got, want)
			}
			if _, ok := out.(map[string]any); !ok {
				t.Fatalf("output = %#v", out)
			}
		})
	}
}

func TestEvervaultValidationCredentialErrorsAndRedaction(t *testing.T) {
	t.Parallel()

	executor := newEvervaultTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		_, _ = io.WriteString(w, `{}`)
	})

	_, err := executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID: "evervault.encrypt_json", Input: map[string]any{}, Credentials: evervaultTestCredentials(""),
	})
	providertest.AssertRuntimeCode(t, err, "invalid_input")

	_, err = executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID: "evervault.inspect_token", Input: map[string]any{}, Credentials: evervaultTestCredentials(""),
	})
	providertest.AssertRuntimeCode(t, err, "invalid_input")

	_, err = executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID: "evervault.encrypt_json", Credentials: `{"apiKey":"k"}`,
	})
	providertest.AssertRuntimeCode(t, err, "connection_credential_invalid")

	_, err = executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID: "evervault.unknown", Credentials: evervaultTestCredentials(""),
	})
	providertest.AssertRuntimeCode(t, err, "action_not_found")

	bad := newEvervaultTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusUnauthorized)
		_, _ = io.WriteString(w, `{"detail":"invalid secret-evervault-key"}`)
	})
	_, err = bad.Execute(context.Background(), contract.ExecuteRequest{
		ActionID: "evervault.encrypt_json", Input: map[string]any{"value": 1}, Credentials: evervaultTestCredentials(""),
	})
	providertest.RequireRuntimeStatus(t, err, "provider_error", http.StatusBadGateway)
	if strings.Contains(err.Error(), "secret-evervault-key") {
		t.Fatalf("secret leaked in error: %v", err)
	}
}
