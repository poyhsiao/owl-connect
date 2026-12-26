package devtools

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"testing"

	"app/services/contract"
	"app/services/providers/providertest"
)

const browseAITestCredentials = `{"apiKey":"test-key"}`

const browseAITestTask = `{
	"id": "t1",
	"inputParameters": {"url": "https://example.com"},
	"robotId": "r1",
	"status": "success",
	"createdAt": 1700000000000,
	"capturedTexts": {"title": "Hello"},
	"capturedScreenshots": {"shot": {"id": "s1", "src": "https://img.example/1.png"}},
	"capturedLists": {"rows": [{"column": "value"}]},
	"runByAPI": true,
	"finishedAt": null
}`

func newBrowseAITestExecutor(t *testing.T, handler http.HandlerFunc) *browseAIExecutor {
	t.Helper()

	server := providertest.NewProviderTestServer(t, handler)
	executor := NewBrowseAIExecutor()
	executor.client, executor.baseURL = server.Client(), server.URL

	return executor
}

func browseAITestHandler(t *testing.T, requests *[]string) http.HandlerFunc {
	t.Helper()

	return func(w http.ResponseWriter, r *http.Request) {
		*requests = append(*requests, r.Method+" "+r.URL.Path)
		if r.Header.Get("Authorization") != "Bearer test-key" {
			t.Errorf("authorization = %q", r.Header.Get("Authorization"))
		}
		switch {
		case r.Method == http.MethodGet && r.URL.Path == "/robots":
			_, _ = io.WriteString(w, `{"robots":{"totalCount":1,"items":[{"id":"r1","name":"Bot","createdAt":1700000000000,"inputParameters":[{"type":"text","name":"url","label":"URL","required":true},{"bogus":true}]}]}}`)
		case r.Method == http.MethodGet && r.URL.Path == "/robots/r1":
			_, _ = io.WriteString(w, `{"robot":{"id":"r1","createdAt":1700000000000,"inputParameters":[]}}`)
		case r.Method == http.MethodPost && r.URL.Path == "/robots/r1/tasks":
			var body map[string]any
			_ = json.NewDecoder(r.Body).Decode(&body)
			if body["recordVideo"] != true || body["inputParameters"].(map[string]any)["url"] != "https://example.com" {
				t.Errorf("task body = %#v", body)
			}
			_, _ = io.WriteString(w, `{"result":`+browseAITestTask+`}`)
		case r.Method == http.MethodGet && r.URL.Path == "/robots/r1/tasks/t1":
			_, _ = io.WriteString(w, `{"result":`+browseAITestTask+`}`)
		case r.Method == http.MethodGet && r.URL.Path == "/robots/r1/tasks":
			if r.URL.Query().Get("status") != "successful" || r.URL.Query().Get("page") != "2" {
				t.Errorf("tasks query = %v", r.URL.Query())
			}
			_, _ = io.WriteString(w, `{"result":{"robotTasks":{"totalCount":1,"pageNumber":2,"hasMore":false,"items":[`+browseAITestTask+`]}}}`)
		case r.Method == http.MethodPatch && r.URL.Path == "/robots/r1/cookies":
			var body []map[string]any
			_ = json.NewDecoder(r.Body).Decode(&body)
			if len(body) != 1 || body[0]["name"] != "session" || body[0]["value"] != "abc" {
				t.Errorf("cookies body = %#v", body)
			}
			_, _ = io.WriteString(w, `{"cookies":[{"name":"session","value":"abc","domain":"example.com"}]}`)
		default:
			w.WriteHeader(http.StatusNotFound)
		}
	}
}

