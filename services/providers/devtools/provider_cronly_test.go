package devtools

import (
	"context"
	"io"
	"net/http"
	"strings"
	"testing"

	"app/services/contract"
	"app/services/providers/providertest"
)

func cronlyTestExecutor(t *testing.T, handler http.HandlerFunc) *cronlyExecutor {
	t.Helper()

	server := providertest.NewProviderTestServer(t, handler)
	executor := NewCronlyExecutor()
	executor.client, executor.baseURL = server.Client(), server.URL

	return executor
}

func cronlyExecute(executor *cronlyExecutor, action string, input map[string]any, credentials string) (any, error) {
	return executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID:    action,
		Input:       input,
		Credentials: credentials,
	})
}

func TestCronlyExecutorProjects(t *testing.T) {
	t.Parallel()
	var requests []string
	var authorization, body string
	executor := cronlyTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		raw, _ := io.ReadAll(r.Body)
		body = string(raw)
		authorization = r.Header.Get("Authorization")
		requests = append(requests, r.Method+" "+r.URL.Path)
		switch r.Method {
		case http.MethodGet:
			if r.URL.Path == "/projects" {
				_, _ = io.WriteString(w, `[{"id":1,"name":"Main","company_id":7}]`)
			} else {
				_, _ = io.WriteString(w, `{"id":1,"name":"Main","company_id":7}`)
			}
		case http.MethodPost:
			_, _ = io.WriteString(w, `{"id":2,"name":"New","company_id":7}`)
		default:
			_, _ = io.WriteString(w, `{}`)
		}
	})
	credentials := `{"apiKey":"secret"}`

	out, err := cronlyExecute(executor, "cronly.list_projects", nil, credentials)
	if err != nil {
		t.Fatalf("list: %v", err)
	}
	if projects := out.(map[string]any)["projects"].([]any); len(projects) != 1 {
		t.Fatalf("output = %#v", out)
	}
	if _, err := cronlyExecute(executor, "cronly.get_project", map[string]any{"id": float64(1)}, credentials); err != nil {
		t.Fatalf("get: %v", err)
	}
	if _, err := cronlyExecute(executor, "cronly.create_project", map[string]any{"name": "New"}, credentials); err != nil {
		t.Fatalf("create: %v", err)
	}
	if body != `{"name":"New"}` {
		t.Fatalf("body = %s", body)
	}
	out, err = cronlyExecute(executor, "cronly.delete_project", map[string]any{"id": float64(1)}, credentials)
	if err != nil {
		t.Fatalf("delete: %v", err)
	}
	if authorization != "Bearer secret" {
		t.Fatalf("authorization = %q", authorization)
	}
	if out.(map[string]any)["deleted"] != true || out.(map[string]any)["id"] != float64(1) {
		t.Fatalf("output = %#v", out)
	}
	if strings.Join(requests, ",") != "GET /projects,GET /projects/1,POST /projects,DELETE /projects/1" {
		t.Fatalf("requests = %v", requests)
	}
}

func TestCronlyExecutorMonitors(t *testing.T) {
	t.Parallel()
	var requests []string
	var body string
	executor := cronlyTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		raw, _ := io.ReadAll(r.Body)
		body = string(raw)
		requests = append(requests, r.Method+" "+r.URL.Path)
		switch {
		case r.Method == http.MethodPost:
			_, _ = io.WriteString(w, `{"id":10,"name":"Job","company_id":7,"timezone":"UTC","schedule":"* * * * *","duration":"90"}`)
		case r.URL.Path == "/monitors":
			_, _ = io.WriteString(w, `[{"id":10,"name":"Job","duration":90}]`)
		default:
			_, _ = io.WriteString(w, `{"id":10,"name":"Job","duration":"90"}`)
		}
	})
	credentials := `{"apiKey":"secret"}`

	out, err := cronlyExecute(executor, "cronly.list_monitors", nil, credentials)
	if err != nil {
		t.Fatalf("list: %v", err)
	}
	if out.(map[string]any)["monitors"].([]any)[0].(map[string]any)["duration"] != float64(90) {
		t.Fatalf("output = %#v", out)
	}
	if _, err := cronlyExecute(executor, "cronly.get_monitor", map[string]any{"id": float64(10)}, credentials); err != nil {
		t.Fatalf("get: %v", err)
	}
	if _, err := cronlyExecute(executor, "cronly.create_monitor", map[string]any{
		"name": "Job", "timezone": "UTC", "schedule": "* * * * *", "duration": float64(90), "project_id": float64(1),
	}, credentials); err != nil {
		t.Fatalf("create: %v", err)
	}
	if body != `{"duration":90,"name":"Job","project_id":1,"schedule":"* * * * *","timezone":"UTC"}` {
		t.Fatalf("body = %s", body)
	}
	if _, err := cronlyExecute(executor, "cronly.delete_monitor", map[string]any{"id": float64(10)}, credentials); err != nil {
		t.Fatalf("delete: %v", err)
	}
	if strings.Join(requests, ",") != "GET /monitors,GET /monitors/10,POST /monitors,DELETE /monitors/10" {
		t.Fatalf("requests = %v", requests)
	}
}

func TestCronlyExecutorInputValidation(t *testing.T) {
	t.Parallel()
	executor := cronlyTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		t.Errorf("unexpected upstream call")
	})
	credentials := `{"apiKey":"secret"}`
	for _, c := range []struct {
		action string
		input  map[string]any
	}{
		{"cronly.get_project", map[string]any{}},
		{"cronly.delete_project", map[string]any{"id": "1"}},
		{"cronly.create_project", map[string]any{"name": ""}},
		{"cronly.create_monitor", map[string]any{"name": "Job"}},
		{"cronly.unknown", nil},
	} {
		_, err := cronlyExecute(executor, c.action, c.input, credentials)
		code := "invalid_input"
		if c.action == "cronly.unknown" {
			code = "action_not_found"
		}
		providertest.AssertRuntimeCode(t, err, code)
	}
}

func TestCronlyExecutorCredentialValidation(t *testing.T) {
	t.Parallel()
	executor := cronlyTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		t.Errorf("unexpected upstream call")
	})
	for _, credentials := range []string{"", "not-json", `{}`, `{"apiKey":"  "}`} {
		_, err := cronlyExecute(executor, "cronly.list_projects", nil, credentials)
		providertest.RequireRuntimeStatus(t, err, "connection_credential_invalid", http.StatusUnprocessableEntity)
	}
}

func TestCronlyExecutorUpstreamErrorsAndRedaction(t *testing.T) {
	t.Parallel()
	for _, test := range []struct {
		status int
		body   string
		code   string
	}{
		{http.StatusTooManyRequests, `{"reason":"slow"}`, "rate_limited"},
		{http.StatusUnauthorized, `{"reason":"bad secret"}`, "provider_error"},
		{http.StatusOK, `{"status":"error","reason":"denied"}`, "provider_error"},
		{http.StatusOK, `not json`, "provider_error"},
	} {
		executor := cronlyTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
			w.WriteHeader(test.status)
			_, _ = io.WriteString(w, test.body)
		})
		_, err := cronlyExecute(executor, "cronly.list_projects", nil, `{"apiKey":"secret"}`)
		providertest.AssertRuntimeCode(t, err, test.code)
		if strings.Contains(err.Error(), "secret") {
			t.Fatalf("secret leaked in error: %v", err)
		}
	}
}
