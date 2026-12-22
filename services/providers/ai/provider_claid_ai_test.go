package ai

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"testing"

	"app/services/contract"
	"app/services/providers/providertest"
)

func TestClaidAIExecutor(t *testing.T) {
	t.Parallel()

	var authorization string
	var editBody map[string]any
	server := providertest.NewProviderTestServer(t, func(w http.ResponseWriter, r *http.Request) {
		authorization = r.Header.Get("Authorization")
		switch {
		case r.Method == http.MethodPost && r.URL.Path == "/v1/image/edit":
			_ = json.NewDecoder(r.Body).Decode(&editBody)
			_, _ = io.WriteString(w, `{"data":{"input":{"ext":"png","mps":1.5,"mime":"image/png","format":"png","width":10,"height":20},"output":{"ext":"png","mps":1.5,"mime":"image/png","format":"png","width":10,"height":20,"tmp_url":"https://cdn.example/out.png"},"profiling":{"ms":3}}}`)
		case r.Method == http.MethodPost && r.URL.Path == "/v1/image/edit/async":
			_, _ = io.WriteString(w, `{"data":{"id":7,"status":"queued","result_url":null,"created_at":"2026-01-01","request":{"input":"https://example.com/a.png","operations":{"resize":{}}},"errors":[]}}`)
		case r.Method == http.MethodGet && r.URL.Path == "/v1/image/edit/async/7":
			_, _ = io.WriteString(w, `{"data":{"id":7,"status":"done","result_url":"https://cdn.example/result.png","created_at":"2026-01-01","request":{"input":"https://example.com/a.png","operations":{"resize":{}}},"errors":[],"result":{"input_object":{"ext":"png","mps":1,"mime":"image/png","format":"png","width":10,"height":20},"output_object":{"ext":"png","mps":1,"mime":"image/png","format":"png","width":5,"height":10}}}}`)
		default:
			w.WriteHeader(http.StatusNotFound)
			_, _ = io.WriteString(w, `{"message":"missing"}`)
		}
	})

	executor := NewClaidAIExecutor()
	executor.client, executor.baseURL = server.Client(), server.URL+"/v1"

	out, err := executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID:    "claid_ai.edit_image",
		Credentials: `{"apiKey":"secret"}`,
		Input:       map[string]any{"input": "https://example.com/a.png", "operations": map[string]any{"resize": map[string]any{}}},
	})
	if err != nil {
		t.Fatalf("edit_image: %v", err)
	}
	if authorization != "Bearer secret" || editBody["input"] != "https://example.com/a.png" {
		t.Fatalf("authorization = %q, body = %#v", authorization, editBody)
	}
	result := out.(map[string]any)["result"].(map[string]any)
	output := result["output"].(map[string]any)
	if output["tmp_url"] != "https://cdn.example/out.png" || output["width"] != 10 {
		t.Fatalf("result = %#v", result)
	}

	out, err = executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID:    "claid_ai.submit_edit_image",
		Credentials: `{"apiKey":"secret"}`,
		Input:       map[string]any{"input": "https://example.com/a.png", "operations": map[string]any{"resize": map[string]any{}}},
	})
	if err != nil {
		t.Fatalf("submit_edit_image: %v", err)
	}
	task := out.(map[string]any)["task"].(map[string]any)
	if task["id"] != 7 || task["status"] != "queued" || task["result_url"] != nil {
		t.Fatalf("task = %#v", task)
	}

	out, err = executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID:    "claid_ai.get_edit_task",
		Credentials: `{"apiKey":"secret"}`,
		Input:       map[string]any{"taskId": float64(7)},
	})
	if err != nil {
		t.Fatalf("get_edit_task: %v", err)
	}
	task = out.(map[string]any)["task"].(map[string]any)
	if task["status"] != "done" || task["result_url"] != "https://cdn.example/result.png" {
		t.Fatalf("task = %#v", task)
	}

	_, err = executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID:    "claid_ai.get_edit_task",
		Credentials: `{"apiKey":"secret"}`,
		Input:       map[string]any{"taskId": "seven"},
	})
	providertest.AssertRuntimeCode(t, err, "invalid_input")

	_, err = executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID:    "claid_ai.edit_image",
		Credentials: `{"apiKey":"secret"}`,
		Input:       map[string]any{"operations": map[string]any{}},
	})
	providertest.AssertRuntimeCode(t, err, "invalid_input")

	_, err = executor.Execute(context.Background(), contract.ExecuteRequest{ActionID: "claid_ai.edit_image"})
	providertest.AssertRuntimeCode(t, err, "connection_credential_invalid")

	_, err = executor.Execute(context.Background(), contract.ExecuteRequest{ActionID: "claid_ai.unknown", Credentials: `{"apiKey":"secret"}`})
	providertest.AssertRuntimeCode(t, err, "action_not_found")

	errorServer := providertest.NewProviderTestServer(t, func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusTooManyRequests)
		_, _ = io.WriteString(w, `{"message":"slow"}`)
	})
	executor.client, executor.baseURL = errorServer.Client(), errorServer.URL+"/v1"
	_, err = executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID:    "claid_ai.edit_image",
		Credentials: `{"apiKey":"secret"}`,
		Input:       map[string]any{"input": "https://example.com/a.png", "operations": map[string]any{}},
	})
	providertest.AssertRuntimeCode(t, err, "rate_limited")
}
