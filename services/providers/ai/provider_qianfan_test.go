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

const qianfanTestCredentials = `{"apiKey":"qianfan-secret"}`

func newQianfanTestExecutor(t *testing.T, handler http.HandlerFunc) *qianfanExecutor {
	t.Helper()
	server := providertest.NewProviderTestServer(t, handler)
	executor := NewQianfanExecutor()
	executor.client, executor.baseURL, executor.originURL = server.Client(), server.URL+"/v2", server.URL
	return executor
}

func TestQianfanActions(t *testing.T) {
	t.Parallel()

	cases := []struct {
		action     string
		input      map[string]any
		wantMethod string
		wantPath   string
		wantBody   map[string]any
	}{
		{action: "qianfan.list_models", wantPath: "/v2/models"},
		{action: "qianfan.create_chat_completion", input: map[string]any{"model": "ERNIE-4.0", "messages": []any{map[string]any{"role": "user", "content": "hi"}}}, wantMethod: http.MethodPost, wantPath: "/v2/chat/completions", wantBody: map[string]any{"model": "ERNIE-4.0"}},
		{action: "qianfan.create_completion", input: map[string]any{"model": "ERNIE", "prompt": "hi"}, wantMethod: http.MethodPost, wantPath: "/v2/completions"},
		{action: "qianfan.create_ai_search_completion", input: map[string]any{"messages": []any{}}, wantMethod: http.MethodPost, wantPath: "/v2/ai_search/chat/completions"},
		{action: "qianfan.create_embeddings", input: map[string]any{"input": "hi"}, wantMethod: http.MethodPost, wantPath: "/v2/embeddings"},
		{action: "qianfan.rerank", input: map[string]any{"query": "hi"}, wantMethod: http.MethodPost, wantPath: "/v2/rerank"},
		{action: "qianfan.run_paddleocr_vl", input: map[string]any{"image": "x"}, wantMethod: http.MethodPost, wantPath: "/v2/ocr/paddleocr", wantBody: map[string]any{"model": "paddleocr-vl-0.9b"}},
		{action: "qianfan.run_pp_structure_v3", input: map[string]any{"image": "x"}, wantMethod: http.MethodPost, wantPath: "/v2/ocr/paddleocr", wantBody: map[string]any{"model": "pp-structurev3"}},
		{action: "qianfan.create_image_generation", input: map[string]any{"prompt": "cat"}, wantMethod: http.MethodPost, wantPath: "/v2/images/generations"},
		{action: "qianfan.create_air_image_generation", input: map[string]any{"prompt": "cat"}, wantMethod: http.MethodPost, wantPath: "/v2/musesteamer/images/generations", wantBody: map[string]any{"model": "musesteamer-air-image"}},
		{action: "qianfan.create_video_generation_task", input: map[string]any{"prompt": "cat"}, wantMethod: http.MethodPost, wantPath: "/video/generations"},
		{action: "qianfan.get_video_generation_task", input: map[string]any{"task_id": "task-1"}, wantPath: "/video/generations?task_id=task-1"},
		{action: "qianfan.cancel_video_generation_task", input: map[string]any{"task_id": "task-1"}, wantMethod: http.MethodDelete, wantPath: "/video/generations?task_id=task-1"},
		{action: "qianfan.list_video_generation_tasks", input: map[string]any{"status": "Succeeded"}, wantPath: "/video/generations/list?filter.status=Succeeded"},
		{action: "qianfan.upload_file", input: map[string]any{"file": map[string]any{"filename": "a.txt", "content": "hello"}, "purpose": "batch"}, wantMethod: http.MethodPost, wantPath: "/v2/files"},
		{action: "qianfan.list_files", input: map[string]any{"limit": 5}, wantPath: "/v2/files?limit=5"},
		{action: "qianfan.get_file_content", input: map[string]any{"file_id": "file/1"}, wantPath: "/v2/files/file%2F1/content"},
		{action: "qianfan.create_batch", input: map[string]any{"input_file_id": "f1"}, wantMethod: http.MethodPost, wantPath: "/v2/batches"},
		{action: "qianfan.cancel_batch", input: map[string]any{"batch_id": "b1"}, wantMethod: http.MethodPost, wantPath: "/v2/batches/b1/cancel"},
		{action: "qianfan.get_batch", input: map[string]any{"batch_id": "b1"}, wantPath: "/v2/batches/b1"},
		{action: "qianfan.list_batches", input: map[string]any{"limit": 2}, wantPath: "/v2/batches?limit=2"},
		{action: "qianfan.create_response", input: map[string]any{"model": "ERNIE"}, wantMethod: http.MethodPost, wantPath: "/v2/responses"},
		{action: "qianfan.get_response", input: map[string]any{"response_id": "resp-1"}, wantPath: "/v2/responses/resp-1"},
		{action: "qianfan.delete_response", input: map[string]any{"response_id": "resp-1"}, wantMethod: http.MethodDelete, wantPath: "/v2/responses/resp-1"},
		{action: "qianfan.list_response_input_items", input: map[string]any{"response_id": "resp-1", "limit": 3}, wantPath: "/v2/responses/resp-1/input_items?limit=3"},
	}

	for _, tc := range cases {
		t.Run(tc.action, func(t *testing.T) {
			t.Parallel()
			method := tc.wantMethod
			if method == "" {
				method = http.MethodGet
			}
			wantURL := strings.SplitN(tc.wantPath, "?", 2)[0]
			executor := newQianfanTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
				if r.Method != method || r.URL.EscapedPath() != wantURL {
					t.Errorf("request = %s %s, want %s %s", r.Method, r.URL.EscapedPath(), method, wantURL)
				}
				if got := r.Header.Get("Authorization"); got != "Bearer qianfan-secret" {
					t.Errorf("authorization = %q", got)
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
				if tc.action == "qianfan.get_file_content" {
					_, _ = w.Write([]byte("file body"))
					return
				}
				if tc.action == "qianfan.upload_file" {
					if err := r.ParseMultipartForm(1 << 20); err != nil {
						t.Errorf("parse multipart: %v", err)
					}
					if r.Form.Get("purpose") != "batch" {
						t.Errorf("purpose = %q", r.Form.Get("purpose"))
					}
					file, _, err := r.FormFile("file")
					if err != nil {
						t.Errorf("multipart file: %v", err)
					} else {
						content, _ := io.ReadAll(file)
						_ = file.Close()
						if string(content) != "hello" {
							t.Errorf("file content = %q", content)
						}
					}
				}
				_, _ = w.Write([]byte(`{"id":"result-1","data":[]}`))
			})
			out, err := executor.Execute(context.Background(), contract.ExecuteRequest{
				ActionID: tc.action, Credentials: qianfanTestCredentials, Input: tc.input,
			})
			if err != nil {
				t.Fatalf("Execute: %v", err)
			}
			if tc.action == "qianfan.get_file_content" {
				result, ok := out.(map[string]any)
				if !ok || result["content"] != "file body" {
					t.Fatalf("unexpected file content result: %#v", out)
				}
			} else if _, ok := out.(map[string]any); !ok {
				t.Fatalf("output = %T, want object", out)
			}
		})
	}
}

