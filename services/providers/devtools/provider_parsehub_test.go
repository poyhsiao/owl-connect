package devtools

import (
	"context"
	"errors"
	"io"
	"net/http"
	"net/url"
	"testing"

	"app/services/contract"
	"app/services/providers/providertest"
)

func parsehubTestExecutor(t *testing.T, handler http.HandlerFunc) *parsehubExecutor {
	t.Helper()

	server := providertest.NewProviderTestServer(t, handler)
	executor := NewParsehubExecutor()
	executor.client, executor.baseURL = server.Client(), server.URL

	return executor
}

func parsehubExecute(executor *parsehubExecutor, action string, input map[string]any, credentials string) (any, error) {
	return executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID:    action,
		Input:       input,
		Credentials: credentials,
	})
}

func TestParsehubExecutorListProjects(t *testing.T) {
	t.Parallel()
	var lastQuery url.Values
	executor := parsehubTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/projects" {
			t.Errorf("path = %s", r.URL.Path)
		}
		lastQuery = r.URL.Query()
		_, _ = io.WriteString(w, `{
			"projects": [{
				"token": "p1",
				"name": "Project",
				"last_run": {"token": "r1", "status": "complete", "data": "https://data", "date_created": "d1", "date_updated": "d2"},
				"templates": [{"name": "main", "template_token": "t1"}]
			}],
			"total_projects": 7,
			"limit": 1,
			"offset": 2
		}`)
	})

	out, err := parsehubExecute(executor, "parsehub.list_projects", map[string]any{"limit": 1, "offset": 2}, `{"apiKey":"secret"}`)
	if err != nil {
		t.Fatalf("execute: %v", err)
	}
	if lastQuery.Get("api_key") != "secret" || lastQuery.Get("limit") != "1" || lastQuery.Get("offset") != "2" {
		t.Fatalf("query = %v", lastQuery)
	}
	result, ok := out.(map[string]any)
	if !ok {
		t.Fatalf("output = %#v", out)
	}
	if result["totalProjects"] != 7 || result["limit"] != float64(1) || result["offset"] != float64(2) {
		t.Fatalf("result = %#v", result)
	}
	projects, _ := result["projects"].([]any)
	project, _ := projects[0].(map[string]any)
	if project["token"] != "p1" || project["name"] != "Project" {
		t.Fatalf("project = %#v", project)
	}
	lastRun, _ := project["lastRun"].(map[string]any)
	if lastRun["token"] != "r1" || lastRun["status"] != "complete" || lastRun["dateCreated"] != "d1" {
		t.Fatalf("lastRun = %#v", lastRun)
	}
	templates, _ := project["templates"].([]any)
	template, _ := templates[0].(map[string]any)
	if template["name"] != "main" || template["templateToken"] != "t1" {
		t.Fatalf("template = %#v", template)
	}
}

func TestParsehubExecutorListProjectsDefaults(t *testing.T) {
	t.Parallel()
	executor := parsehubTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		_, _ = io.WriteString(w, `{"projects":[]}`)
	})

	out, err := parsehubExecute(executor, "parsehub.list_projects", map[string]any{}, `{"apiKey":"secret"}`)
	if err != nil {
		t.Fatalf("execute: %v", err)
	}
	result, _ := out.(map[string]any)
	if result["totalProjects"] != 0 || result["limit"] != nil || result["offset"] != nil {
		t.Fatalf("result = %#v", result)
	}
}

func TestParsehubExecutorGetProject(t *testing.T) {
	t.Parallel()
	executor := parsehubTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/projects/p1" {
			t.Errorf("path = %s", r.URL.Path)
		}
		_, _ = io.WriteString(w, `{"token":"p1","title":"Title","last_run":"r1","last_ready_run":"r2","options_json":"{}","main_template":"main","main_site":"https://site"}`)
	})

	out, err := parsehubExecute(executor, "parsehub.get_project", map[string]any{"projectToken": "p1"}, `{"apiKey":"secret"}`)
	if err != nil {
		t.Fatalf("execute: %v", err)
	}
	result, _ := out.(map[string]any)
	project, ok := result["project"].(map[string]any)
	if !ok {
		t.Fatalf("project = %#v", result["project"])
	}
	if project["token"] != "p1" || project["name"] != "Title" || project["title"] != "Title" {
		t.Fatalf("project = %#v", project)
	}
	if project["lastRunToken"] != "r1" || project["lastReadyRunToken"] != "r2" || project["mainTemplate"] != "main" {
		t.Fatalf("project = %#v", project)
	}
}

