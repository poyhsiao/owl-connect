package ai

import (
	"context"
	"encoding/json"
	"net/http"
	"os"
	"strings"
	"testing"

	"app/services/contract"
	"app/services/providers/providertest"
)

const vapiTestCredentials = `{"apiKey":"vapi-secret"}`

func newVapiTestExecutor(t *testing.T, handler http.HandlerFunc) *vapiExecutor {
	t.Helper()
	server := providertest.NewProviderTestServer(t, handler)
	executor := NewVapiExecutor()
	executor.client, executor.baseURL = server.Client(), server.URL
	return executor
}

func vapiCatalogActionIDs(t *testing.T) []string {
	t.Helper()
	raw, err := os.ReadFile("../../catalog/vapi.json")
	if err != nil {
		t.Fatalf("read vapi catalog: %v", err)
	}
	var catalog struct {
		Actions []struct {
			ID string `json:"id"`
		} `json:"actions"`
	}
	if err := json.Unmarshal(raw, &catalog); err != nil {
		t.Fatalf("decode vapi catalog: %v", err)
	}
	ids := make([]string, 0, len(catalog.Actions))
	for _, action := range catalog.Actions {
		ids = append(ids, action.ID)
	}
	return ids
}

func vapiTestInput() map[string]any {
	return map[string]any{
		"id": "x1", "provider": "11labs", "resourceName": "pronunciation-dictionary",
		"code": "return 1;", "queries": []any{"q1"}, "input": "hello",
		"file": map[string]any{"name": "a.txt", "contentBase64": "aGVsbG8=", "mimetype": "text/plain"},
	}
}

func TestVapiAllCatalogActions(t *testing.T) {
	t.Parallel()

	ids := vapiCatalogActionIDs(t)
	if len(ids) != 38 {
		t.Fatalf("vapi catalog action count = %d, want 38", len(ids))
	}
	executor := newVapiTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		if got := r.Header.Get("Authorization"); got != "Bearer vapi-secret" {
			t.Errorf("Authorization = %q", got)
		}
		if r.URL.Path == "" {
			t.Error("empty path")
		}
		_, _ = w.Write([]byte(`{"id":"x1","results":[{"id":"r1"}],"success":true}`))
	})

	for _, id := range ids {
		t.Run(id, func(t *testing.T) {
			out, err := executor.Execute(context.Background(), contract.ExecuteRequest{
				ActionID: id, Credentials: vapiTestCredentials, Input: vapiTestInput(),
			})
			if err != nil {
				t.Fatalf("Execute: %v", err)
			}
			result, ok := out.(map[string]any)
			if !ok || len(result) == 0 {
				t.Fatalf("output = %#v", out)
			}
		})
	}
}

func TestVapiMainActions(t *testing.T) {
	t.Parallel()

	cases := []struct {
		action, method, path, wantKey string
		input                         map[string]any
	}{
		{action: "vapi.list_assistants", method: http.MethodGet, path: "/assistant", wantKey: "assistants"},
		{action: "vapi.get_assistant", method: http.MethodGet, path: "/assistant/x1", wantKey: "assistant", input: map[string]any{"id": "x1"}},
		{action: "vapi.create_eval", method: http.MethodPost, path: "/eval", wantKey: "eval", input: map[string]any{"messages": []any{"hi"}}},
		{action: "vapi.update_assistant", method: http.MethodPatch, path: "/assistant/x1", wantKey: "assistant",
			input: map[string]any{"id": "x1", "first_message": "Hello"}},
		{action: "vapi.upload_file", method: http.MethodPost, path: "/file", wantKey: "file", input: vapiTestInput()},
	}

	for _, tc := range cases {
		t.Run(tc.action, func(t *testing.T) {
			t.Parallel()
			executor := newVapiTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
				if r.Method != tc.method || r.URL.Path != tc.path {
					t.Errorf("request = %s %s, want %s %s", r.Method, r.URL.Path, tc.method, tc.path)
				}
				if tc.action == "vapi.upload_file" {
					if err := r.ParseMultipartForm(1 << 20); err != nil {
						t.Fatalf("ParseMultipartForm: %v", err)
					}
					file, _, err := r.FormFile("file")
					if err != nil {
						t.Fatalf("FormFile: %v", err)
					}
					_ = file.Close()
				}
				_, _ = w.Write([]byte(`{"id":"x1"}`))
			})
			out, err := executor.Execute(context.Background(), contract.ExecuteRequest{
				ActionID: tc.action, Credentials: vapiTestCredentials, Input: tc.input,
			})
			if err != nil {
				t.Fatalf("Execute: %v", err)
			}
			result, ok := out.(map[string]any)
			if !ok {
				t.Fatalf("output = %T, want object", out)
			}
			if _, ok := result[tc.wantKey]; !ok {
				t.Fatalf("missing %q in %#v", tc.wantKey, result)
			}
		})
	}
}

func TestVapiValidationAndErrors(t *testing.T) {
	t.Parallel()

	executor := newVapiTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusBadRequest)
		_, _ = w.Write([]byte(`{"message":"invalid vapi-secret"}`))
	})

	_, err := executor.Execute(context.Background(), contract.ExecuteRequest{ActionID: "vapi.list_assistants", Credentials: `bad`})
	providertest.AssertRuntimeCode(t, err, contract.ErrCredentialInvalid.Code)

	_, err = executor.Execute(context.Background(), contract.ExecuteRequest{ActionID: "vapi.get_assistant", Credentials: vapiTestCredentials})
	providertest.AssertRuntimeCode(t, err, contract.ErrInvalidInput.Code)

	_, err = executor.Execute(context.Background(), contract.ExecuteRequest{ActionID: "vapi.create_openai_chat", Credentials: vapiTestCredentials,
		Input: map[string]any{"input": "hi", "stream": true}})
	providertest.AssertRuntimeCode(t, err, contract.ErrInvalidInput.Code)

	_, err = executor.Execute(context.Background(), contract.ExecuteRequest{ActionID: "vapi.unknown", Credentials: vapiTestCredentials})
	providertest.AssertRuntimeCode(t, err, contract.ErrActionNotFound.Code)

	_, err = executor.Execute(context.Background(), contract.ExecuteRequest{ActionID: "vapi.list_assistants", Credentials: vapiTestCredentials})
	providertest.RequireRuntimeStatus(t, err, "provider_error", http.StatusBadRequest)
	if strings.Contains(err.Error(), "vapi-secret") || !strings.Contains(err.Error(), "[REDACTED]") {
		t.Fatalf("secret leaked: %v", err)
	}

	limited := newVapiTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusTooManyRequests)
		_, _ = w.Write([]byte(`{"message":"slow down"}`))
	})
	_, err = limited.Execute(context.Background(), contract.ExecuteRequest{ActionID: "vapi.list_assistants", Credentials: vapiTestCredentials})
	providertest.RequireRuntimeStatus(t, err, "rate_limited", http.StatusTooManyRequests)
}
