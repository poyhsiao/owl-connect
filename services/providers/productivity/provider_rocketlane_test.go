package productivity

import (
	"context"
	"net/http"
	"strings"
	"testing"

	"app/services/contract"
	"app/services/providers/providertest"
)

const rocketlaneTestCredentials = `{"apiKey":"rl-secret"}`

func newRocketlaneTestExecutor(t *testing.T, handler http.HandlerFunc) *rocketlaneExecutor {
	t.Helper()
	server := providertest.NewProviderTestServer(t, handler)
	executor := NewRocketlaneExecutor()
	executor.baseURL = server.URL
	return executor
}

func TestRocketlaneActions(t *testing.T) {
	t.Parallel()

	cases := []struct {
		action    string
		input     map[string]any
		wantPath  string
		wantQuery map[string]string
		response  string
	}{
		{
			action:    "rocketlane.list_projects",
			input:     map[string]any{"pageSize": 5, "statusEq": "active", "includeAllFields": true},
			wantPath:  "/1.0/projects",
			wantQuery: map[string]string{"pageSize": "5", "status.eq": "active", "includeAllFields": "true"},
			response:  `{"data":[{"projectId":1,"projectName":"Apollo"}],"pagination":{"nextPageToken":"n"}}`,
		},
		{
			action: "rocketlane.get_project", input: map[string]any{"projectId": 7},
			wantPath: "/1.0/projects/7", wantQuery: map[string]string{},
			response: `{"projectId":7,"projectName":"Apollo"}`,
		},
		{
			action: "rocketlane.list_tasks", input: map[string]any{"projectIdEq": 7, "taskStatusOneOf": []any{"open", "blocked"}},
			wantPath:  "/1.0/tasks",
			wantQuery: map[string]string{"projectId.eq": "7", "task.status.oneOf": "open,blocked"},
			response:  `{"data":[{"taskId":11}]}`,
		},
		{
			action: "rocketlane.get_user", input: map[string]any{"userId": 3},
			wantPath: "/1.0/users/3", wantQuery: map[string]string{},
			response: `{"userId":3,"email":"a@example.com"}`,
		},
	}

	for _, tc := range cases {
		t.Run(tc.action, func(t *testing.T) {
			t.Parallel()
			executor := newRocketlaneTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
				if r.Method != http.MethodGet || r.URL.Path != tc.wantPath || r.Header.Get("api-key") != "rl-secret" {
					t.Errorf("request = %s %s api-key=%q", r.Method, r.URL.Path, r.Header.Get("api-key"))
				}
				for key, want := range tc.wantQuery {
					if got := r.URL.Query().Get(key); got != want {
						t.Errorf("query[%s] = %q, want %q", key, got, want)
					}
				}
				_, _ = w.Write([]byte(tc.response))
			})
			out, err := executor.Execute(context.Background(), contract.ExecuteRequest{
				ActionID: tc.action, Credentials: rocketlaneTestCredentials, Input: tc.input,
			})
			if err != nil {
				t.Fatalf("Execute: %v", err)
			}
			result := out.(map[string]any)
			switch tc.action {
			case "rocketlane.list_projects":
				if len(result["projects"].([]map[string]any)) != 1 || result["pagination"] == nil {
					t.Fatalf("unexpected result: %v", result)
				}
			case "rocketlane.get_project":
				if result["project"].(map[string]any)["projectName"] != "Apollo" {
					t.Fatalf("unexpected result: %v", result)
				}
			case "rocketlane.list_tasks":
				if len(result["tasks"].([]map[string]any)) != 1 {
					t.Fatalf("unexpected result: %v", result)
				}
			default:
				if result["user"].(map[string]any)["userId"] != float64(3) {
					t.Fatalf("unexpected result: %v", result)
				}
			}
		})
	}
}

func TestRocketlaneValidationAndErrors(t *testing.T) {
	t.Parallel()

	executor := newRocketlaneTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusTooManyRequests)
		_, _ = w.Write([]byte(`{"message":"rl-secret throttled"}`))
	})
	_, err := executor.Execute(context.Background(), contract.ExecuteRequest{ActionID: "rocketlane.list_projects", Credentials: `bad`})
	providertest.AssertRuntimeCode(t, err, contract.ErrCredentialInvalid.Code)

	_, err = executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID: "rocketlane.get_project", Credentials: rocketlaneTestCredentials,
	})
	providertest.AssertRuntimeCode(t, err, contract.ErrInvalidInput.Code)

	_, err = executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID: "rocketlane.list_projects", Credentials: rocketlaneTestCredentials,
	})
	providertest.RequireRuntimeStatus(t, err, "rate_limited", http.StatusTooManyRequests)
	if !strings.Contains(err.Error(), "[REDACTED]") || strings.Contains(err.Error(), "rl-secret") {
		t.Fatalf("secret leaked: %v", err)
	}

	_, err = executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID: "rocketlane.unknown", Credentials: rocketlaneTestCredentials,
	})
	providertest.AssertRuntimeCode(t, err, contract.ErrActionNotFound.Code)
}
