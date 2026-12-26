package productivity

import (
	"context"
	"encoding/json"
	"net/http"
	"strings"
	"testing"

	"app/services/contract"
	"app/services/providers/providertest"
)

const shortcutTestCredentials = `{"apiKey":"shortcut-secret"}`

func newShortcutTestExecutor(t *testing.T, handler http.HandlerFunc) *shortcutExecutor {
	t.Helper()
	server := providertest.NewProviderTestServer(t, handler)
	executor := NewShortcutExecutor()
	executor.client, executor.baseURL = server.Client(), server.URL
	return executor
}

func TestShortcutActions(t *testing.T) {
	t.Parallel()

	cases := []struct {
		action     string
		input      map[string]any
		wantMethod string
		wantPath   string
		wantBody   map[string]any
		response   string
	}{
		{"shortcut.list_members", map[string]any{"orgId": 5}, http.MethodGet, "/members", nil, `[{"id":"u1"}]`},
		{"shortcut.get_member", map[string]any{"memberId": "u1"}, http.MethodGet, "/members/u1", nil, `{"id":"u1"}`},
		{"shortcut.list_workflows", nil, http.MethodGet, "/workflows", nil, `[{"id":1}]`},
		{"shortcut.get_workflow", map[string]any{"workflowId": 1}, http.MethodGet, "/workflows/1", nil, `{"id":1}`},
		{"shortcut.list_projects", nil, http.MethodGet, "/projects", nil, `[{"id":1}]`},
		{"shortcut.get_project", map[string]any{"projectId": 1}, http.MethodGet, "/projects/1", nil, `{"id":1}`},
		{"shortcut.list_epics", nil, http.MethodGet, "/epics", nil, `[{"id":1}]`},
		{"shortcut.get_epic", map[string]any{"epicId": 1}, http.MethodGet, "/epics/1", nil, `{"id":1}`},
		{"shortcut.create_epic", map[string]any{"name": "Epic", "ownerIds": []any{"u1"}}, http.MethodPost, "/epics", map[string]any{"name": "Epic", "owner_ids": []any{"u1"}}, `{"id":1,"name":"Epic"}`},
		{"shortcut.update_epic", map[string]any{"epicId": 1, "name": "New"}, http.MethodPut, "/epics/1", map[string]any{"name": "New"}, `{"id":1,"name":"New"}`},
		{"shortcut.list_stories", map[string]any{"projectId": 1}, http.MethodGet, "/projects/1/stories", nil, `[{"id":2}]`},
		{"shortcut.get_story", map[string]any{"storyId": 2}, http.MethodGet, "/stories/2", nil, `{"id":2}`},
		{"shortcut.create_story", map[string]any{"name": "Story", "projectId": 1}, http.MethodPost, "/stories", map[string]any{"name": "Story", "project_id": float64(1)}, `{"id":2,"name":"Story"}`},
		{"shortcut.update_story", map[string]any{"storyId": 2, "name": "New"}, http.MethodPut, "/stories/2", map[string]any{"name": "New"}, `{"id":2,"name":"New"}`},
		{"shortcut.search_stories", map[string]any{"query": "owl", "pageSize": 10}, http.MethodGet, "/search/stories", nil, `{"data":[{"id":2}],"next":"n1","total":1}`},
	}

	for _, tc := range cases {
		t.Run(tc.action, func(t *testing.T) {
			t.Parallel()
			executor := newShortcutTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
				if r.Method != tc.wantMethod || r.URL.Path != tc.wantPath {
					t.Errorf("request = %s %s, want %s %s", r.Method, r.URL.Path, tc.wantMethod, tc.wantPath)
				}
				if got := r.Header.Get("Shortcut-Token"); got != "shortcut-secret" {
					t.Errorf("Shortcut-Token = %q", got)
				}
				if tc.wantBody != nil {
					var body map[string]any
					if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
						t.Errorf("decode body: %v", err)
					}
					for key, want := range tc.wantBody {
						gotJSON, _ := json.Marshal(body[key])
						wantJSON, _ := json.Marshal(want)
						if string(gotJSON) != string(wantJSON) {
							t.Errorf("body[%s] = %s, want %s", key, gotJSON, wantJSON)
						}
					}
				}
				_, _ = w.Write([]byte(tc.response))
			})
			out, err := executor.Execute(context.Background(), contract.ExecuteRequest{
				ActionID: tc.action, Credentials: shortcutTestCredentials, Input: tc.input,
			})
			if err != nil {
				t.Fatalf("Execute: %v", err)
			}
			if _, ok := out.(map[string]any); !ok {
				t.Fatalf("output = %T, want object", out)
			}
		})
	}
}

func TestShortcutValidationAndErrors(t *testing.T) {
	t.Parallel()

	executor := newShortcutTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusUnauthorized)
		_, _ = w.Write([]byte(`{"message":"shortcut-secret rejected"}`))
	})

	_, err := executor.Execute(context.Background(), contract.ExecuteRequest{ActionID: "shortcut.list_workflows", Credentials: `bad`})
	providertest.AssertRuntimeCode(t, err, contract.ErrCredentialInvalid.Code)

	_, err = executor.Execute(context.Background(), contract.ExecuteRequest{ActionID: "shortcut.get_story", Credentials: shortcutTestCredentials})
	providertest.AssertRuntimeCode(t, err, contract.ErrInvalidInput.Code)

	_, err = executor.Execute(context.Background(), contract.ExecuteRequest{ActionID: "shortcut.search_stories", Credentials: shortcutTestCredentials})
	providertest.AssertRuntimeCode(t, err, contract.ErrInvalidInput.Code)

	_, err = executor.Execute(context.Background(), contract.ExecuteRequest{ActionID: "shortcut.list_workflows", Credentials: shortcutTestCredentials})
	providertest.AssertRuntimeCode(t, err, contract.ErrProviderRequest.Code)
	if !strings.Contains(err.Error(), "[REDACTED]") || strings.Contains(err.Error(), "shortcut-secret") {
		t.Fatalf("secret leaked: %v", err)
	}

	_, err = executor.Execute(context.Background(), contract.ExecuteRequest{ActionID: "shortcut.unknown", Credentials: shortcutTestCredentials})
	providertest.AssertRuntimeCode(t, err, contract.ErrActionNotFound.Code)

	limited := newShortcutTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusTooManyRequests)
		_, _ = w.Write([]byte(`{"message":"slow down"}`))
	})
	_, err = limited.Execute(context.Background(), contract.ExecuteRequest{ActionID: "shortcut.list_workflows", Credentials: shortcutTestCredentials})
	providertest.RequireRuntimeStatus(t, err, "rate_limited", http.StatusTooManyRequests)
}
