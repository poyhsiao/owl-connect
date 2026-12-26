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

const supermemoryTestCredentials = `{"apiKey":"memory-secret"}`

func newSupermemoryTestExecutor(t *testing.T, handler http.HandlerFunc) *supermemoryExecutor {
	t.Helper()
	server := providertest.NewProviderTestServer(t, handler)
	executor := NewSupermemoryExecutor()
	executor.client, executor.baseURL = server.Client(), server.URL
	return executor
}

func TestSupermemoryActions(t *testing.T) {
	t.Parallel()

	cases := []struct {
		action     string
		input      map[string]any
		wantMethod string
		wantPath   string
		wantBody   map[string]any
	}{
		{action: "supermemory.create_memories", input: map[string]any{"memories": []any{"fact"}, "containerTag": "main"}, wantMethod: http.MethodPost, wantPath: "/v4/memories"},
		{action: "supermemory.add_document", input: map[string]any{"content": "doc"}, wantMethod: http.MethodPost, wantPath: "/v3/documents"},
		{action: "supermemory.get_document", input: map[string]any{"id": "doc-1"}, wantMethod: http.MethodGet, wantPath: "/v3/documents/doc-1"},
		{action: "supermemory.search", input: map[string]any{"q": "hello", "containerTag": "main"}, wantMethod: http.MethodPost, wantPath: "/v4/search"},
		{action: "supermemory.get_profile", input: map[string]any{"containerTag": "main"}, wantMethod: http.MethodPost, wantPath: "/v4/profile"},
		{action: "supermemory.update_memory", input: map[string]any{"memoryId": "m1", "containerTag": "main", "newContent": "updated"}, wantMethod: http.MethodPatch, wantPath: "/v4/memories", wantBody: map[string]any{"id": "m1", "newContent": "updated"}},
		{action: "supermemory.forget_memory", input: map[string]any{"memoryId": "m1", "containerTag": "main"}, wantMethod: http.MethodDelete, wantPath: "/v4/memories", wantBody: map[string]any{"id": "m1"}},
		{action: "supermemory.delete_document", input: map[string]any{"id": "doc-1"}, wantMethod: http.MethodDelete, wantPath: "/v3/documents/doc-1"},
	}

	for _, tc := range cases {
		t.Run(tc.action, func(t *testing.T) {
			t.Parallel()
			executor := newSupermemoryTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
				if r.Method != tc.wantMethod || r.URL.Path != tc.wantPath {
					t.Errorf("request = %s %s, want %s %s", r.Method, r.URL.Path, tc.wantMethod, tc.wantPath)
				}
				if got := r.Header.Get("Authorization"); got != "Bearer memory-secret" {
					t.Errorf("Authorization = %q", got)
				}
				if tc.wantBody != nil {
					var body map[string]any
					if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
						t.Errorf("decode body: %v", err)
					}
					for key, want := range tc.wantBody {
						if body[key] != want {
							t.Errorf("body[%s] = %v, want %v", key, body[key], want)
						}
					}
				}
				_, _ = w.Write([]byte(`{"id":"1","deleted":true}`))
			})
			out, err := executor.Execute(context.Background(), contract.ExecuteRequest{
				ActionID: tc.action, Credentials: supermemoryTestCredentials, Input: tc.input,
			})
			if err != nil {
				t.Fatalf("Execute: %v", err)
			}
			record, ok := out.(map[string]any)
			if !ok {
				t.Fatalf("output = %T, want object", out)
			}
			if tc.action == "supermemory.delete_document" && record["deleted"] != true {
				t.Fatalf("delete output = %v", record)
			}
		})
	}
}

func TestSupermemoryValidationAndErrors(t *testing.T) {
	t.Parallel()

	executor := newSupermemoryTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusUnauthorized)
		_, _ = w.Write([]byte(`{"message":"memory-secret rejected"}`))
	})
	_, err := executor.Execute(context.Background(), contract.ExecuteRequest{ActionID: "supermemory.get_profile", Credentials: `bad`})
	providertest.AssertRuntimeCode(t, err, contract.ErrCredentialInvalid.Code)

	_, err = executor.Execute(context.Background(), contract.ExecuteRequest{ActionID: "supermemory.get_document", Credentials: supermemoryTestCredentials})
	providertest.AssertRuntimeCode(t, err, contract.ErrInvalidInput.Code)

	_, err = executor.Execute(context.Background(), contract.ExecuteRequest{ActionID: "supermemory.get_profile", Credentials: supermemoryTestCredentials})
	if !strings.Contains(err.Error(), "[REDACTED]") || strings.Contains(err.Error(), "memory-secret") {
		t.Fatalf("secret leaked: %v", err)
	}

	_, err = executor.Execute(context.Background(), contract.ExecuteRequest{ActionID: "supermemory.unknown", Credentials: supermemoryTestCredentials})
	providertest.AssertRuntimeCode(t, err, contract.ErrActionNotFound.Code)

	limited := newSupermemoryTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusTooManyRequests)
		_, _ = w.Write([]byte(`{"message":"slow down"}`))
	})
	_, err = limited.Execute(context.Background(), contract.ExecuteRequest{ActionID: "supermemory.get_profile", Credentials: supermemoryTestCredentials})
	providertest.RequireRuntimeStatus(t, err, "rate_limited", http.StatusTooManyRequests)
}
