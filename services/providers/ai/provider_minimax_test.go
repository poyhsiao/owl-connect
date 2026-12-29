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

const minimaxTestCredentials = `{"apiKey":"minimax-secret"}`

func newMinimaxTestExecutor(t *testing.T, handler http.HandlerFunc) *minimaxExecutor {
	t.Helper()

	server := providertest.NewProviderTestServer(t, handler)
	executor := NewMinimaxExecutor()
	executor.client, executor.baseURL = server.Client(), server.URL

	return executor
}

func TestMinimaxActions(t *testing.T) {
	t.Parallel()

	cases := []struct {
		action, method, path string
		input                map[string]any
	}{
		{"minimax.list_models", http.MethodGet, "/v1/models", map[string]any{}},
		{"minimax.retrieve_model", http.MethodGet, "/v1/models/MiniMax-M3.1-Flash", map[string]any{"modelId": "MiniMax-M3.1-Flash"}},
		{"minimax.create_response", http.MethodPost, "/v1/responses", map[string]any{"input": "hello"}},
		{"minimax.estimate_input_tokens", http.MethodPost, "/v1/responses/input_tokens", map[string]any{"input": "hello"}},
		{"minimax.create_video_generation_v2", http.MethodPost, "/v2/video_generation", map[string]any{"model": "MiniMax-Hailuo-02"}},
		{"minimax.text_to_video", http.MethodPost, "/v1/video_generation", map[string]any{"prompt": "a cat"}},
		{"minimax.image_to_video", http.MethodPost, "/v1/video_generation", map[string]any{"prompt": "a cat"}},
		{"minimax.query_video_generation", http.MethodGet, "/v1/query/video_generation?task_id=task-1", map[string]any{"task_id": "task-1"}},
		{"minimax.query_video_generation_v2", http.MethodGet, "/v2/query/video_generation/task-1", map[string]any{"task_id": "task-1"}},
		{"minimax.list_video_generation_v2", http.MethodGet, "/v2/query/video_generation?page_num=1", map[string]any{"page_num": 1}},
		{"minimax.delete_video_generation_v2", http.MethodDelete, "/v2/video_generation/task-1", map[string]any{"task_id": "task-1"}},
		{"minimax.download_video", http.MethodGet, "/v1/files/retrieve?file_id=file-1", map[string]any{"file_id": "file-1"}},
		{"minimax.text_to_audio", http.MethodPost, "/v1/t2a_v2", map[string]any{"text": "hello"}},
	}

	for _, tc := range cases {
		t.Run(tc.action, func(t *testing.T) {
			var gotMethod, gotPath, gotAuth string
			var body map[string]any
			executor := newMinimaxTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
				gotMethod, gotPath, gotAuth = r.Method, r.URL.RequestURI(), r.Header.Get("Authorization")
				raw, _ := io.ReadAll(r.Body)
				_ = json.Unmarshal(raw, &body)
				_, _ = io.WriteString(w, `{"ok":true}`)
			})
			out, err := executor.Execute(context.Background(), contract.ExecuteRequest{
				ActionID: tc.action, Input: tc.input, Credentials: minimaxTestCredentials,
			})
			if err != nil {
				t.Fatalf("%s: %v", tc.action, err)
			}
			if gotMethod != tc.method || gotPath != tc.path || gotAuth != "Bearer minimax-secret" {
				t.Errorf("request = %s %s auth=%q", gotMethod, gotPath, gotAuth)
			}
			if tc.action == "minimax.create_response" {
				if body["model"] != minimaxDefaultModel {
					t.Errorf("body = %#v", body)
				}
			}
			payload, ok := out.(map[string]any)
			if !ok || payload["ok"] != true {
				t.Fatalf("payload = %#v", out)
			}
		})
	}
}

func TestMinimaxRegionAndErrors(t *testing.T) {
	t.Parallel()

	if region, err := minimaxRegion(`{"region":"china"}`); err != nil || region != "china" {
		t.Fatalf("region = %q, %v", region, err)
	}
	if _, err := minimaxRegion(`{"region":"mars"}`); err == nil {
		t.Fatal("expected invalid region error")
	}

	executor := newMinimaxTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusForbidden)
		_, _ = io.WriteString(w, `{"base_resp":{"status_code":1004,"status_msg":"denied minimax-secret"}}`)
	})

	_, err := executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID: "minimax.create_response", Input: map[string]any{"stream": true}, Credentials: minimaxTestCredentials,
	})
	providertest.AssertRuntimeCode(t, err, contract.ErrInvalidInput.Code)

	_, err = executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID: "minimax.retrieve_model", Input: map[string]any{}, Credentials: minimaxTestCredentials,
	})
	providertest.AssertRuntimeCode(t, err, contract.ErrInvalidInput.Code)

	_, err = executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID: "minimax.list_models", Credentials: `{}`,
	})
	providertest.AssertRuntimeCode(t, err, contract.ErrCredentialInvalid.Code)

	_, err = executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID: "minimax.unknown", Credentials: minimaxTestCredentials,
	})
	providertest.AssertRuntimeCode(t, err, contract.ErrActionNotFound.Code)

	_, err = executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID: "minimax.list_models", Credentials: minimaxTestCredentials,
	})
	providertest.AssertRuntimeCode(t, err, contract.ErrCredentialInvalid.Code)
	if !strings.Contains(err.Error(), "[REDACTED]") || strings.Contains(err.Error(), "minimax-secret") {
		t.Fatalf("secret leaked: %v", err)
	}
}