func TestBrowseAIRobotAndTaskActions(t *testing.T) {
	t.Parallel()

	var requests []string
	executor := newBrowseAITestExecutor(t, browseAITestHandler(t, &requests))

	out, err := executor.Execute(context.Background(), contract.ExecuteRequest{ActionID: "browse_ai.list_robots", Credentials: browseAITestCredentials})
	if err != nil {
		t.Fatalf("list_robots: %v", err)
	}
	robots := out.(map[string]any)["robots"].(map[string]any)
	items := robots["items"].([]map[string]any)
	if robots["totalCount"] != int64(1) || len(items) != 1 || items[0]["name"] != "Bot" {
		t.Fatalf("robots = %#v", robots)
	}
	parameters := items[0]["inputParameters"].([]map[string]any)
	if len(parameters) != 1 || parameters[0]["required"] != true {
		t.Fatalf("parameters = %#v", parameters)
	}

	out, err = executor.Execute(context.Background(), contract.ExecuteRequest{ActionID: "browse_ai.get_robot", Input: map[string]any{"robotId": "r1"}, Credentials: browseAITestCredentials})
	if err != nil {
		t.Fatalf("get_robot: %v", err)
	}
	if out.(map[string]any)["robot"].(map[string]any)["id"] != "r1" {
		t.Fatalf("robot = %#v", out)
	}

	out, err = executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID:    "browse_ai.run_robot_task",
		Input:       map[string]any{"robotId": "r1", "recordVideo": true, "inputParameters": map[string]any{"url": "https://example.com"}},
		Credentials: browseAITestCredentials,
	})
	if err != nil {
		t.Fatalf("run_robot_task: %v", err)
	}
	task := out.(map[string]any)["task"].(map[string]any)
	if task["status"] != "successful" || task["id"] != "t1" {
		t.Fatalf("task = %#v", task)
	}
	if task["finishedAt"] != nil || task["runByAPI"] != true {
		t.Fatalf("task optional fields = %#v", task)
	}
	if task["capturedTexts"].(map[string]any)["title"] != "Hello" {
		t.Fatalf("capturedTexts = %#v", task["capturedTexts"])
	}
	if task["capturedScreenshots"].(map[string]any)["shot"].(map[string]any)["src"] != "https://img.example/1.png" {
		t.Fatalf("capturedScreenshots = %#v", task["capturedScreenshots"])
	}

	out, err = executor.Execute(context.Background(), contract.ExecuteRequest{ActionID: "browse_ai.get_robot_task", Input: map[string]any{"robotId": "r1", "taskId": "t1"}, Credentials: browseAITestCredentials})
	if err != nil {
		t.Fatalf("get_robot_task: %v", err)
	}
	if out.(map[string]any)["task"].(map[string]any)["status"] != "successful" {
		t.Fatalf("task = %#v", out)
	}

	out, err = executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID:    "browse_ai.list_robot_tasks",
		Input:       map[string]any{"robotId": "r1", "status": "successful", "page": float64(2), "includeRetried": true},
		Credentials: browseAITestCredentials,
	})
	if err != nil {
		t.Fatalf("list_robot_tasks: %v", err)
	}
	tasks := out.(map[string]any)["tasks"].(map[string]any)
	if tasks["pageNumber"] != int64(2) || tasks["hasMore"] != false || len(tasks["items"].([]map[string]any)) != 1 {
		t.Fatalf("tasks = %#v", tasks)
	}

	out, err = executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID:    "browse_ai.update_robot_cookies",
		Input:       map[string]any{"robotId": "r1", "cookies": []any{map[string]any{"name": "session", "value": "abc"}}},
		Credentials: browseAITestCredentials,
	})
	if err != nil {
		t.Fatalf("update_robot_cookies: %v", err)
	}
	cookies := out.(map[string]any)["cookies"].([]map[string]any)
	if len(cookies) != 1 || cookies[0]["domain"] != "example.com" {
		t.Fatalf("cookies = %#v", cookies)
	}
}

func TestBrowseAIErrors(t *testing.T) {
	t.Parallel()

	var status int
	var body string
	executor := newBrowseAITestExecutor(t, func(w http.ResponseWriter, _ *http.Request) {
		w.WriteHeader(status)
		_, _ = io.WriteString(w, body)
	})

	status, body = http.StatusTooManyRequests, `{"errorMessage":"slow down"}`
	_, err := executor.Execute(context.Background(), contract.ExecuteRequest{ActionID: "browse_ai.list_robots", Credentials: browseAITestCredentials})
	providertest.AssertRuntimeCode(t, err, "rate_limited")

	status, body = http.StatusForbidden, `{"messageCode":"credits_limit_reached"}`
	_, err = executor.Execute(context.Background(), contract.ExecuteRequest{ActionID: "browse_ai.list_robots", Credentials: browseAITestCredentials})
	providertest.AssertRuntimeCode(t, err, "rate_limited")

	status, body = http.StatusUnauthorized, `{"errorMessage":"bad key"}`
	_, err = executor.Execute(context.Background(), contract.ExecuteRequest{ActionID: "browse_ai.list_robots", Credentials: browseAITestCredentials})
	providertest.AssertRuntimeCode(t, err, "provider_error")

	status, body = http.StatusNotFound, `{"errorMessage":"missing"}`
	_, err = executor.Execute(context.Background(), contract.ExecuteRequest{ActionID: "browse_ai.get_robot", Input: map[string]any{"robotId": "r1"}, Credentials: browseAITestCredentials})
	providertest.AssertRuntimeCode(t, err, "provider_error")

	status, body = http.StatusOK, `not json`
	_, err = executor.Execute(context.Background(), contract.ExecuteRequest{ActionID: "browse_ai.list_robots", Credentials: browseAITestCredentials})
	providertest.AssertRuntimeCode(t, err, "provider_error")

	_, err = executor.Execute(context.Background(), contract.ExecuteRequest{ActionID: "browse_ai.get_robot", Credentials: browseAITestCredentials})
	providertest.AssertRuntimeCode(t, err, "invalid_input")

	_, err = executor.Execute(context.Background(), contract.ExecuteRequest{ActionID: "browse_ai.update_robot_cookies", Input: map[string]any{"robotId": "r1"}, Credentials: browseAITestCredentials})
	providertest.AssertRuntimeCode(t, err, "invalid_input")

	_, err = executor.Execute(context.Background(), contract.ExecuteRequest{ActionID: "browse_ai.list_robots"})
	providertest.AssertRuntimeCode(t, err, "connection_credential_invalid")

	_, err = executor.Execute(context.Background(), contract.ExecuteRequest{ActionID: "browse_ai.unknown", Credentials: browseAITestCredentials})
	providertest.AssertRuntimeCode(t, err, "action_not_found")
}
