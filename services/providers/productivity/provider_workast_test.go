package productivity

import (
	"context"
	"io"
	"net/http"
	"strings"
	"testing"

	"app/services/contract"
	"app/services/providers/providertest"
)

const workastTestCredentials = `{"apiKey":"workast-secret"}`

func newWorkastTestExecutor(t *testing.T, handler http.HandlerFunc) *workastExecutor {
	t.Helper()
	server := providertest.NewProviderTestServer(t, handler)
	executor := NewWorkastExecutor()
	executor.client, executor.baseURL = server.Client(), server.URL
	return executor
}

func TestWorkastActions(t *testing.T) {
	t.Parallel()
	var gotMethod, gotPath, gotAuth, gotQuery, gotBody string
	executor := newWorkastTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		gotMethod, gotPath, gotAuth, gotQuery = r.Method, r.URL.Path, r.Header.Get("Authorization"), r.URL.RawQuery
		raw, _ := io.ReadAll(r.Body)
		gotBody = string(raw)
		switch {
		case r.URL.Path == "/user/me":
			_, _ = w.Write([]byte(`{"id":"u1","name":"Ada"}`))
		case r.URL.Path == "/list" && r.Method == http.MethodGet:
			_, _ = w.Write([]byte(`[{"id":"s1","name":"Space"}]`))
		case r.URL.Path == "/list/s1" && r.Method == http.MethodGet:
			_, _ = w.Write([]byte(`{"id":"s1","name":"Space"}`))
		case r.URL.Path == "/list/s1/task" && r.Method == http.MethodGet:
			_, _ = w.Write([]byte(`[{"id":"t1","text":"Task"}]`))
		case r.URL.Path == "/list/s1/task" && r.Method == http.MethodPost:
			_, _ = w.Write([]byte(`{"id":"t2","text":"New"}`))
		case r.URL.Path == "/task/t1" && r.Method == http.MethodGet:
			_, _ = w.Write([]byte(`{"id":"t1","text":"Task"}`))
		case r.URL.Path == "/task/t1" && r.Method == http.MethodPatch:
			_, _ = w.Write([]byte(`{"id":"t1","text":"Updated"}`))
		case r.URL.Path == "/task/t1/done":
			_, _ = w.Write([]byte(`{"id":"t1","completed":true}`))
		default:
			w.WriteHeader(http.StatusNotFound)
		}
	})

	out, err := executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID: "workast.get_my_details", Credentials: workastTestCredentials,
	})
	if err != nil || gotPath != "/user/me" || gotAuth != "Bearer workast-secret" ||
		out.(map[string]any)["user"].(map[string]any)["name"] != "Ada" {
		t.Fatalf("get_my_details: err=%v path=%s auth=%s out=%#v", err, gotPath, gotAuth, out)
	}

	out, err = executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID: "workast.search_spaces", Credentials: workastTestCredentials,
		Input: map[string]any{"limit": float64(5), "onlyUserLists": true},
	})
	if err != nil || len(out.(map[string]any)["spaces"].([]any)) != 1 || !strings.Contains(gotQuery, "limit=5") {
		t.Fatalf("search_spaces: err=%v query=%s out=%#v", err, gotQuery, out)
	}

	out, err = executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID: "workast.get_space_details", Credentials: workastTestCredentials,
		Input: map[string]any{"spaceId": "s1"},
	})
	if err != nil || gotPath != "/list/s1" || out.(map[string]any)["space"].(map[string]any)["id"] != "s1" {
		t.Fatalf("get_space_details: err=%v path=%s out=%#v", err, gotPath, out)
	}

	out, err = executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID: "workast.get_space_tasks", Credentials: workastTestCredentials,
		Input: map[string]any{"spaceId": "s1", "statusIs": "open"},
	})
	if err != nil || gotPath != "/list/s1/task" || !strings.Contains(gotQuery, "statusIs=open") ||
		len(out.(map[string]any)["tasks"].([]any)) != 1 {
		t.Fatalf("get_space_tasks: err=%v path=%s query=%s out=%#v", err, gotPath, gotQuery, out)
	}

	out, err = executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID: "workast.get_task_details", Credentials: workastTestCredentials,
		Input: map[string]any{"taskId": "t1"},
	})
	if err != nil || gotPath != "/task/t1" || out.(map[string]any)["task"].(map[string]any)["id"] != "t1" {
		t.Fatalf("get_task_details: err=%v path=%s out=%#v", err, gotPath, out)
	}

	out, err = executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID: "workast.create_task", Credentials: workastTestCredentials,
		Input: map[string]any{"spaceId": "s1", "text": "New", "description": "desc", "assignedTo": "u1"},
	})
	if err != nil || gotMethod != http.MethodPost || gotPath != "/list/s1/task" ||
		!strings.Contains(gotBody, `"text":"New"`) || !strings.Contains(gotBody, `"assignedTo":"u1"`) ||
		strings.Contains(gotBody, `"spaceId"`) || out.(map[string]any)["task"].(map[string]any)["id"] != "t2" {
		t.Fatalf("create_task: err=%v method=%s path=%s body=%s out=%#v", err, gotMethod, gotPath, gotBody, out)
	}

	out, err = executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID: "workast.update_task", Credentials: workastTestCredentials,
		Input: map[string]any{"taskId": "t1", "text": "Updated"},
	})
	if err != nil || gotMethod != http.MethodPatch || gotBody != `{"text":"Updated"}` ||
		out.(map[string]any)["task"].(map[string]any)["text"] != "Updated" {
		t.Fatalf("update_task: err=%v method=%s body=%s out=%#v", err, gotMethod, gotBody, out)
	}

	out, err = executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID: "workast.complete_task", Credentials: workastTestCredentials,
		Input: map[string]any{"taskId": "t1"},
	})
	if err != nil || gotPath != "/task/t1/done" || out.(map[string]any)["task"].(map[string]any)["completed"] != true {
		t.Fatalf("complete_task: err=%v path=%s out=%#v", err, gotPath, out)
	}
}

