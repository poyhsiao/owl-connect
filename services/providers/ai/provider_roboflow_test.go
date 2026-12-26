package ai

import (
	"context"
	"net/http"
	"strings"
	"testing"

	"app/services/contract"
	"app/services/providers/providertest"
)

const roboflowTestCredentials = `{"apiKey":"roboflow-secret"}`

func newRoboflowTestExecutor(t *testing.T, handler http.HandlerFunc) *roboflowExecutor {
	t.Helper()
	server := providertest.NewProviderTestServer(t, handler)
	executor := NewRoboflowExecutor()
	executor.baseURL = server.URL
	executor.detectURL = server.URL
	return executor
}

func TestRoboflowActions(t *testing.T) {
	t.Parallel()

	cases := []struct {
		action     string
		input      map[string]any
		wantMethod string
		wantPath   string
		wantQuery  map[string]string
		response   string
	}{
		{
			action: "roboflow.list_projects", wantMethod: http.MethodGet, wantPath: "/",
			wantQuery: map[string]string{"api_key": "roboflow-secret"},
			response:  `{"workspace":"acme","projects":{"p1":{"name":"cats"}}}`,
		},
		{
			action: "roboflow.get_project_versions", input: map[string]any{"workspace": "acme", "project": "cats"},
			wantMethod: http.MethodGet, wantPath: "/acme/cats",
			wantQuery: map[string]string{"api_key": "roboflow-secret"},
			response:  `{"project":{"name":"cats"},"versions":[{"id":"1"}]}`,
		},
		{
			action: "roboflow.detect_objects", input: map[string]any{"project": "cats", "version": 2, "imageUrl": "https://example.test/a.jpg"},
			wantMethod: http.MethodPost, wantPath: "/cats/2",
			wantQuery: map[string]string{"api_key": "roboflow-secret", "image": "https://example.test/a.jpg"},
			response:  `{"predictions":[{"class":"cat","confidence":0.9}],"image":{"width":640,"height":480},"time":0.12}`,
		},
		{
			action:     "roboflow.run_workflow",
			input:      map[string]any{"specification": map[string]any{"version": "1.0"}, "inputs": map[string]any{"image": map[string]any{"type": "url", "value": "https://example.test/a.jpg"}}},
			wantMethod: http.MethodPost, wantPath: "/workflows/run",
			response: `{"outputs":[{"predictions":[]}]}`,
		},
		{
			action: "roboflow.get_server_metrics", wantMethod: http.MethodGet, wantPath: "/metrics",
			response: `roboflow_requests_total 3`,
		},
	}

	for _, tc := range cases {
		t.Run(tc.action, func(t *testing.T) {
			t.Parallel()
			executor := newRoboflowTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
				if r.Method != tc.wantMethod || r.URL.Path != tc.wantPath {
					t.Errorf("request = %s %s, want %s %s", r.Method, r.URL.Path, tc.wantMethod, tc.wantPath)
				}
				for key, want := range tc.wantQuery {
					if got := r.URL.Query().Get(key); got != want {
						t.Errorf("query[%s] = %q, want %q", key, got, want)
					}
				}
				_, _ = w.Write([]byte(tc.response))
			})
			out, err := executor.Execute(context.Background(), contract.ExecuteRequest{
				ActionID: tc.action, Credentials: roboflowTestCredentials, Input: tc.input,
			})
			if err != nil {
				t.Fatalf("Execute: %v", err)
			}
			result := out.(map[string]any)
			switch tc.action {
			case "roboflow.list_projects":
				projects := result["projects"].([]map[string]any)
				if len(projects) != 1 || projects[0]["id"] != "p1" {
					t.Fatalf("unexpected projects: %#v", projects)
				}
			case "roboflow.detect_objects":
				predictions := result["predictions"].([]any)
				if len(predictions) != 1 || result["timeSeconds"] != 0.12 {
					t.Fatalf("unexpected detection: %v", result)
				}
			case "roboflow.get_server_metrics":
				if result["metricsText"] != "roboflow_requests_total 3" {
					t.Fatalf("unexpected metrics: %v", result)
				}
			default:
				if len(result) == 0 {
					t.Fatalf("empty result")
				}
			}
		})
	}
}

func TestRoboflowValidationAndErrors(t *testing.T) {
	t.Parallel()

	executor := newRoboflowTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusTooManyRequests)
		_, _ = w.Write([]byte(`{"message":"roboflow-secret throttled"}`))
	})
	_, err := executor.Execute(context.Background(), contract.ExecuteRequest{ActionID: "roboflow.list_projects", Credentials: `bad`})
	providertest.AssertRuntimeCode(t, err, contract.ErrCredentialInvalid.Code)

	_, err = executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID: "roboflow.run_workflow", Credentials: roboflowTestCredentials,
	})
	providertest.AssertRuntimeCode(t, err, contract.ErrInvalidInput.Code)

	_, err = executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID: "roboflow.list_projects", Credentials: roboflowTestCredentials,
	})
	providertest.RequireRuntimeStatus(t, err, "rate_limited", http.StatusTooManyRequests)
	if !strings.Contains(err.Error(), "[REDACTED]") || strings.Contains(err.Error(), "roboflow-secret") {
		t.Fatalf("secret leaked: %v", err)
	}

	_, err = executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID: "roboflow.unknown", Credentials: roboflowTestCredentials,
	})
	providertest.AssertRuntimeCode(t, err, contract.ErrActionNotFound.Code)
}