func TestParsehubExecutorInputValidation(t *testing.T) {
	t.Parallel()
	executor := parsehubTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		t.Errorf("unexpected upstream call")
	})

	for _, input := range []map[string]any{{"limit": 1.5}, {"offset": "x"}} {
		_, err := parsehubExecute(executor, "parsehub.list_projects", input, `{"apiKey":"secret"}`)
		providertest.AssertRuntimeCode(t, err, "invalid_input")
	}
	for _, input := range []map[string]any{{}, {"projectToken": ""}, {"projectToken": 42}} {
		_, err := parsehubExecute(executor, "parsehub.get_project", input, `{"apiKey":"secret"}`)
		providertest.AssertRuntimeCode(t, err, "invalid_input")
	}

	_, err := executor.Execute(context.Background(), contract.ExecuteRequest{ActionID: "parsehub.unknown"})
	providertest.AssertRuntimeCode(t, err, "action_not_found")
}

func TestParsehubExecutorUpstreamErrors(t *testing.T) {
	t.Parallel()
	tests := []struct {
		status int
		body   string
		code   string
	}{
		{http.StatusTooManyRequests, `{"message":"slow down"}`, "rate_limited"},
		{http.StatusUnauthorized, `{"detail":"bad key"}`, "provider_error"},
		{http.StatusForbidden, `plain`, "provider_error"},
		{http.StatusBadRequest, `{"message":"bad"}`, "provider_error"},
		{http.StatusNotFound, `{}`, "provider_error"},
		{http.StatusInternalServerError, ``, "provider_error"},
	}
	for _, test := range tests {
		executor := parsehubTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
			w.WriteHeader(test.status)
			_, _ = io.WriteString(w, test.body)
		})

		_, err := parsehubExecute(executor, "parsehub.list_projects", map[string]any{}, `{"apiKey":"secret"}`)
		providertest.AssertRuntimeCode(t, err, test.code)
	}
}

func TestParsehubExecutorInvalidResponses(t *testing.T) {
	t.Parallel()
	for name, body := range map[string]string{
		"non-json list":     `not json`,
		"list not map":      `[]`,
		"project not map":   `{"projects":["x"]}`,
		"missing token":     `{"projects":[{"name":"n"}]}`,
		"missing name":      `{"projects":[{"token":"t"}]}`,
		"template missing":  `{"projects":[{"token":"t","name":"n","templates":[{}]}]}`,
		"detail not map":    `[]`,
		"detail missing id": `{"name":"n"}`,
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			executor := parsehubTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
				_, _ = io.WriteString(w, body)
			})

			action := "parsehub.list_projects"
			input := map[string]any{}
			if name == "detail not map" || name == "detail missing id" {
				action = "parsehub.get_project"
				input = map[string]any{"projectToken": "p1"}
			}
			_, err := parsehubExecute(executor, action, input, `{"apiKey":"secret"}`)
			providertest.AssertRuntimeCode(t, err, "provider_error")
		})
	}
}

func TestParsehubExecutorCredentialValidation(t *testing.T) {
	t.Parallel()
	executor := parsehubTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		t.Errorf("unexpected upstream call")
	})

	for _, credentials := range []string{"", "not-json", `{}`, `{"apiKey":"  "}`} {
		_, err := parsehubExecute(executor, "parsehub.list_projects", map[string]any{}, credentials)
		var runtimeError *contract.RuntimeError
		if !errors.As(err, &runtimeError) || runtimeError.Code != "connection_credential_invalid" || runtimeError.Status != http.StatusUnprocessableEntity {
			t.Fatalf("credentials %q: error = %v, want connection_credential_invalid/422", credentials, err)
		}
	}
}
