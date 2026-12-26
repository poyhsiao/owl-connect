package devtools

import (
	"context"
	"encoding/json"
	"net/http"
	"strings"
	"testing"

	"app/services/contract"
	"app/services/providers/providertest"
)

func ffhubTestExecutor(t *testing.T, handler http.HandlerFunc) *ffhubExecutor {
	t.Helper()

	server := providertest.NewProviderTestServer(t, handler)
	executor := NewFfhubExecutor()
	executor.client, executor.baseURL = server.Client(), server.URL

	return executor
}

func ffhubExecute(executor *ffhubExecutor, action string, input map[string]any, credentials string) (any, error) {
	return executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID:    action,
		Input:       input,
		Credentials: credentials,
	})
}

func TestFfhubExecutorActions(t *testing.T) {
	t.Parallel()

	executor := ffhubTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("Authorization") != "Bearer secret" {
			t.Errorf("authorization = %q", r.Header.Get("Authorization"))
		}
		w.Header().Set("Content-Type", "application/json")
		switch {
		case r.Method == http.MethodPost && r.URL.Path == "/tasks":
			var body map[string]any
			if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
				t.Errorf("decode body: %v", err)
			}
			if body["command"] != "ffmpeg -i in.mp4 out.mp4" || body["with_metadata"] != true {
				t.Errorf("body = %#v", body)
			}
			_, _ = w.Write([]byte(`{"task_id":"t1"}`))
		case r.Method == http.MethodGet && r.URL.Path == "/tasks/t1":
			_, _ = w.Write([]byte(`{"task_id":"t1","user_id":"u1","status":"done","progress":100,"outputs":[{"filename":"out.mp4","url":"https://cdn/out.mp4","size":12}]}`))
		case r.Method == http.MethodGet && r.URL.Path == "/tasks":
			if got := r.URL.Query().Get("status"); got != "done" {
				t.Errorf("status = %q", got)
			}
			_, _ = w.Write([]byte(`{"tasks":[{"task_id":"t1","status":"done"}],"total":1}`))
		default:
			t.Errorf("unexpected request %s %s", r.Method, r.URL.Path)
			w.WriteHeader(http.StatusNotFound)
		}
	})

	out, err := ffhubExecute(executor, "ffhub.create_ffmpeg_task", map[string]any{
		"command": "ffmpeg -i in.mp4 out.mp4", "withMetadata": true,
	}, `{"apiKey":"secret"}`)
	if err != nil {
		t.Fatalf("create: %v", err)
	}
	if record, ok := out.(map[string]any); !ok || record["taskId"] != "t1" {
		t.Fatalf("create output = %#v", out)
	}

	out, err = ffhubExecute(executor, "ffhub.get_ffmpeg_task", map[string]any{"taskId": "t1"}, `{"apiKey":"secret"}`)
	if err != nil {
		t.Fatalf("get: %v", err)
	}
	task, ok := out.(map[string]any)["task"].(map[string]any)
	if !ok || task["taskId"] != "t1" || task["status"] != "done" {
		t.Fatalf("get output = %#v", out)
	}
	outputs, ok := task["outputs"].([]any)
	if !ok || len(outputs) != 1 {
		t.Fatalf("outputs = %#v", task["outputs"])
	}

	out, err = ffhubExecute(executor, "ffhub.list_ffmpeg_tasks", map[string]any{"status": "done", "limit": 5}, `{"apiKey":"secret"}`)
	if err != nil {
		t.Fatalf("list: %v", err)
	}
	record := out.(map[string]any)
	if record["total"] != 1 {
		t.Fatalf("list output = %#v", out)
	}
	tasks, ok := record["tasks"].([]any)
	if !ok || len(tasks) != 1 {
		t.Fatalf("tasks = %#v", record["tasks"])
	}
}

func TestFfhubExecutorInputValidation(t *testing.T) {
	t.Parallel()

	executor := ffhubTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		t.Error("upstream must not be called")
	})
	cases := []struct {
		action string
		input  map[string]any
		code   string
	}{
		{"ffhub.unknown", nil, contract.ErrActionNotFound.Code},
		{"ffhub.create_ffmpeg_task", nil, contract.ErrInvalidInput.Code},
		{"ffhub.create_ffmpeg_task", map[string]any{"command": 42}, contract.ErrInvalidInput.Code},
		{"ffhub.get_ffmpeg_task", nil, contract.ErrInvalidInput.Code},
		{"ffhub.list_ffmpeg_tasks", map[string]any{"limit": "5"}, contract.ErrInvalidInput.Code},
	}
	for _, tc := range cases {
		_, err := ffhubExecute(executor, tc.action, tc.input, `{"apiKey":"secret"}`)
		providertest.AssertRuntimeCode(t, err, tc.code)
	}
}

func TestFfhubExecutorCredentialAndUpstreamErrors(t *testing.T) {
	t.Parallel()

	executor := ffhubTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusUnauthorized)
		_, _ = w.Write([]byte(`{"message":"bad secret"}`))
	})
	for _, credentials := range []string{"", "not-json", `{"apiKey":" "}`} {
		_, err := ffhubExecute(executor, "ffhub.get_ffmpeg_task", map[string]any{"taskId": "t1"}, credentials)
		providertest.AssertRuntimeCode(t, err, contract.ErrCredentialInvalid.Code)
	}
	_, err := ffhubExecute(executor, "ffhub.get_ffmpeg_task", map[string]any{"taskId": "t1"}, `{"apiKey":"secret"}`)
	providertest.RequireRuntimeStatus(t, err, "provider_error", http.StatusBadGateway)
	if strings.Contains(err.Error(), "secret") {
		t.Fatalf("secret leaked: %v", err)
	}

	rateLimited := ffhubTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusTooManyRequests)
		_, _ = w.Write([]byte(`{"message":"slow down"}`))
	})
	_, err = ffhubExecute(rateLimited, "ffhub.get_ffmpeg_task", map[string]any{"taskId": "t1"}, `{"apiKey":"secret"}`)
	providertest.RequireRuntimeStatus(t, err, "rate_limited", http.StatusTooManyRequests)
}
