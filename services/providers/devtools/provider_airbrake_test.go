package devtools

import (
	"context"
	"io"
	"net/http"
	"testing"

	"app/services/contract"
	"app/services/providers/providertest"
)

const airbrakeTestCredentials = `{"apiKey":"test-key"}`

func newAirbrakeTestExecutor(t *testing.T, handler http.HandlerFunc) *airbrakeExecutor {
	t.Helper()

	server := providertest.NewProviderTestServer(t, handler)
	executor := NewAirbrakeExecutor()
	executor.client, executor.baseURL = server.Client(), server.URL

	return executor
}

func TestAirbrakeListProjects(t *testing.T) {
	t.Parallel()

	executor := newAirbrakeTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodGet || r.URL.Path != "/api/v4/projects" {
			t.Errorf("request = %s %s", r.Method, r.URL.Path)
		}
		query := r.URL.Query()
		if query.Get("key") != "test-key" || query.Get("page") != "2" || query.Get("limit") != "5" {
			t.Errorf("query = %v", query)
		}
		_, _ = io.WriteString(w, `{"projects":[{"id":1,"name":"App"}],"count":1,"page":2}`)
	})

	out, err := executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID:    "airbrake.list_projects",
		Input:       map[string]any{"page": float64(2), "limit": float64(5)},
		Credentials: airbrakeTestCredentials,
	})
	if err != nil {
		t.Fatalf("list_projects: %v", err)
	}
	payload := out.(map[string]any)
	if payload["count"] != int64(1) || payload["page"] != int64(2) {
		t.Fatalf("payload = %#v", payload)
	}
	projects := payload["projects"].([]any)
	if projects[0].(map[string]any)["name"] != "App" {
		t.Fatalf("projects = %#v", projects)
	}
}

func TestAirbrakeGetProject(t *testing.T) {
	t.Parallel()

	executor := newAirbrakeTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/api/v4/projects/2" {
			t.Errorf("path = %s", r.URL.Path)
		}
		_, _ = io.WriteString(w, `{"project":{"id":2,"name":"Two"}}`)
	})

	out, err := executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID:    "airbrake.get_project",
		Input:       map[string]any{"projectId": float64(2)},
		Credentials: airbrakeTestCredentials,
	})
	if err != nil {
		t.Fatalf("get_project: %v", err)
	}
	project := out.(map[string]any)["project"].(map[string]any)
	if project["id"] != int64(2) || project["name"] != "Two" {
		t.Fatalf("project = %#v", project)
	}
}

func TestAirbrakeListGroups(t *testing.T) {
	t.Parallel()

	executor := newAirbrakeTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/api/v4/projects/1/groups" {
			t.Errorf("path = %s", r.URL.Path)
		}
		query := r.URL.Query()
		if query.Get("deploy_id") != "4" || query.Get("archived") != "true" || query.Get("muted") != "false" ||
			query.Get("start_time") != "2026-01-01" || query.Get("order") != "weight" {
			t.Errorf("query = %v", query)
		}
		_, _ = io.WriteString(w, `{"groups":[{"id":9,"error_class":"Boom","error_message":"bad","notice_count":"3","last_notice_at":"t"}]}`)
	})

	out, err := executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID: "airbrake.list_groups",
		Input: map[string]any{
			"projectId": float64(1),
			"deployId":  float64(4),
			"archived":  true,
			"muted":     false,
			"startTime": " 2026-01-01 ",
			"order":     "weight",
		},
		Credentials: airbrakeTestCredentials,
	})
	if err != nil {
		t.Fatalf("list_groups: %v", err)
	}
	group := out.(map[string]any)["groups"].([]any)[0].(map[string]any)
	if group["id"] != int64(9) || group["errorClass"] != "Boom" || group["noticeCount"] != int64(3) {
		t.Fatalf("group = %#v", group)
	}
}

