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

const mistralAiTestCredentials = `{"apiKey":"mistral-secret"}`

func newMistralAiTestExecutor(t *testing.T, handler http.HandlerFunc) *mistralAiExecutor {
	t.Helper()

	server := providertest.NewProviderTestServer(t, handler)
	executor := NewMistralAiExecutor()
	executor.client, executor.baseURL = server.Client(), server.URL

	return executor
}

func TestMistralAiActions(t *testing.T) {
	t.Parallel()

	cases := []struct {
		action, method, path, query string
		input                       map[string]any
	}{
		{"mistral_ai.list_models", http.MethodGet, "/v1/models", "", map[string]any{}},
		{"mistral_ai.get_model", http.MethodGet, "/v1/models/mistral-large-latest", "", map[string]any{"model_id": "mistral-large-latest"}},
		{"mistral_ai.create_chat_completion", http.MethodPost, "/v1/chat/completions", "", map[string]any{"model": "mistral-large-latest", "messages": []any{map[string]any{"role": "user", "content": "hi"}}}},
		{"mistral_ai.update_agent_version", http.MethodPatch, "/v1/agents/a1/version", "version=v2", map[string]any{"agent_id": "a1", "version": "v2"}},
		{"mistral_ai.upload_file", http.MethodPost, "/v1/files", "", map[string]any{"file": map[string]any{"filename": "a.txt", "content_base64": "aGVsbG8="}}},
		{"mistral_ai.download_file", http.MethodGet, "/v1/files/f1/content", "", map[string]any{"file_id": "f1"}},
		{"mistral_ai.delete_library_share", http.MethodDelete, "/v1/libraries/lib1/share", "", map[string]any{"library_id": "lib1", "share": true}},
	}

	for _, tc := range cases {
		t.Run(tc.action, func(t *testing.T) {
			var gotMethod, gotPath, gotQuery, gotAuth string
			var body map[string]any
			executor := newMistralAiTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
				gotMethod, gotPath, gotQuery, gotAuth = r.Method, r.URL.Path, r.URL.RawQuery, r.Header.Get("Authorization")
				raw, _ := io.ReadAll(r.Body)
				_ = json.Unmarshal(raw, &body)
				_, _ = io.WriteString(w, `{"ok":true}`)
			})
			out, err := executor.Execute(context.Background(), contract.ExecuteRequest{
				ActionID: tc.action, Input: tc.input, Credentials: mistralAiTestCredentials,
			})
			if err != nil {
				t.Fatalf("%s: %v", tc.action, err)
			}
			if gotMethod != tc.method || gotPath != tc.path || gotQuery != tc.query || gotAuth != "Bearer mistral-secret" {
				t.Errorf("request = %s %s?%s auth=%q", gotMethod, gotPath, gotQuery, gotAuth)
			}
			if tc.action == "mistral_ai.create_chat_completion" && body["model"] != "mistral-large-latest" {
				t.Errorf("body = %#v", body)
			}
			payload, ok := out.(map[string]any)
			if !ok {
				t.Fatalf("payload = %#v", out)
			}
			if tc.action == "mistral_ai.download_file" {
				if payload["contentBase64"] == nil {
					t.Fatalf("payload = %#v", out)
				}
			} else if payload["ok"] != true {
				t.Fatalf("payload = %#v", out)
			}
		})
	}
}

func TestMistralAiAllActionsRouted(t *testing.T) {
	t.Parallel()

	executor := newMistralAiTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		_, _ = io.WriteString(w, `{}`)
	})
	for action, route := range mistralAiRoutes {
		input := map[string]any{}
		for _, key := range route.pathKeys {
			input[key] = "item-1"
		}
		if action == "mistral_ai.update_agent_version" || action == "mistral_ai.create_or_update_agent_alias" {
			input["version"] = "v2"
			input["alias"] = "prod"
		}
		if _, err := executor.Execute(context.Background(), contract.ExecuteRequest{
			ActionID: action, Input: input, Credentials: mistralAiTestCredentials,
		}); err != nil {
			t.Errorf("%s: %v", action, err)
		}
	}
	if len(mistralAiRoutes) != 54 {
		t.Fatalf("mistral route count = %d, want 54", len(mistralAiRoutes))
	}
}

func TestMistralAiValidationAndErrors(t *testing.T) {
	t.Parallel()

	executor := newMistralAiTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusForbidden)
		_, _ = io.WriteString(w, `{"message":"denied mistral-secret"}`)
	})

	_, err := executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID: "mistral_ai.get_model", Input: map[string]any{}, Credentials: mistralAiTestCredentials,
	})
	providertest.AssertRuntimeCode(t, err, contract.ErrInvalidInput.Code)

	_, err = executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID: "mistral_ai.create_chat_completion",
		Input:    map[string]any{"stream": true}, Credentials: mistralAiTestCredentials,
	})
	providertest.AssertRuntimeCode(t, err, contract.ErrInvalidInput.Code)

	_, err = executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID: "mistral_ai.list_models", Credentials: `{}`,
	})
	providertest.AssertRuntimeCode(t, err, contract.ErrCredentialInvalid.Code)

	_, err = executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID: "mistral_ai.unknown", Credentials: mistralAiTestCredentials,
	})
	providertest.AssertRuntimeCode(t, err, contract.ErrActionNotFound.Code)

	_, err = executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID: "mistral_ai.list_models", Credentials: mistralAiTestCredentials,
	})
	providertest.AssertRuntimeCode(t, err, "provider_error")
	if !strings.Contains(err.Error(), "[REDACTED]") || strings.Contains(err.Error(), "mistral-secret") {
		t.Fatalf("secret leaked: %v", err)
	}
}
