package productivity

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"net/url"
	"testing"

	"app/services/contract"
	"app/services/providers/providertest"
)

const basinTestCredentials = `{"apiKey":"basin-key"}`

func basinTestExecutor(server *httptest.Server) *basinExecutor {
	return &basinExecutor{client: server.Client(), baseURL: server.URL}
}

func basinExecute(executor *basinExecutor, action string, input map[string]any, credentials string) (any, error) {
	return executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID:    action,
		Input:       input,
		Credentials: credentials,
	})
}

func TestBasinActions(t *testing.T) {
	t.Parallel()
	var method, path, token string
	var query url.Values
	var body map[string]any
	status := http.StatusOK
	response := `{}`
	server := providertest.NewProviderTestServer(t, func(w http.ResponseWriter, r *http.Request) {
		method, path, query, token = r.Method, r.URL.Path, r.URL.Query(), r.Header.Get("Authorization")
		raw, _ := io.ReadAll(r.Body)
		body = nil
		_ = json.Unmarshal(raw, &body)
		w.WriteHeader(status)
		_, _ = io.WriteString(w, response)
	})
	executor := basinTestExecutor(server)

	response = `{"projects":[{"id":1,"name":"site"}],"meta":{"count":1}}`
	out, err := basinExecute(executor, "basin.list_projects", map[string]any{"page": float64(2), "query": "site"}, basinTestCredentials)
	if err != nil {
		t.Fatalf("list projects: %v", err)
	}
	if method != http.MethodGet || path != "/api/v1/projects" || token != "Token basin-key" {
		t.Fatalf("request = %s %s token=%s", method, path, token)
	}
	if query.Get("page") != "2" || query.Get("query") != "site" {
		t.Fatalf("query = %s", query.Encode())
	}
	if _, ok := out.(map[string]any)["projects"]; !ok {
		t.Fatalf("out = %#v", out)
	}

	response = `{"id":3,"name":"Contact"}`
	if _, err := basinExecute(executor, "basin.create_form", map[string]any{
		"name": "Contact", "timezone": "Europe/Warsaw", "project_id": float64(3), "redirect_url": "https://example.com/thanks",
	}, basinTestCredentials); err != nil {
		t.Fatalf("create form: %v", err)
	}
	if method != http.MethodPost || path != "/api/v1/forms/" {
		t.Fatalf("request = %s %s", method, path)
	}
	form, _ := body["form"].(map[string]any)
	if form["name"] != "Contact" || form["project_id"] != float64(3) || form["redirect_url"] != "https://example.com/thanks" {
		t.Fatalf("body = %#v", body)
	}

	response = `{"id":"abc"}`
	if _, err := basinExecute(executor, "basin.get_form", map[string]any{"form_id": "abc"}, basinTestCredentials); err != nil {
		t.Fatalf("get form: %v", err)
	}
	if path != "/api/v1/forms/abc" {
		t.Fatalf("path = %s", path)
	}

	response = `{"submissions":[{"id":9}],"meta":{"page":1}}`
	if _, err := basinExecute(executor, "basin.list_submissions", map[string]any{
		"form_id": "abc", "filter_by": "spam", "order_by": "date_desc",
	}, basinTestCredentials); err != nil {
		t.Fatalf("list submissions: %v", err)
	}
	if path != "/api/v1/submissions/" || query.Get("form_id") != "abc" || query.Get("filter_by") != "spam" || query.Get("order_by") != "date_desc" {
		t.Fatalf("path = %s query = %s", path, query.Encode())
	}

	status = http.StatusNoContent
	response = ``
	out, err = basinExecute(executor, "basin.delete_submission", map[string]any{"submission_id": float64(9)}, basinTestCredentials)
	if err != nil {
		t.Fatalf("delete submission: %v", err)
	}
	if method != http.MethodDelete || path != "/api/v1/submissions/9" || out.(map[string]any)["success"] != true {
		t.Fatalf("request = %s %s out = %#v", method, path, out)
	}
}

