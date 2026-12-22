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

func TestKlingExecutor(t *testing.T) {
	t.Parallel()

	var authorization string
	var submitBody map[string]any
	var taskQuery string
	server := providertest.NewProviderTestServer(t, func(w http.ResponseWriter, r *http.Request) {
		authorization = r.Header.Get("Authorization")
		switch {
		case r.Method == http.MethodPost && r.URL.Path == "/text-to-video/kling-3.0":
			_ = json.NewDecoder(r.Body).Decode(&submitBody)
			_, _ = io.WriteString(w, `{"code":0,"data":{"id":"task-1"}}`)
		case r.Method == http.MethodGet && r.URL.Path == "/tasks":
			taskQuery = r.URL.Query().Get("task_ids")
			_, _ = io.WriteString(w, `{"code":0,"data":[{"id":"task-1","status":"succeeded","create_time":10,"update_time":20,"outputs":[{"type":"video","url":"https://cdn.example/video.mp4","duration":"5"}]}]}`)
		default:
			w.WriteHeader(http.StatusNotFound)
			_, _ = io.WriteString(w, `{"code":1203,"message":"missing"}`)
		}
	})

	executor := NewKlingExecutor()
	executor.client, executor.baseURL = server.Client(), server.URL

	out, err := executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID:    "kling.submit_video_generation",
		Credentials: `{"apiKey":"secret"}`,
		Input:       map[string]any{"prompt": "a cat"},
	})
	if err != nil {
		t.Fatalf("submit: %v", err)
	}
	if out.(map[string]any)["taskId"] != "task-1" || authorization != "Bearer secret" {
		t.Fatalf("submit out = %#v, authorization = %q", out, authorization)
	}
	settings := submitBody["settings"].(map[string]any)
	if settings["resolution"] != "720p" || settings["aspect_ratio"] != "16:9" || settings["duration"] != float64(5) || settings["multi_shot"] != false {
		t.Fatalf("submit body = %#v", submitBody)
	}

	out, err = executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID:    "kling.get_video_generation",
		Credentials: `{"apiKey":"secret"}`,
		Input:       map[string]any{"taskId": "task-1"},
	})
	if err != nil {
		t.Fatalf("get: %v", err)
	}
	task := out.(map[string]any)
	if task["state"] != "succeeded" || task["videoUrl"] != "https://cdn.example/video.mp4" || task["duration"] != float64(5) {
		t.Fatalf("task = %#v", task)
	}
	if taskQuery != "task-1" {
		t.Fatalf("task query = %q", taskQuery)
	}

	for name, input := range map[string]map[string]any{
		"prompt required":    {},
		"bad model":          {"model": "other", "prompt": "x"},
		"bad resolution":     {"resolution": "8k", "prompt": "x"},
		"bad duration":       {"duration": 2, "prompt": "x"},
		"turbo rejects 4k":   {"model": "kling-3.0-turbo", "resolution": "4k", "prompt": "x"},
		"bad media role":     {"media": []any{map[string]any{"role": "other", "url": "https://example.com/a.png"}}, "prompt": "x"},
		"bad media url":      {"media": []any{map[string]any{"role": "first_frame", "url": "ftp://example.com/a.png"}}, "prompt": "x"},
		"custom needs shots": {"multiShot": map[string]any{"mode": "custom"}},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			_, err := executor.Execute(context.Background(), contract.ExecuteRequest{
				ActionID:    "kling.submit_video_generation",
				Credentials: `{"apiKey":"secret"}`,
				Input:       input,
			})
			providertest.AssertRuntimeCode(t, err, "invalid_input")
		})
	}

	_, err = executor.Execute(context.Background(), contract.ExecuteRequest{ActionID: "kling.submit_video_generation"})
	providertest.AssertRuntimeCode(t, err, "connection_credential_invalid")

	_, err = executor.Execute(context.Background(), contract.ExecuteRequest{ActionID: "kling.get_video_generation", Credentials: `{"apiKey":"secret"}`})
	providertest.AssertRuntimeCode(t, err, "invalid_input")

	_, err = executor.Execute(context.Background(), contract.ExecuteRequest{ActionID: "kling.unknown", Credentials: `{"apiKey":"secret"}`})
	providertest.AssertRuntimeCode(t, err, "action_not_found")

	for name, tc := range map[string]struct {
		status  int
		body    string
		wantErr string
	}{
		"rate limited": {status: http.StatusTooManyRequests, body: `{"code":1302,"message":"slow"}`, wantErr: "rate_limited"},
		"bad request":  {status: http.StatusBadRequest, body: `{"code":1200,"message":"bad"}`, wantErr: "invalid_input"},
		"credential":   {status: http.StatusForbidden, body: `{"code":1002,"message":"bad key"}`, wantErr: "provider_error"},
		"unknown":      {status: http.StatusInternalServerError, body: `{"code":9999,"message":"boom"}`, wantErr: "provider_error"},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			errorServer := providertest.NewProviderTestServer(t, func(w http.ResponseWriter, r *http.Request) {
				w.WriteHeader(tc.status)
				_, _ = io.WriteString(w, tc.body)
			})
			executor := NewKlingExecutor()
			executor.client, executor.baseURL = errorServer.Client(), errorServer.URL
			_, err := executor.Execute(context.Background(), contract.ExecuteRequest{
				ActionID:    "kling.submit_video_generation",
				Credentials: `{"apiKey":"secret"}`,
				Input:       map[string]any{"prompt": "x"},
			})
			providertest.AssertRuntimeCode(t, err, tc.wantErr)
		})
	}
}
