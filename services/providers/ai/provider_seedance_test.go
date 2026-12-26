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

const seedanceTestCredentials = `{"apiKey":"seedance-secret"}`

func newSeedanceTestExecutor(t *testing.T, handler http.HandlerFunc) *seedanceExecutor {
	t.Helper()
	server := providertest.NewProviderTestServer(t, handler)
	executor := NewSeedanceExecutor()
	executor.client, executor.baseURL = server.Client(), server.URL
	return executor
}

func TestSeedanceActions(t *testing.T) {
	t.Parallel()

	executor := newSeedanceTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		if got := r.Header.Get("Authorization"); got != "Bearer seedance-secret" {
			t.Errorf("authorization = %q", got)
		}
		switch {
		case r.Method == http.MethodPost && r.URL.Path == "/contents/generations/tasks":
			var body map[string]any
			if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
				t.Errorf("decode body: %v", err)
			}
			if body["model"] != seedanceDefaultModel || body["resolution"] != "720p" {
				t.Errorf("submit body = %#v", body)
			}
			content := body["content"].([]any)
			if len(content) != 2 || content[0].(map[string]any)["text"] != "a cat" {
				t.Errorf("content = %#v", content)
			}
			_, _ = w.Write([]byte(`{"id":"task-1"}`))
		case r.Method == http.MethodGet && r.URL.Path == "/contents/generations/tasks/task-1":
			_, _ = w.Write([]byte(`{"id":"task-1","status":"succeeded","content":{"video_url":"https://video.example/1.mp4"}}`))
		case r.Method == http.MethodGet && r.URL.Path == "/contents/generations/tasks":
			if r.URL.Query().Get("page_num") != "1" || r.URL.Query().Get("filter.status") != "succeeded" {
				t.Errorf("query = %v", r.URL.Query())
			}
			_, _ = w.Write([]byte(`{"items":[{"id":"task-1","status":"succeeded","content":{"video_url":"https://video.example/1.mp4"}}],"total":1}`))
		case r.Method == http.MethodDelete && r.URL.Path == "/contents/generations/tasks/task-1":
			_, _ = w.Write([]byte(`{}`))
		default:
			t.Errorf("unexpected request %s %s", r.Method, r.URL.RequestURI())
			w.WriteHeader(http.StatusNotFound)
		}
	})

	out, err := executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID:    "seedance.submit_video_generation",
		Credentials: seedanceTestCredentials,
		Input:       map[string]any{"prompt": "a cat", "images": []any{map[string]any{"url": "https://img.example/cat.png"}}},
	})
	if err != nil {
		t.Fatalf("submit: %v", err)
	}
	if out.(map[string]any)["taskId"] != "task-1" {
		t.Fatalf("submit output = %#v", out)
	}

	out, err = executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID: "seedance.get_video_generation", Credentials: seedanceTestCredentials,
		Input: map[string]any{"taskId": "task-1"},
	})
	if err != nil {
		t.Fatalf("get: %v", err)
	}
	if out.(map[string]any)["state"] != "succeeded" || out.(map[string]any)["videoUrl"] != "https://video.example/1.mp4" {
		t.Fatalf("get output = %#v", out)
	}

	out, err = executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID: "seedance.list_video_generations", Credentials: seedanceTestCredentials,
		Input: map[string]any{"pageNumber": 1, "status": "succeeded"},
	})
	if err != nil {
		t.Fatalf("list: %v", err)
	}
	if out.(map[string]any)["total"] != 1 || len(out.(map[string]any)["items"].([]any)) != 1 {
		t.Fatalf("list output = %#v", out)
	}

	out, err = executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID: "seedance.delete_video_generation", Credentials: seedanceTestCredentials,
		Input: map[string]any{"taskId": "task-1"},
	})
	if err != nil {
		t.Fatalf("delete: %v", err)
	}
	if out.(map[string]any)["accepted"] != true {
		t.Fatalf("delete output = %#v", out)
	}
}

func TestSeedanceValidationAndErrors(t *testing.T) {
	t.Parallel()

	executor := newSeedanceTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusBadRequest)
		_, _ = w.Write([]byte(`{"message":"seedance-secret rejected"}`))
	})

	_, err := executor.Execute(context.Background(), contract.ExecuteRequest{ActionID: "seedance.get_video_generation", Credentials: `bad`})
	providertest.AssertRuntimeCode(t, err, contract.ErrCredentialInvalid.Code)

	_, err = executor.Execute(context.Background(), contract.ExecuteRequest{ActionID: "seedance.get_video_generation", Credentials: seedanceTestCredentials})
	providertest.AssertRuntimeCode(t, err, contract.ErrInvalidInput.Code)

	_, err = executor.Execute(context.Background(), contract.ExecuteRequest{ActionID: "seedance.submit_video_generation", Credentials: seedanceTestCredentials})
	providertest.AssertRuntimeCode(t, err, contract.ErrInvalidInput.Code)

	_, err = executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID: "seedance.submit_video_generation", Credentials: seedanceTestCredentials,
		Input: map[string]any{"model": seedanceFastModel, "prompt": "hi", "resolution": "1080p"},
	})
	providertest.AssertRuntimeCode(t, err, contract.ErrInvalidInput.Code)

	_, err = executor.Execute(context.Background(), contract.ExecuteRequest{ActionID: "seedance.get_video_generation", Credentials: seedanceTestCredentials, Input: map[string]any{"taskId": "T1"}})
	if err == nil || strings.Contains(err.Error(), "seedance-secret") || !strings.Contains(err.Error(), "[REDACTED]") {
		t.Fatalf("error = %v, want redacted upstream error", err)
	}

	_, err = executor.Execute(context.Background(), contract.ExecuteRequest{ActionID: "seedance.unknown", Credentials: seedanceTestCredentials})
	providertest.AssertRuntimeCode(t, err, contract.ErrActionNotFound.Code)

	limited := newSeedanceTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusTooManyRequests)
		_, _ = w.Write([]byte(`{"message":"slow down"}`))
	})
	_, err = limited.Execute(context.Background(), contract.ExecuteRequest{ActionID: "seedance.get_video_generation", Credentials: seedanceTestCredentials, Input: map[string]any{"taskId": "T1"}})
	providertest.RequireRuntimeStatus(t, err, "rate_limited", http.StatusTooManyRequests)
}
