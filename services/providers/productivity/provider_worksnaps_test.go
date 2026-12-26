package productivity

import (
	"context"
	"net/http"
	"strings"
	"testing"

	"app/services/contract"
	"app/services/providers/providertest"
)

const worksnapsTestCredentials = `{"apiKey":"worksnaps-secret"}`

func newWorksnapsTestExecutor(t *testing.T, handler http.HandlerFunc) *worksnapsExecutor {
	t.Helper()
	server := providertest.NewProviderTestServer(t, handler)
	executor := NewWorksnapsExecutor()
	executor.client, executor.baseURL = server.Client(), server.URL+"/api"
	return executor
}

func TestWorksnapsActions(t *testing.T) {
	t.Parallel()
	var gotPath, gotAuth, gotQuery string
	executor := newWorksnapsTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		gotPath, gotAuth, gotQuery = r.URL.Path, r.Header.Get("Authorization"), r.URL.RawQuery
		w.Header().Set("Content-Type", "application/xml")
		switch {
		case r.URL.Path == "/api/me.xml":
			_, _ = w.Write([]byte(`<user><id>1</id><login>ada@example.com</login></user>`))
		case r.URL.Path == "/api/projects.xml":
			_, _ = w.Write([]byte(`<projects><project><id>10</id><name>Alpha</name></project></projects>`))
		case r.URL.Path == "/api/projects/10.xml":
			_, _ = w.Write([]byte(`<project><id>10</id><name>Alpha</name></project>`))
		case r.URL.Path == "/api/projects/10/tasks.xml":
			_, _ = w.Write([]byte(`<tasks><task><id>20</id><name>Build</name></task></tasks>`))
		case r.URL.Path == "/api/projects/10/tasks/20.xml":
			_, _ = w.Write([]byte(`<task><id>20</id><name>Build</name></task>`))
		case r.URL.Path == "/api/projects/10/user_assignments.xml":
			_, _ = w.Write([]byte(`<user_assignments><user_assignment><user_id>1</user_id></user_assignment></user_assignments>`))
		case r.URL.Path == "/api/projects/10/task_assignments.xml":
			_, _ = w.Write([]byte(`<task_assignments><task_assignment><task_id>20</task_id></task_assignment></task_assignments>`))
		case r.URL.Path == "/api/projects/10/time_entries.xml":
			_, _ = w.Write([]byte(`<time_entries><time_entry><id>30</id></time_entry></time_entries>`))
		case r.URL.Path == "/api/projects/10/time_entries/30.xml":
			_, _ = w.Write([]byte(`<time_entry><id>30</id></time_entry>`))
		case r.URL.Path == "/api/projects/10/reports":
			_, _ = w.Write([]byte(`<report><report_line><user_id>1</user_id><duration>60</duration></report_line></report>`))
		default:
			w.WriteHeader(http.StatusNotFound)
		}
	})

	rangeInput := map[string]any{
		"projectId": float64(10), "fromTimestamp": float64(1000), "toTimestamp": float64(2000),
		"userIds": []any{float64(1), float64(2)}, "taskIds": []any{float64(20)}, "timeEntryType": "online",
	}
	checks := []struct {
		action, path, key, query string
		input                    map[string]any
		list                     bool
	}{
		{"worksnaps.get_current_user", "/api/me.xml", "user", "", map[string]any{}, false},
		{"worksnaps.list_projects", "/api/projects.xml", "projects", "include_user_assignment=1",
			map[string]any{"includeUserAssignment": true}, true},
		{"worksnaps.get_project", "/api/projects/10.xml", "project", "", map[string]any{"projectId": float64(10)}, false},
		{"worksnaps.list_project_tasks", "/api/projects/10/tasks.xml", "tasks", "include_task_assignment=1",
			map[string]any{"projectId": float64(10), "includeTaskAssignment": true}, true},
		{"worksnaps.get_task", "/api/projects/10/tasks/20.xml", "task", "",
			map[string]any{"projectId": float64(10), "taskId": float64(20)}, false},
		{"worksnaps.list_project_user_assignments", "/api/projects/10/user_assignments.xml", "userAssignments", "",
			map[string]any{"projectId": float64(10)}, true},
		{"worksnaps.list_project_task_assignments", "/api/projects/10/task_assignments.xml", "taskAssignments", "",
			map[string]any{"projectId": float64(10)}, true},
		{"worksnaps.list_project_time_entries", "/api/projects/10/time_entries.xml", "timeEntries",
			"user_ids=1%3B2", rangeInput, true},
		{"worksnaps.get_project_time_entry", "/api/projects/10/time_entries/30.xml", "timeEntry", "",
			map[string]any{"projectId": float64(10), "timeEntryId": float64(30)}, false},
		{"worksnaps.get_project_time_report", "/api/projects/10/reports", "reportLines",
			"name=time_entries",
			func() map[string]any {
				copy := map[string]any{}
				for k, v := range rangeInput {
					copy[k] = v
				}
				copy["reportType"] = "time_entries"
				return copy
			}(), true},
	}
	for _, check := range checks {
		out, err := executor.Execute(context.Background(), contract.ExecuteRequest{
			ActionID: check.action, Input: check.input, Credentials: worksnapsTestCredentials,
		})
		if err != nil {
			t.Fatalf("%s: %v", check.action, err)
		}
		if gotPath != check.path || !strings.Contains(gotAuth, "Basic ") || (check.query != "" && !strings.Contains(gotQuery, check.query)) {
			t.Fatalf("%s: path=%s auth=%s query=%s", check.action, gotPath, gotAuth, gotQuery)
		}
		value := out.(map[string]any)[check.key]
		if value == nil {
			t.Fatalf("%s: out=%#v", check.action, out)
		}
		if check.list && len(value.([]any)) == 0 {
			t.Fatalf("%s: empty list out=%#v", check.action, out)
		}
	}
}

