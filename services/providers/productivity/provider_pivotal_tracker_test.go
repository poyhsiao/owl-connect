package productivity

import (
	"context"
	"net/http"
	"strings"
	"testing"

	"app/services/contract"
	"app/services/providers/providertest"
)

const pivotalTrackerTestCredentials = `{"apiKey":"pivotal-secret"}`

func newPivotalTrackerTestExecutor(t *testing.T, handler http.HandlerFunc) *pivotalTrackerExecutor {
	t.Helper()
	server := providertest.NewProviderTestServer(t, handler)
	executor := NewPivotalTrackerExecutor()
	executor.client, executor.baseURL = server.Client(), server.URL+"/services/v5"
	return executor
}

func TestPivotalTrackerActions(t *testing.T) {
	t.Parallel()
	cases := []struct {
		action     string
		input      map[string]any
		wantMethod string
		wantPath   string
		response   string
		check      func(t *testing.T, out any)
	}{
		{
			action: "pivotal_tracker.get_current_user", wantPath: "/services/v5/me",
			response: `{"id":1,"name":"Alice"}`,
			check: func(t *testing.T, out any) {
				if out.(map[string]any)["user"].(map[string]any)["name"] != "Alice" {
					t.Fatalf("out = %v", out)
				}
			},
		},
		{
			action: "pivotal_tracker.list_projects", wantPath: "/services/v5/projects",
			response: `[{"id":10,"name":"App"}]`,
		},
		{
			action: "pivotal_tracker.get_project", input: map[string]any{"projectId": 10},
			wantPath: "/services/v5/projects/10", response: `{"id":10}`,
		},
		{
			action: "pivotal_tracker.list_project_stories", input: map[string]any{"projectId": 10},
			wantPath: "/services/v5/projects/10/stories", response: `[{"id":20}]`,
		},
		{
			action: "pivotal_tracker.get_story", input: map[string]any{"projectId": 10, "storyId": 20},
			wantPath: "/services/v5/projects/10/stories/20", response: `{"id":20}`,
		},
		{
			action: "pivotal_tracker.create_story", input: map[string]any{"projectId": 10, "name": "New", "labelNames": []any{"ui"}},
			wantMethod: http.MethodPost, wantPath: "/services/v5/projects/10/stories", response: `{"id":21,"name":"New"}`,
		},
		{
			action: "pivotal_tracker.update_story_state", input: map[string]any{"projectId": 10, "storyId": 20, "currentState": "started"},
			wantMethod: http.MethodPut, wantPath: "/services/v5/projects/10/stories/20", response: `{"id":20,"current_state":"started"}`,
		},
		{
			action: "pivotal_tracker.list_story_comments", input: map[string]any{"projectId": 10, "storyId": 20},
			wantPath: "/services/v5/projects/10/stories/20/comments", response: `[{"id":30}]`,
		},
		{
			action: "pivotal_tracker.create_story_comment", input: map[string]any{"projectId": 10, "storyId": 20, "text": "hello"},
			wantMethod: http.MethodPost, wantPath: "/services/v5/projects/10/stories/20/comments", response: `{"id":31,"text":"hello"}`,
		},
	}
	for _, tc := range cases {
		t.Run(tc.action, func(t *testing.T) {
			t.Parallel()
			method := tc.wantMethod
			if method == "" {
				method = http.MethodGet
			}
			executor := newPivotalTrackerTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
				if r.Method != method || r.URL.Path != tc.wantPath || r.Header.Get("X-TrackerToken") != "pivotal-secret" {
					t.Errorf("request = %s %s token=%q", r.Method, r.URL.Path, r.Header.Get("X-TrackerToken"))
				}
				_, _ = w.Write([]byte(tc.response))
			})
			out, err := executor.Execute(context.Background(), contract.ExecuteRequest{
				ActionID: tc.action, Credentials: pivotalTrackerTestCredentials, Input: tc.input,
			})
			if err != nil {
				t.Fatalf("Execute: %v", err)
			}
			if tc.check != nil {
				tc.check(t, out)
			}
		})
	}
}

func TestPivotalTrackerErrors(t *testing.T) {
	t.Parallel()
	executor := newPivotalTrackerTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusUnauthorized)
		_, _ = w.Write([]byte(`{"error":"bad pivotal-secret"}`))
	})
	_, err := executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID: "pivotal_tracker.get_current_user", Credentials: pivotalTrackerTestCredentials,
	})
	providertest.RequireRuntimeStatus(t, err, "provider_error", http.StatusBadGateway)
	if !strings.Contains(err.Error(), "[REDACTED]") || strings.Contains(err.Error(), "pivotal-secret") {
		t.Fatalf("secret leaked: %v", err)
	}
	_, err = executor.Execute(context.Background(), contract.ExecuteRequest{ActionID: "pivotal_tracker.get_current_user"})
	providertest.AssertRuntimeCode(t, err, contract.ErrCredentialInvalid.Code)
	_, err = executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID: "pivotal_tracker.get_project", Credentials: pivotalTrackerTestCredentials,
	})
	providertest.AssertRuntimeCode(t, err, contract.ErrInvalidInput.Code)
	_, err = executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID: "pivotal_tracker.unknown", Credentials: pivotalTrackerTestCredentials,
	})
	providertest.AssertRuntimeCode(t, err, contract.ErrActionNotFound.Code)
}