func TestBasinIdentity(t *testing.T) {
	t.Parallel()
	path := ""
	server := providertest.NewProviderTestServer(t, func(w http.ResponseWriter, r *http.Request) {
		path = r.URL.Path
		_, _ = io.WriteString(w, `{"projects":[]}`)
	})
	executor := basinTestExecutor(server)
	identity, err := executor.QueryIdentity(context.Background(), basinTestCredentials)
	if err != nil || identity != "basin" || path != "/api/v1/projects" {
		t.Fatalf("identity = %q path = %q err = %v", identity, path, err)
	}

	server = providertest.NewProviderTestServer(t, func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusUnauthorized)
		_, _ = io.WriteString(w, `{"error":"bad key"}`)
	})
	executor = basinTestExecutor(server)
	_, err = executor.QueryIdentity(context.Background(), basinTestCredentials)
	providertest.AssertRuntimeCode(t, err, "connection_credential_invalid")
}

func TestBasinInvalidInput(t *testing.T) {
	t.Parallel()
	executor := basinTestExecutor(providertest.NewProviderTestServer(t, func(w http.ResponseWriter, r *http.Request) {
		t.Errorf("unexpected upstream call")
	}))
	for _, test := range []struct {
		action string
		input  map[string]any
	}{
		{"basin.get_project", map[string]any{}},
		{"basin.create_project", map[string]any{}},
		{"basin.get_form", map[string]any{}},
		{"basin.get_form", map[string]any{"form_id": "../projects"}},
		{"basin.update_form", map[string]any{"form_id": ".."}},
		{"basin.delete_form", map[string]any{"form_id": "a/b"}},
		{"basin.create_form", map[string]any{"name": "n", "project_id": float64(1)}},
		{"basin.create_form", map[string]any{"name": "n", "timezone": "UTC"}},
		{"basin.get_submission", map[string]any{"submission_id": float64(0)}},
		{"basin.create_form_webhook", map[string]any{"form_id": float64(1), "name": "hook"}},
	} {
		_, err := basinExecute(executor, test.action, test.input, basinTestCredentials)
		providertest.AssertRuntimeCode(t, err, "invalid_input")
	}

	_, err := basinExecute(executor, "basin.unknown", map[string]any{}, basinTestCredentials)
	providertest.AssertRuntimeCode(t, err, "action_not_found")
}

func TestBasinUpstreamErrors(t *testing.T) {
	t.Parallel()
	status := http.StatusOK
	response := `{"error":"nope"}`
	server := providertest.NewProviderTestServer(t, func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(status)
		_, _ = io.WriteString(w, response)
	})
	executor := basinTestExecutor(server)
	for _, test := range []struct {
		status int
		code   string
	}{
		{http.StatusUnauthorized, "provider_error"},
		{http.StatusForbidden, "provider_error"},
		{http.StatusNotFound, "provider_error"},
		{http.StatusUnprocessableEntity, "invalid_input"},
		{http.StatusTooManyRequests, "rate_limited"},
		{http.StatusInternalServerError, "provider_error"},
	} {
		status = test.status
		_, err := basinExecute(executor, "basin.list_projects", map[string]any{}, basinTestCredentials)
		providertest.AssertRuntimeCode(t, err, test.code)
	}

	status = http.StatusOK
	response = `not json`
	_, err := basinExecute(executor, "basin.list_projects", map[string]any{}, basinTestCredentials)
	providertest.AssertRuntimeCode(t, err, "provider_error")
}

func TestBasinCredentialErrors(t *testing.T) {
	t.Parallel()
	executor := basinTestExecutor(providertest.NewProviderTestServer(t, func(w http.ResponseWriter, r *http.Request) {
		t.Errorf("unexpected upstream call")
	}))
	for _, credentials := range []string{"", "not-json", `{}`, `{"apiKey":" "}`} {
		_, err := basinExecute(executor, "basin.list_projects", map[string]any{}, credentials)
		providertest.AssertRuntimeCode(t, err, "connection_credential_invalid")
	}
}
