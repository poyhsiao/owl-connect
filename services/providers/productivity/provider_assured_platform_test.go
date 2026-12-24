package productivity

import (
	"context"
	"io"
	"net/http"
	"testing"

	"app/services/contract"
	"app/services/providers/providertest"
)

const assuredPlatformTestCredentials = `{"apiKey":"key"}`

func assuredPlatformTestExecutor(t *testing.T, handler http.HandlerFunc) *assuredPlatformExecutor {
	t.Helper()

	server := providertest.NewProviderTestServer(t, handler)

	return &assuredPlatformExecutor{client: server.Client(), baseURL: server.URL}
}

func assuredPlatformExecute(executor *assuredPlatformExecutor, action string, input map[string]any, credentials string) (any, error) {
	return executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID:    action,
		Input:       input,
		Credentials: credentials,
	})
}

func TestAssuredPlatformRequests(t *testing.T) {
	t.Parallel()
	var method, path, apiKey string
	var query map[string][]string
	server := providertest.NewProviderTestServer(t, func(w http.ResponseWriter, r *http.Request) {
		method, path, apiKey = r.Method, r.URL.Path, r.Header.Get("x-api-key")
		query = r.URL.Query()
		switch r.URL.Path {
		case "/api/v1/users/logged-in-user-details/":
			_, _ = io.WriteString(w, `{"id":"u1","first_name":"Ada","last_name":"Lovelace","email":"ada@example.com"}`)
		case "/api/v1/task-management/tasks/":
			_, _ = io.WriteString(w, `{"count":2,"next":"https://next.example.com","previous":null,"results":[{"id":"t1"},{"id":"t2"}]}`)
		case "/api/v1/task-management/tasks/t1/":
			_, _ = io.WriteString(w, `{"id":"t1","title":"Fix"}`)
		default:
			http.NotFound(w, r)
		}
	})
	executor := &assuredPlatformExecutor{client: server.Client(), baseURL: server.URL}

	out, err := assuredPlatformExecute(executor, "assured_platform.get_current_user", map[string]any{}, assuredPlatformTestCredentials)
	if err != nil {
		t.Fatalf("current user: %v", err)
	}
	if method != http.MethodGet || path != "/api/v1/users/logged-in-user-details/" || apiKey != "key" {
		t.Fatalf("request = %s %s key=%s", method, path, apiKey)
	}
	if out.(map[string]any)["user"].(map[string]any)["first_name"] != "Ada" {
		t.Fatalf("out = %#v", out)
	}

	out, err = assuredPlatformExecute(executor, "assured_platform.list_tasks", map[string]any{
		"limit": 5, "offset": 0, "search": " leak ", "taskType": "SIGNATURE", "assigneeId": "a1",
		"clientId": "c1", "facilityId": "f1", "createdAtAfter": "2026-01-01T00:00:00Z", "ordering": "-created_at",
	}, assuredPlatformTestCredentials)
	if err != nil {
		t.Fatalf("list tasks: %v", err)
	}
	if path != "/api/v1/task-management/tasks/" || query["limit"][0] != "5" || query["offset"][0] != "0" ||
		query["search"][0] != "leak" || query["task_type"][0] != "SIGNATURE" || query["assignee"][0] != "a1" ||
		query["client"][0] != "c1" || query["facility"][0] != "f1" ||
		query["created_at_after"][0] != "2026-01-01T00:00:00Z" || query["ordering"][0] != "-created_at" {
		t.Fatalf("query = %v", query)
	}
	list := out.(map[string]any)
	if list["count"] != 2 || list["next"] != "https://next.example.com" || list["previous"] != nil || len(list["tasks"].([]any)) != 2 {
		t.Fatalf("out = %#v", list)
	}

	out, err = assuredPlatformExecute(executor, "assured_platform.get_task", map[string]any{"taskId": "t1"}, assuredPlatformTestCredentials)
	if err != nil {
		t.Fatalf("get task: %v", err)
	}
	if path != "/api/v1/task-management/tasks/t1/" || out.(map[string]any)["task"].(map[string]any)["title"] != "Fix" {
		t.Fatalf("request = %s out=%#v", path, out)
	}
}

func TestAssuredPlatformInvalidInput(t *testing.T) {
	t.Parallel()
	executor := assuredPlatformTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		t.Errorf("unexpected upstream call")
	})
	for _, input := range []map[string]any{{}, {"taskId": "  "}, {"taskId": 1}} {
		_, err := assuredPlatformExecute(executor, "assured_platform.get_task", input, assuredPlatformTestCredentials)
		providertest.AssertRuntimeCode(t, err, "invalid_input")
	}
	_, err := assuredPlatformExecute(executor, "assured_platform.list_tasks", map[string]any{"limit": "5"}, assuredPlatformTestCredentials)
	providertest.AssertRuntimeCode(t, err, "invalid_input")

	_, err = assuredPlatformExecute(executor, "assured_platform.unknown", nil, assuredPlatformTestCredentials)
	providertest.AssertRuntimeCode(t, err, "action_not_found")
}

func TestAssuredPlatformUpstreamErrors(t *testing.T) {
	t.Parallel()
	status := http.StatusOK
	server := providertest.NewProviderTestServer(t, func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(status)
		_, _ = io.WriteString(w, `{"detail":"assured says no"}`)
	})
	executor := &assuredPlatformExecutor{client: server.Client(), baseURL: server.URL}
	for _, test := range []struct {
		status int
		code   string
	}{
		{http.StatusUnauthorized, "provider_error"},
		{http.StatusForbidden, "provider_error"},
		{http.StatusBadRequest, "invalid_input"},
		{http.StatusNotFound, "invalid_input"},
		{http.StatusTooManyRequests, "rate_limited"},
		{http.StatusInternalServerError, "provider_error"},
	} {
		status = test.status
		_, err := assuredPlatformExecute(executor, "assured_platform.list_tasks", map[string]any{}, assuredPlatformTestCredentials)
		providertest.AssertRuntimeCode(t, err, test.code)
	}
}

func TestAssuredPlatformCredentialErrors(t *testing.T) {
	t.Parallel()
	executor := assuredPlatformTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		t.Errorf("unexpected upstream call")
	})
	for _, credentials := range []string{"", "not-json", `{}`, `{"apiKey":"  "}`} {
		_, err := assuredPlatformExecute(executor, "assured_platform.list_tasks", map[string]any{}, credentials)
		providertest.AssertRuntimeCode(t, err, "connection_credential_invalid")
	}
}

func TestAssuredPlatformInvalidResponses(t *testing.T) {
	t.Parallel()
	for name, response := range map[string]string{
		"invalid json":  `not json`,
		"count not int": `{"count":"2","results":[]}`,
		"task not obj":  `{"count":1,"results":[1]}`,
		"next not text": `{"count":0,"results":[],"next":1}`,
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			executor := assuredPlatformTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
				_, _ = io.WriteString(w, response)
			})
			_, err := assuredPlatformExecute(executor, "assured_platform.list_tasks", map[string]any{}, assuredPlatformTestCredentials)
			providertest.AssertRuntimeCode(t, err, "provider_error")
		})
	}
}
