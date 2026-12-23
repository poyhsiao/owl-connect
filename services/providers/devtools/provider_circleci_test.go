package devtools

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/url"
	"testing"

	"app/services/contract"
	"app/services/providers/providertest"
)

const circleciTestCredentials = `{"apiKey":"test-token"}`

func newCircleciTestExecutor(t *testing.T, handler http.HandlerFunc) *circleciExecutor {
	t.Helper()

	server := providertest.NewProviderTestServer(t, handler)
	executor := NewCircleciExecutor()
	executor.client, executor.baseURL = server.Client(), server.URL

	return executor
}

func TestCircleciGetProject(t *testing.T) {
	t.Parallel()

	var gotPath, gotToken string
	executor := newCircleciTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		gotPath, gotToken = r.URL.EscapedPath(), r.Header.Get("Circle-Token")
		_, _ = io.WriteString(w, `{"slug":"gh/acme/app","name":"app"}`)
	})

	out, err := executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID:    "circleci.get_project",
		Input:       map[string]any{"projectSlug": " /project/gh/acme/app/ "},
		Credentials: circleciTestCredentials,
	})
	if err != nil {
		t.Fatalf("get_project: %v", err)
	}
	if gotPath != "/project/gh%2Facme%2Fapp" {
		t.Errorf("path = %q", gotPath)
	}
	if gotToken != "test-token" {
		t.Errorf("token = %q", gotToken)
	}
	if out.(map[string]any)["name"] != "app" {
		t.Fatalf("payload = %#v", out)
	}
}

func TestCircleciListPipelinesQuery(t *testing.T) {
	t.Parallel()

	var gotQuery url.Values
	executor := newCircleciTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		gotQuery = r.URL.Query()
		_, _ = io.WriteString(w, `{"items":[],"next_page_token":null}`)
	})

	if _, err := executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID:    "circleci.list_pipelines_for_project",
		Input:       map[string]any{"projectSlug": "gh/acme/app", "branch": "main", "pageToken": "abc"},
		Credentials: circleciTestCredentials,
	}); err != nil {
		t.Fatalf("list_pipelines: %v", err)
	}
	if gotQuery.Get("branch") != "main" || gotQuery.Get("page-token") != "abc" {
		t.Fatalf("query = %v", gotQuery)
	}
}

func TestCircleciTriggerPipeline(t *testing.T) {
	t.Parallel()

	var gotBody map[string]any
	executor := newCircleciTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodPost || r.URL.Path != "/project/gh/acme/app/pipeline" {
			t.Errorf("request = %s %s", r.Method, r.URL.Path)
		}
		_ = json.NewDecoder(r.Body).Decode(&gotBody)
		_, _ = io.WriteString(w, `{"id":"p1","state":"created"}`)
	})

	if _, err := executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID:    "circleci.trigger_pipeline",
		Input:       map[string]any{"projectSlug": "gh/acme/app", "branch": "main", "parameters": map[string]any{"run": true}},
		Credentials: circleciTestCredentials,
	}); err != nil {
		t.Fatalf("trigger_pipeline: %v", err)
	}
	if gotBody["branch"] != "main" || gotBody["parameters"].(map[string]any)["run"] != true {
		t.Fatalf("body = %#v", gotBody)
	}
}

func TestCircleciInputErrors(t *testing.T) {
	t.Parallel()

	executor := newCircleciTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		t.Errorf("unexpected request %s", r.URL.Path)
	})

	for _, test := range []struct {
		name   string
		action string
		input  map[string]any
	}{
		{"missing project slug", "circleci.get_project", map[string]any{}},
		{"blank project slug", "circleci.get_project", map[string]any{"projectSlug": "///"}},
		{"missing pipeline", "circleci.get_pipeline", map[string]any{}},
		{"zero job number", "circleci.get_job_details", map[string]any{"projectSlug": "gh/acme/app", "jobNumber": float64(0)}},
		{"fractional job number", "circleci.get_job_details", map[string]any{"projectSlug": "gh/acme/app", "jobNumber": float64(1.5)}},
		{"branch and tag", "circleci.trigger_pipeline", map[string]any{"projectSlug": "gh/acme/app", "branch": "main", "tag": "v1"}},
		{"all branches and branch", "circleci.get_workflow_summary", map[string]any{"projectSlug": "gh/acme/app", "workflowName": "build", "allBranches": true, "branch": "main"}},
	} {
		t.Run(test.name, func(t *testing.T) {
			t.Parallel()
			_, err := executor.Execute(context.Background(), contract.ExecuteRequest{
				ActionID: test.action, Input: test.input, Credentials: circleciTestCredentials,
			})
			providertest.AssertRuntimeCode(t, err, "invalid_input")
		})
	}
}

func TestCircleciNotFoundIsInvalidInput(t *testing.T) {
	t.Parallel()

	executor := newCircleciTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusNotFound)
		_, _ = io.WriteString(w, `{"message":"project not found"}`)
	})

	_, err := executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID:    "circleci.get_project",
		Input:       map[string]any{"projectSlug": "gh/acme/missing"},
		Credentials: circleciTestCredentials,
	})
	providertest.RequireRuntimeStatus(t, err, "invalid_input", http.StatusUnprocessableEntity)
}

func TestCircleciUpstreamError(t *testing.T) {
	t.Parallel()

	executor := newCircleciTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusInternalServerError)
		_, _ = io.WriteString(w, `{"message":"boom test-token"}`)
	})

	_, err := executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID:    "circleci.get_current_user",
		Credentials: circleciTestCredentials,
	})
	providertest.RequireRuntimeStatus(t, err, "provider_error", http.StatusBadGateway)
	if got := err.Error(); got != "boom [REDACTED]" {
		t.Fatalf("message = %q", got)
	}
}

func TestCircleciCredentialErrors(t *testing.T) {
	t.Parallel()

	executor := newCircleciTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		t.Errorf("unexpected request %s", r.URL.Path)
	})

	for _, credentials := range []string{"", "not json", `{"apiKey":" "}`} {
		_, err := executor.Execute(context.Background(), contract.ExecuteRequest{
			ActionID: "circleci.get_current_user", Credentials: credentials,
		})
		providertest.RequireRuntimeStatus(t, err, "connection_credential_invalid", http.StatusUnprocessableEntity)
	}
}

func TestCircleciUnknownAction(t *testing.T) {
	t.Parallel()

	executor := NewCircleciExecutor()
	_, err := executor.Execute(context.Background(), contract.ExecuteRequest{ActionID: "circleci.nope"})
	providertest.AssertRuntimeCode(t, err, "action_not_found")
}