func TestAirbrakeListNoticesAndStatus(t *testing.T) {
	t.Parallel()

	executor := newAirbrakeTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/api/v4/projects/1/groups/2/notices":
			if r.URL.Query().Get("version") != "1.2.3" {
				t.Errorf("query = %v", r.URL.Query())
			}
			_, _ = io.WriteString(w, `{"notices":[{"id":5,"message":"m","created_at":"2026-01-01"}]}`)
		case "/api/v4/projects/1/notice-status/abc":
			_, _ = io.WriteString(w, `{"status":"processed","group_id":3,"message":"fine"}`)
		default:
			t.Errorf("path = %s", r.URL.Path)
		}
	})

	out, err := executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID:    "airbrake.list_notices",
		Input:       map[string]any{"projectId": float64(1), "groupId": float64(2), "version": "1.2.3"},
		Credentials: airbrakeTestCredentials,
	})
	if err != nil {
		t.Fatalf("list_notices: %v", err)
	}
	notice := out.(map[string]any)["notices"].([]any)[0].(map[string]any)
	if notice["id"] != "5" || notice["createdAt"] != "2026-01-01" {
		t.Fatalf("notice = %#v", notice)
	}

	out, err = executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID:    "airbrake.get_notice_status",
		Input:       map[string]any{"projectId": float64(1), "noticeUuid": "abc"},
		Credentials: airbrakeTestCredentials,
	})
	if err != nil {
		t.Fatalf("get_notice_status: %v", err)
	}
	status := out.(map[string]any)
	if status["status"] != "processed" || status["groupId"] != int64(3) || status["message"] != "fine" {
		t.Fatalf("status = %#v", status)
	}
}

func TestAirbrakeInvalidInput(t *testing.T) {
	t.Parallel()

	executor := newAirbrakeTestExecutor(t, func(http.ResponseWriter, *http.Request) {
		t.Error("the upstream must not be called")
	})

	cases := []contract.ExecuteRequest{
		{ActionID: "airbrake.get_project"},
		{ActionID: "airbrake.get_project", Input: map[string]any{"projectId": "abc"}},
		{ActionID: "airbrake.list_projects", Input: map[string]any{"page": "x"}},
		{ActionID: "airbrake.list_groups", Input: map[string]any{"projectId": float64(1), "archived": "yes"}},
		{ActionID: "airbrake.list_groups", Input: map[string]any{"projectId": float64(1), "order": "nope"}},
	}
	for _, req := range cases {
		req.Credentials = airbrakeTestCredentials
		_, err := executor.Execute(context.Background(), req)
		providertest.AssertRuntimeCode(t, err, "invalid_input")
	}
}

func TestAirbrakeErrors(t *testing.T) {
	t.Parallel()

	var status int
	executor := newAirbrakeTestExecutor(t, func(w http.ResponseWriter, _ *http.Request) {
		w.WriteHeader(status)
		_, _ = io.WriteString(w, `{"message":"nope"}`)
	})

	status = http.StatusTooManyRequests
	_, err := executor.Execute(context.Background(), contract.ExecuteRequest{ActionID: "airbrake.list_projects", Credentials: airbrakeTestCredentials})
	providertest.AssertRuntimeCode(t, err, "rate_limited")

	status = http.StatusInternalServerError
	_, err = executor.Execute(context.Background(), contract.ExecuteRequest{ActionID: "airbrake.list_projects", Credentials: airbrakeTestCredentials})
	providertest.AssertRuntimeCode(t, err, "provider_error")

	status = http.StatusUnauthorized
	_, err = executor.Execute(context.Background(), contract.ExecuteRequest{ActionID: "airbrake.list_projects", Credentials: airbrakeTestCredentials})
	providertest.AssertRuntimeCode(t, err, "provider_error")

	_, err = executor.Execute(context.Background(), contract.ExecuteRequest{ActionID: "airbrake.list_projects"})
	providertest.AssertRuntimeCode(t, err, "connection_credential_invalid")

	_, err = executor.Execute(context.Background(), contract.ExecuteRequest{ActionID: "airbrake.unknown", Credentials: airbrakeTestCredentials})
	providertest.AssertRuntimeCode(t, err, "action_not_found")
}