func TestWorkastValidationAndErrors(t *testing.T) {
	t.Parallel()
	executor := newWorkastTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusUnauthorized)
		_, _ = w.Write([]byte(`{"message":"invalid token workast-secret"}`))
	})

	for _, action := range []string{"workast.get_space_details", "workast.get_space_tasks", "workast.create_task"} {
		_, err := executor.Execute(context.Background(), contract.ExecuteRequest{
			ActionID: action, Credentials: workastTestCredentials,
		})
		providertest.AssertRuntimeCode(t, err, contract.ErrInvalidInput.Code)
	}
	for _, action := range []string{"workast.get_task_details", "workast.update_task", "workast.complete_task"} {
		_, err := executor.Execute(context.Background(), contract.ExecuteRequest{
			ActionID: action, Credentials: workastTestCredentials,
		})
		providertest.AssertRuntimeCode(t, err, contract.ErrInvalidInput.Code)
	}
	_, err := executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID: "workast.update_task", Input: map[string]any{"taskId": "t1"},
		Credentials: workastTestCredentials,
	})
	providertest.AssertRuntimeCode(t, err, contract.ErrInvalidInput.Code)

	_, err = executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID: "workast.get_my_details", Credentials: workastTestCredentials,
	})
	providertest.RequireRuntimeStatus(t, err, "provider_error", http.StatusBadGateway)
	if strings.Contains(err.Error(), "workast-secret") || !strings.Contains(err.Error(), "[REDACTED]") {
		t.Fatalf("secret leaked: %v", err)
	}
	for _, credentials := range []string{"", "not-json", `{"apiKey":" "}`} {
		_, err = executor.Execute(context.Background(), contract.ExecuteRequest{
			ActionID: "workast.get_my_details", Credentials: credentials,
		})
		providertest.AssertRuntimeCode(t, err, contract.ErrCredentialInvalid.Code)
	}
	_, err = executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID: "workast.unknown", Credentials: workastTestCredentials,
	})
	providertest.AssertRuntimeCode(t, err, contract.ErrActionNotFound.Code)
}
