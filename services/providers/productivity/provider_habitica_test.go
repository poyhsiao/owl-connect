package productivity

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"strings"
	"testing"

	"app/services/contract"
	"app/services/providers/providertest"
)

const habiticaTestCredentials = `{"apiKey":"hab_secret","userId":"user_1","xClient":"user_1-oomol"}`

func newHabiticaTestExecutor(t *testing.T, handler http.HandlerFunc) *habiticaExecutor {
	t.Helper()

	server := providertest.NewProviderTestServer(t, handler)
	executor := NewHabiticaExecutor()
	executor.client, executor.baseURL = server.Client(), server.URL

	return executor
}

func TestHabiticaTaskAndTagActions(t *testing.T) {
	t.Parallel()

	var seen []string
	var body map[string]any
	executor := newHabiticaTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		seen = append(seen, r.Method+" "+r.URL.RequestURI())
		for key, want := range map[string]string{
			"x-api-key": "hab_secret", "x-api-user": "user_1", "x-client": "user_1-oomol",
		} {
			if r.Header.Get(key) != want {
				t.Errorf("header %s = %q", key, r.Header.Get(key))
			}
		}
		if r.Method == http.MethodPost || r.Method == http.MethodPut {
			_ = json.NewDecoder(r.Body).Decode(&body)
		}
		_, _ = io.WriteString(w, `{"success":true,"data":{"id":"task_1","text":"Write tests","type":"todo","profile":{"name":"Ada"},"stats":{"lvl":3}}}`)
	})

	out, err := executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID: "habitica.get_user_profile", Credentials: habiticaTestCredentials,
	})
	if err != nil || out.(map[string]any)["user"].(map[string]any)["profileName"] != "Ada" {
		t.Fatalf("get_user_profile = %#v, %v", out, err)
	}
	out, err = executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID: "habitica.create_task", Credentials: habiticaTestCredentials,
		Input: map[string]any{"text": "Write tests", "type": "todo"},
	})
	if err != nil || out.(map[string]any)["task"].(map[string]any)["id"] != "task_1" {
		t.Fatalf("create_task = %#v, %v", out, err)
	}
	if body["text"] != "Write tests" || body["type"] != "todo" {
		t.Fatalf("body = %#v", body)
	}
	out, err = executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID: "habitica.score_task", Credentials: habiticaTestCredentials,
		Input: map[string]any{"taskId": "task_1", "direction": "up"},
	})
	if err != nil || out.(map[string]any)["scoreResult"].(map[string]any)["raw"].(map[string]any)["id"] != "task_1" {
		t.Fatalf("score_task = %#v, %v", out, err)
	}
	out, err = executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID: "habitica.delete_tag", Credentials: habiticaTestCredentials,
		Input: map[string]any{"tagId": "tag 1"},
	})
	if err != nil || out.(map[string]any)["deleted"] != true {
		t.Fatalf("delete_tag = %#v, %v", out, err)
	}
	if len(seen) != 4 || seen[0] != "GET /user" || seen[1] != "POST /tasks/user" ||
		seen[2] != "POST /tasks/task_1/score/up" || seen[3] != "DELETE /tags/tag%201" {
		t.Fatalf("seen = %#v", seen)
	}
}

func TestHabiticaValidationAndErrors(t *testing.T) {
	t.Parallel()

	executor := newHabiticaTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusUnauthorized)
		_, _ = io.WriteString(w, `{"success":false,"message":"invalid hab_secret"}`)
	})

	for _, input := range []map[string]any{nil, {"taskId": "../escape"}} {
		_, err := executor.Execute(context.Background(), contract.ExecuteRequest{
			ActionID: "habitica.get_task", Credentials: habiticaTestCredentials, Input: input,
		})
		providertest.AssertRuntimeCode(t, err, contract.ErrInvalidInput.Code)
	}
	for _, credentials := range []string{
		"", "not-json", `{"apiKey":"hab_secret"}`, `{"apiKey":"hab_secret","userId":"u"}`,
	} {
		_, err := executor.Execute(context.Background(), contract.ExecuteRequest{
			ActionID: "habitica.list_tags", Credentials: credentials,
		})
		providertest.RequireRuntimeStatus(t, err, contract.ErrCredentialInvalid.Code, http.StatusUnprocessableEntity)
	}
	_, err := executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID: "habitica.list_tags", Credentials: habiticaTestCredentials,
	})
	providertest.RequireRuntimeStatus(t, err, "provider_error", http.StatusBadGateway)
	var runtimeError *contract.RuntimeError
	if !errors.As(err, &runtimeError) || strings.Contains(runtimeError.Message, "hab_secret") ||
		!strings.Contains(runtimeError.Message, "[REDACTED]") {
		t.Fatalf("error leaked secret: %v", err)
	}
	_, err = executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID: "habitica.unknown", Credentials: habiticaTestCredentials,
	})
	providertest.AssertRuntimeCode(t, err, contract.ErrActionNotFound.Code)
}
