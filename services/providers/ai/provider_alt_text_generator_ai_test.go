package ai

import (
	"context"
	"errors"
	"io"
	"net/http"
	"strings"
	"testing"

	"app/services/contract"
	"app/services/providers/providertest"
)

func altTextTestExecutor(t *testing.T, handler http.HandlerFunc) *altTextGeneratorAIExecutor {
	t.Helper()

	server := providertest.NewProviderTestServer(t, handler)
	executor := NewAltTextGeneratorAIExecutor()
	executor.client, executor.baseURL = server.Client(), server.URL

	return executor
}

func altTextExecute(executor *altTextGeneratorAIExecutor, input map[string]any, credentials string) (any, error) {
	return executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID:    "alt_text_generator_ai.generate_alt_text",
		Input:       input,
		Credentials: credentials,
	})
}

func TestAltTextGeneratorAIExecutorPostsImageAndKey(t *testing.T) {
	t.Parallel()
	var method, path, accept, contentType, body string
	executor := altTextTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		method, path = r.Method, r.URL.Path
		accept, contentType = r.Header.Get("accept"), r.Header.Get("content-type")
		raw, _ := io.ReadAll(r.Body)
		body = string(raw)
		_, _ = io.WriteString(w, "  A red bicycle leaning on a wall.  ")
	})

	out, err := altTextExecute(executor, map[string]any{"imageUrl": "https://example.com/bike.png"}, `{"apiKey":"secret"}`)
	if err != nil {
		t.Fatalf("execute: %v", err)
	}
	if method != http.MethodPost || path != "/api/wp" {
		t.Fatalf("request = %s %s", method, path)
	}
	if accept != "text/plain" || contentType != "application/json" {
		t.Fatalf("headers accept=%q content-type=%q", accept, contentType)
	}
	if !strings.Contains(body, `"image":"https://example.com/bike.png"`) || !strings.Contains(body, `"wpkey":"secret"`) {
		t.Fatalf("body = %s", body)
	}

	result, ok := out.(map[string]any)
	if !ok || result["altText"] != "A red bicycle leaning on a wall." {
		t.Fatalf("output = %#v", out)
	}
}

func TestAltTextGeneratorAIExecutorUnwrapsJSONString(t *testing.T) {
	t.Parallel()
	executor := altTextTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		_, _ = io.WriteString(w, `"  A cat on a sofa.  "`)
	})

	out, err := altTextExecute(executor, map[string]any{"imageUrl": "https://example.com/cat.png"}, `{"apiKey":"secret"}`)
	if err != nil {
		t.Fatalf("execute: %v", err)
	}
	result, _ := out.(map[string]any)
	if result["altText"] != "A cat on a sofa." {
		t.Fatalf("output = %#v", out)
	}
}

func TestAltTextGeneratorAIExecutorEmptyTextFails(t *testing.T) {
	t.Parallel()
	executor := altTextTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		_, _ = io.WriteString(w, "   ")
	})

	_, err := altTextExecute(executor, map[string]any{"imageUrl": "https://example.com/x.png"}, `{"apiKey":"secret"}`)
	providertest.AssertRuntimeCode(t, err, "provider_error")
}

func TestAltTextGeneratorAIExecutorUpstreamErrors(t *testing.T) {
	t.Parallel()
	tests := []struct {
		name   string
		status int
		body   string
		code   string
	}{
		{"rate limited", http.StatusTooManyRequests, "slow down", "rate_limited"},
		{"unauthorized", http.StatusUnauthorized, "bad key secret", "provider_error"},
		{"server error", http.StatusInternalServerError, "", "provider_error"},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			t.Parallel()
			executor := altTextTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
				w.WriteHeader(test.status)
				_, _ = io.WriteString(w, test.body)
			})

			_, err := altTextExecute(executor, map[string]any{"imageUrl": "https://example.com/x.png"}, `{"apiKey":"secret"}`)
			providertest.AssertRuntimeCode(t, err, test.code)

			var runtimeError *contract.RuntimeError
			if errors.As(err, &runtimeError) {
				if strings.Contains(runtimeError.Message, "secret") {
					t.Fatalf("error message leaks the key: %q", runtimeError.Message)
				}
				if runtimeError.Message == "" {
					t.Fatalf("error %v has no message", err)
				}
			}
		})
	}
}

func TestAltTextGeneratorAIExecutorInputAndCredentialValidation(t *testing.T) {
	t.Parallel()
	executor := altTextTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		t.Errorf("unexpected upstream call")
	})

	for _, input := range []map[string]any{{}, {"imageUrl": ""}, {"imageUrl": 42}} {
		_, err := altTextExecute(executor, input, `{"apiKey":"secret"}`)
		providertest.AssertRuntimeCode(t, err, "invalid_input")
	}

	for _, credentials := range []string{"", "not-json", `{}`, `{"apiKey":"  "}`} {
		_, err := altTextExecute(executor, map[string]any{"imageUrl": "https://example.com/x.png"}, credentials)
		providertest.AssertRuntimeCode(t, err, "connection_credential_invalid")
	}

	_, err := executor.Execute(context.Background(), contract.ExecuteRequest{ActionID: "alt_text_generator_ai.unknown"})
	providertest.AssertRuntimeCode(t, err, "action_not_found")
}