func TestQianfanValidationAndErrors(t *testing.T) {
	t.Parallel()

	executor := newQianfanTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusBadRequest)
		_, _ = w.Write([]byte(`{"error":{"message":"qianfan-secret bad request"}}`))
	})

	_, err := executor.Execute(context.Background(), contract.ExecuteRequest{ActionID: "qianfan.list_models", Credentials: `bad`})
	providertest.AssertRuntimeCode(t, err, contract.ErrCredentialInvalid.Code)

	_, err = executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID: "qianfan.create_chat_completion", Credentials: qianfanTestCredentials,
		Input: map[string]any{"stream": true},
	})
	providertest.AssertRuntimeCode(t, err, contract.ErrInvalidInput.Code)

	_, err = executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID: "qianfan.get_batch", Credentials: qianfanTestCredentials,
	})
	providertest.AssertRuntimeCode(t, err, contract.ErrInvalidInput.Code)

	_, err = executor.Execute(context.Background(), contract.ExecuteRequest{ActionID: "qianfan.list_models", Credentials: qianfanTestCredentials})
	providertest.AssertRuntimeCode(t, err, contract.ErrInvalidInput.Code)
	if !strings.Contains(err.Error(), "[REDACTED]") || strings.Contains(err.Error(), "qianfan-secret") {
		t.Fatalf("secret leaked: %v", err)
	}

	_, err = executor.Execute(context.Background(), contract.ExecuteRequest{ActionID: "qianfan.unknown", Credentials: qianfanTestCredentials})
	providertest.AssertRuntimeCode(t, err, contract.ErrActionNotFound.Code)

	limited := newQianfanTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusTooManyRequests)
		_, _ = w.Write([]byte(`{"message":"slow down"}`))
	})
	_, err = limited.Execute(context.Background(), contract.ExecuteRequest{ActionID: "qianfan.list_models", Credentials: qianfanTestCredentials})
	providertest.RequireRuntimeStatus(t, err, "rate_limited", http.StatusTooManyRequests)
}