func TestWorksnapsValidationAndErrors(t *testing.T) {
	t.Parallel()
	executor := newWorksnapsTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusUnauthorized)
		_, _ = w.Write([]byte(`<error><message>invalid key worksnaps-secret</message></error>`))
	})

	_, err := executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID: "worksnaps.get_project", Credentials: worksnapsTestCredentials,
	})
	providertest.AssertRuntimeCode(t, err, contract.ErrInvalidInput.Code)
	_, err = executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID:    "worksnaps.get_project_time_report",
		Input:       map[string]any{"projectId": float64(1), "reportType": "bad"},
		Credentials: worksnapsTestCredentials,
	})
	providertest.AssertRuntimeCode(t, err, contract.ErrInvalidInput.Code)
	_, err = executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID: "worksnaps.list_project_time_entries",
		Input: map[string]any{
			"projectId": float64(1), "fromTimestamp": float64(200), "toTimestamp": float64(100),
			"userIds": []any{float64(1)},
		},
		Credentials: worksnapsTestCredentials,
	})
	providertest.AssertRuntimeCode(t, err, contract.ErrInvalidInput.Code)

	_, err = executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID: "worksnaps.get_current_user", Credentials: worksnapsTestCredentials,
	})
	providertest.RequireRuntimeStatus(t, err, "provider_error", http.StatusBadGateway)
	if strings.Contains(err.Error(), "worksnaps-secret") || !strings.Contains(err.Error(), "[REDACTED]") {
		t.Fatalf("secret leaked: %v", err)
	}
	for _, credentials := range []string{"", "not-json", `{"apiKey":" "}`} {
		_, err = executor.Execute(context.Background(), contract.ExecuteRequest{
			ActionID: "worksnaps.get_current_user", Credentials: credentials,
		})
		providertest.AssertRuntimeCode(t, err, contract.ErrCredentialInvalid.Code)
	}
	_, err = executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID: "worksnaps.unknown", Credentials: worksnapsTestCredentials,
	})
	providertest.AssertRuntimeCode(t, err, contract.ErrActionNotFound.Code)
}
