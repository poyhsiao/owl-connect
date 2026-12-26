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

func newEasyPeasyAITestExecutor(t *testing.T, handler http.HandlerFunc) *easyPeasyAIExecutor {
	t.Helper()

	server := providertest.NewProviderTestServer(t, handler)
	executor := NewEasyPeasyAIExecutor()
	executor.baseURL = server.URL

	return executor
}

func TestEasyPeasyAIActions(t *testing.T) {
	t.Parallel()

	var apiKey string
	var generateBody map[string]any
	var presetCategory string
	executor := newEasyPeasyAITestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		apiKey = r.Header.Get("x-api-key")
		switch {
		case r.URL.Path == "/generate" && r.Method == http.MethodPost:
			_ = json.NewDecoder(r.Body).Decode(&generateBody)
			_, _ = io.WriteString(w, `["generated text"]`)
		case r.URL.Path == "/presets" && r.Method == http.MethodGet:
			presetCategory = r.URL.Query().Get("category")
			_, _ = io.WriteString(w, `{"presets":[{"slug":"blog"}]}`)
		case strings.HasPrefix(r.URL.Path, "/presets/"):
			_, _ = io.WriteString(w, `{"slug":"blog"}`)
		default:
			w.WriteHeader(http.StatusNotFound)
			_, _ = io.WriteString(w, `{"error":"missing"}`)
		}
	})

	credentials := `{"apiKey":"s3cr3t-key"}`
	result, err := executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID: "easy_peasy_ai.generate_text", Credentials: credentials,
		Input: map[string]any{"preset": "blog", "keywords": "cats"},
	})
	if err != nil {
		t.Fatalf("generate_text: %v", err)
	}
	if outputs, ok := result.(map[string]any)["outputs"].([]any); !ok || len(outputs) != 1 {
		t.Fatalf("generate_text result = %v", result)
	}
	if generateBody["outputs"] != float64(1) || generateBody["language"] != "English" || generateBody["shouldUseGPT4"] != false {
		t.Fatalf("generate body defaults = %v", generateBody)
	}
	_, err = executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID: "easy_peasy_ai.list_presets", Credentials: credentials,
		Input: map[string]any{"category": "writing"},
	})
	if err != nil || presetCategory != "writing" {
		t.Fatalf("list_presets: %v, category=%q", err, presetCategory)
	}
	_, err = executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID: "easy_peasy_ai.get_preset", Credentials: credentials,
		Input: map[string]any{"slug": "a/b"},
	})
	if err != nil {
		t.Fatalf("get_preset: %v", err)
	}
	if apiKey != "s3cr3t-key" {
		t.Fatalf("api key header = %q", apiKey)
	}
}

func TestEasyPeasyAIValidationAndErrors(t *testing.T) {
	t.Parallel()

	executor := newEasyPeasyAITestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusUnauthorized)
		_, _ = io.WriteString(w, `{"error":"s3cr3t-key invalid"}`)
	})
	credentials := `{"apiKey":"s3cr3t-key"}`

	for _, tc := range []struct {
		action string
		input  map[string]any
	}{
		{"easy_peasy_ai.generate_text", map[string]any{"keywords": "cats"}},
		{"easy_peasy_ai.generate_text", map[string]any{"preset": "blog"}},
		{"easy_peasy_ai.get_preset", map[string]any{}},
		{"easy_peasy_ai.get_preset", map[string]any{"slug": ".."}},
	} {
		_, err := executor.Execute(context.Background(), contract.ExecuteRequest{
			ActionID: tc.action, Credentials: credentials, Input: tc.input,
		})
		providertest.AssertRuntimeCode(t, err, "invalid_input")
	}
	_, err := executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID: "easy_peasy_ai.unknown", Credentials: credentials,
	})
	providertest.AssertRuntimeCode(t, err, "action_not_found")

	for _, invalid := range []string{"", "not-json", `{"apiKey":""}`} {
		_, err := executor.Execute(context.Background(), contract.ExecuteRequest{
			ActionID: "easy_peasy_ai.list_presets", Credentials: invalid,
		})
		providertest.AssertRuntimeCode(t, err, "connection_credential_invalid")
	}

	_, err = executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID: "easy_peasy_ai.list_presets", Credentials: credentials,
	})
	providertest.RequireRuntimeStatus(t, err, "provider_error", 502)
	if strings.Contains(err.Error(), "s3cr3t-key") {
		t.Fatalf("secret not redacted: %v", err)
	}
}

func TestEasyPeasyAIProxy(t *testing.T) {
	t.Parallel()

	server := providertest.NewProviderTestServer(t, func(w http.ResponseWriter, r *http.Request) {
		_, _ = io.WriteString(w, `{"key":"s3cr3t-key"}`)
	})
	proxy := NewEasyPeasyAIProxy()
	proxy.baseURL = strings.Replace(server.URL, "127.0.0.1", "localhost", 1)
	proxy.forward.Resolve = providertest.PublicResolve

	response, err := proxy.Proxy(providertest.ProxyTestContext(t), contract.ProxyRequest{
		Method: http.MethodGet, Path: "/presets",
		Credentials: `{"apiKey":"s3cr3t-key","baseUrl":"` + strings.Replace(server.URL, "127.0.0.1", "localhost", 1) + `"}`,
	})
	if err != nil {
		t.Fatalf("proxy: %v", err)
	}
	if strings.Contains(string(response.Body), "s3cr3t-key") {
		t.Fatalf("proxy leaked key: %s", response.Body)
	}
}
