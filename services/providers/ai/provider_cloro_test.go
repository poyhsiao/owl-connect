package ai

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/url"
	"testing"

	"app/services/contract"
	"app/services/providers/providertest"
)

const cloroTestCredentials = `{"apiKey":"test-key"}`

func newCloroTestExecutor(t *testing.T, handler http.HandlerFunc) *cloroExecutor {
	t.Helper()

	server := providertest.NewProviderTestServer(t, handler)
	executor := NewCloroExecutor()
	executor.client, executor.baseURL = server.Client(), server.URL

	return executor
}

func TestCloroMonitorChatGPT(t *testing.T) {
	t.Parallel()

	var gotBody map[string]any
	executor := newCloroTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodPost || r.URL.Path != "/v1/monitor/chatgpt" {
			t.Errorf("request = %s %s", r.Method, r.URL.Path)
		}
		if r.Header.Get("Authorization") != "Bearer test-key" {
			t.Errorf("authorization = %q", r.Header.Get("Authorization"))
		}
		_ = json.NewDecoder(r.Body).Decode(&gotBody)
		_, _ = io.WriteString(w, `{"success":true,"result":{"answer":"hi"}}`)
	})

	out, err := executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID:    "cloro.monitor_chatgpt",
		Input:       map[string]any{"prompt": "hello", "country": "US"},
		Credentials: cloroTestCredentials,
	})
	if err != nil {
		t.Fatalf("monitor_chatgpt: %v", err)
	}
	if gotBody["prompt"] != "hello" || gotBody["country"] != "US" {
		t.Fatalf("body = %#v", gotBody)
	}
	if out.(map[string]any)["success"] != true {
		t.Fatalf("payload = %#v", out)
	}
}

func TestCloroListCountries(t *testing.T) {
	t.Parallel()

	var gotQuery url.Values
	executor := newCloroTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		gotQuery = r.URL.Query()
		if r.URL.Path != "/v1/countries" {
			t.Errorf("path = %q", r.URL.Path)
		}
		_, _ = io.WriteString(w, `["US","PT"]`)
	})

	out, err := executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID:    "cloro.list_countries",
		Input:       map[string]any{"model": "google"},
		Credentials: cloroTestCredentials,
	})
	if err != nil {
		t.Fatalf("list_countries: %v", err)
	}
	if gotQuery.Get("model") != "google" {
		t.Errorf("query = %v", gotQuery)
	}
	countries := out.(map[string]any)["countries"].([]any)
	if len(countries) != 2 || countries[0] != "US" {
		t.Fatalf("countries = %#v", countries)
	}
}

func TestCloroGetTask(t *testing.T) {
	t.Parallel()

	executor := newCloroTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		if r.URL.EscapedPath() != "/v1/async/task/task%201" {
			t.Errorf("path = %q", r.URL.EscapedPath())
		}
		_, _ = io.WriteString(w, `{"task":{"id":"task 1","status":"COMPLETED"}}`)
	})

	out, err := executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID:    "cloro.get_task",
		Input:       map[string]any{"taskId": "task 1"},
		Credentials: cloroTestCredentials,
	})
	if err != nil {
		t.Fatalf("get_task: %v", err)
	}
	if out.(map[string]any)["task"].(map[string]any)["status"] != "COMPLETED" {
		t.Fatalf("payload = %#v", out)
	}
}

func TestCloroCreateBatchTasks(t *testing.T) {
	t.Parallel()

	var gotBody []any
	executor := newCloroTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		_ = json.NewDecoder(r.Body).Decode(&gotBody)
		_, _ = io.WriteString(w, `{"success":true,"summary":{"total":1,"succeeded":1,"failed":0},"results":[]}`)
	})

	if _, err := executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID:    "cloro.create_batch_tasks",
		Input:       map[string]any{"tasks": []any{map[string]any{"taskType": "GEMINI", "payload": map[string]any{"prompt": "hi"}}}},
		Credentials: cloroTestCredentials,
	}); err != nil {
		t.Fatalf("create_batch_tasks: %v", err)
	}
	if len(gotBody) != 1 || gotBody[0].(map[string]any)["taskType"] != "GEMINI" {
		t.Fatalf("body = %#v", gotBody)
	}
}

func TestCloroInputErrors(t *testing.T) {
	t.Parallel()

	executor := newCloroTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		t.Errorf("unexpected request %s", r.URL.Path)
	})

	_, err := executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID: "cloro.get_task", Credentials: cloroTestCredentials,
	})
	providertest.RequireRuntimeStatus(t, err, "invalid_input", http.StatusUnprocessableEntity)
}

func TestCloroUpstreamError(t *testing.T) {
	t.Parallel()

	executor := newCloroTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusInternalServerError)
		_, _ = io.WriteString(w, `{"error":{"code":"BOOM","message":"bad test-key"}}`)
	})

	_, err := executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID:    "cloro.get_credits",
		Credentials: cloroTestCredentials,
	})
	providertest.RequireRuntimeStatus(t, err, "provider_error", http.StatusBadGateway)
	if got := err.Error(); got != "Cloro request failed (500): BOOM: bad [REDACTED]" {
		t.Fatalf("message = %q", got)
	}
}

func TestCloroCredentialErrors(t *testing.T) {
	t.Parallel()

	executor := newCloroTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		t.Errorf("unexpected request %s", r.URL.Path)
	})

	for _, credentials := range []string{"", "not json", `{"apiKey":" "}`} {
		_, err := executor.Execute(context.Background(), contract.ExecuteRequest{
			ActionID: "cloro.get_credits", Credentials: credentials,
		})
		providertest.RequireRuntimeStatus(t, err, "connection_credential_invalid", http.StatusUnprocessableEntity)
	}
}

func TestCloroUnknownAction(t *testing.T) {
	t.Parallel()

	executor := NewCloroExecutor()
	_, err := executor.Execute(context.Background(), contract.ExecuteRequest{ActionID: "cloro.nope"})
	providertest.AssertRuntimeCode(t, err, "action_not_found")
}
