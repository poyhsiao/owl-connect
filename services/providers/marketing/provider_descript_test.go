package marketing

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/url"
	"strings"
	"testing"

	"app/services/contract"
	"app/services/providers/providertest"
)

const descriptTestCredentials = `{"apiKey":"descript-secret"}`

func newDescriptTestExecutor(t *testing.T, handler http.HandlerFunc) *descriptExecutor {
	t.Helper()

	server := providertest.NewProviderTestServer(t, handler)
	executor := NewDescriptExecutor()
	executor.client, executor.baseURL = server.Client(), server.URL+"/"

	return executor
}

func TestDescriptActions(t *testing.T) {
	t.Parallel()

	cases := []struct {
		action, method, path string
		input                map[string]any
		wantQuery            map[string]string
		wantBody             map[string]string
		response             string
		wantField            string
	}{
		{"descript.list_projects", http.MethodGet, "projects", map[string]any{"limit": float64(5), "createdAfter": "2026-01-01"}, map[string]string{"limit": "5", "created_after": "2026-01-01"}, nil, `{"data":[{"id":"p1"}],"pagination":{}}`, "projects"},
		{"descript.get_project", http.MethodGet, "projects/p1", map[string]any{"projectId": "p1"}, nil, nil, `{"id":"p1"}`, "project"},
		{"descript.list_jobs", http.MethodGet, "jobs", nil, nil, nil, `{"data":[],"pagination":{}}`, "jobs"},
		{"descript.get_job", http.MethodGet, "jobs/j1", map[string]any{"jobId": "j1"}, nil, nil, `{"job_state":"running"}`, "status"},
		{"descript.cancel_job", http.MethodDelete, "jobs/j1", map[string]any{"jobId": "j1"}, nil, nil, `{}`, "cancelled"},
		{"descript.list_agent_models", http.MethodGet, "agent/models", nil, nil, nil, `{"availableModels":[],"aliases":[]}`, "availableModels"},
		{"descript.prompt_agent", http.MethodPost, "jobs/agent", map[string]any{"prompt": "summarize", "projectId": "p1", "callbackUrl": "https://example.com/cb"}, nil, map[string]string{"prompt": "summarize", "callback_url": "https://example.com/cb"}, `{"job_id":"j1","project_id":"p1","project_url":"https://example.com/p1"}`, "jobId"},
		{"descript.import_media", http.MethodPost, "jobs/import/project_media", map[string]any{"projectId": "p1", "media": []any{map[string]any{"name": "a.mp4", "url": "https://example.com/a.mp4"}}}, nil, nil, `{"job_id":"j2","project_id":"p1","project_url":"https://example.com/p1"}`, "jobId"},
		{"descript.publish_project", http.MethodPost, "jobs/publish", map[string]any{"projectId": "p1", "mediaType": "Video"}, nil, map[string]string{"media_type": "Video"}, `{"job_id":"j3","project_id":"p1","project_url":"https://example.com/p1"}`, "jobId"},
	}

	for _, tc := range cases {
		t.Run(tc.action, func(t *testing.T) {
			var gotMethod, gotPath, gotAuth string
			var gotQuery url.Values
			var gotBody map[string]any
			executor := newDescriptTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
				gotMethod, gotPath, gotAuth, gotQuery = r.Method, r.URL.Path, r.Header.Get("Authorization"), r.URL.Query()
				_ = json.NewDecoder(r.Body).Decode(&gotBody)
				_, _ = io.WriteString(w, tc.response)
			})
			out, err := executor.Execute(context.Background(), contract.ExecuteRequest{
				ActionID: tc.action, Input: tc.input, Credentials: descriptTestCredentials,
			})
			if err != nil {
				t.Fatalf("%s: %v", tc.action, err)
			}
			if gotMethod != tc.method || gotPath != "/"+tc.path || gotAuth != "Bearer descript-secret" {
				t.Errorf("request = %s %s auth=%q", gotMethod, gotPath, gotAuth)
			}
			for key, value := range tc.wantQuery {
				if gotQuery.Get(key) != value {
					t.Errorf("query[%q] = %q, want %q", key, gotQuery.Get(key), value)
				}
			}
			for key, value := range tc.wantBody {
				if gotBody[key] != value {
					t.Errorf("body[%q] = %#v", key, gotBody[key])
				}
			}
			if tc.action == "descript.import_media" {
				media, _ := gotBody["add_media"].(map[string]any)
				entry, _ := media["a.mp4"].(map[string]any)
				if entry["url"] != "https://example.com/a.mp4" {
					t.Errorf("body = %#v", gotBody)
				}
			}
			payload, ok := out.(map[string]any)
			if !ok || payload[tc.wantField] == nil {
				t.Fatalf("payload = %#v", out)
			}
		})
	}
}

func TestDescriptValidationAndErrors(t *testing.T) {
	t.Parallel()

	executor := newDescriptTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusUnauthorized)
		_, _ = io.WriteString(w, `{"error":"unauthorized","message":"denied descript-secret"}`)
	})

	cases := []struct {
		action string
		input  map[string]any
	}{
		{"descript.get_project", map[string]any{}},
		{"descript.get_job", map[string]any{}},
		{"descript.prompt_agent", map[string]any{"prompt": "hi"}},
		{"descript.prompt_agent", map[string]any{"prompt": "hi", "projectName": "New", "compositionId": "c1"}},
		{"descript.import_media", map[string]any{"projectId": "p1", "projectName": "New", "media": []any{}}},
		{"descript.publish_project", map[string]any{"projectId": "p1", "mediaType": "Audio", "resolution": "1080p"}},
	}
	for _, tc := range cases {
		_, err := executor.Execute(context.Background(), contract.ExecuteRequest{
			ActionID: tc.action, Input: tc.input, Credentials: descriptTestCredentials,
		})
		providertest.AssertRuntimeCode(t, err, contract.ErrInvalidInput.Code)
	}

	_, err := executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID: "descript.list_projects", Credentials: `{}`,
	})
	providertest.AssertRuntimeCode(t, err, contract.ErrCredentialInvalid.Code)

	_, err = executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID: "descript.unknown", Credentials: descriptTestCredentials,
	})
	providertest.AssertRuntimeCode(t, err, contract.ErrActionNotFound.Code)

	_, err = executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID: "descript.list_projects", Credentials: descriptTestCredentials,
	})
	providertest.AssertRuntimeCode(t, err, "provider_error")
	if !strings.Contains(err.Error(), "[REDACTED]") || strings.Contains(err.Error(), "descript-secret") {
		t.Fatalf("secret leaked: %v", err)
	}
}
