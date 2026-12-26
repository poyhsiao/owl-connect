package devtools

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"testing"

	"app/services/contract"
	"app/services/providers/providertest"
)

const buildkiteTestCredentials = `{"apiKey":"test-key"}`

func newBuildkiteTestExecutor(t *testing.T, handler http.HandlerFunc) *buildkiteExecutor {
	t.Helper()

	server := providertest.NewProviderTestServer(t, handler)
	executor := NewBuildkiteExecutor()
	executor.client, executor.baseURL = server.Client(), server.URL

	return executor
}

func TestBuildkiteListOrganizations(t *testing.T) {
	t.Parallel()

	var path, authorization, query string
	executor := newBuildkiteTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		path, authorization, query = r.URL.Path, r.Header.Get("Authorization"), r.URL.RawQuery
		w.Header().Set("Link", `<https://api.buildkite.com/v2/organizations?page=2>; rel="next", <https://api.buildkite.com/v2/organizations?page=1>; rel="first"`)
		_, _ = w.Write([]byte(`[{"id":"o1","name":"Acme"}]`))
	})

	out, err := executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID:    "buildkite.list_organizations",
		Input:       map[string]any{"page": float64(1), "per_page": float64(50)},
		Credentials: buildkiteTestCredentials,
	})
	if err != nil {
		t.Fatalf("list_organizations: %v", err)
	}
	if path != "/organizations" || authorization != "Bearer test-key" {
		t.Fatalf("request = %q %q", path, authorization)
	}
	if query != "page=1&per_page=50" {
		t.Fatalf("query = %q", query)
	}
	payload := out.(map[string]any)
	if len(payload["organizations"].([]any)) != 1 {
		t.Fatalf("organizations = %#v", payload["organizations"])
	}
	links := payload["links"].(map[string]any)
	if links["next"] != "https://api.buildkite.com/v2/organizations?page=2" || links["first"] != "https://api.buildkite.com/v2/organizations?page=1" {
		t.Fatalf("links = %#v", links)
	}
	if links["prev"] != nil || links["last"] != nil {
		t.Fatalf("links = %#v", links)
	}
}

func TestBuildkiteCreateBuild(t *testing.T) {
	t.Parallel()

	var method, path string
	var body map[string]any
	executor := newBuildkiteTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		method, path = r.Method, r.URL.Path
		raw, _ := io.ReadAll(r.Body)
		_ = json.Unmarshal(raw, &body)
		_, _ = w.Write([]byte(`{"id":"b1","number":3}`))
	})

	_, err := executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID: "buildkite.create_build",
		Input: map[string]any{
			"org_slug":       "acme",
			"pipeline_slug":  "deploy",
			"commit":         "abc123",
			"branch":         "main",
			"message":        "ship it",
			"env":            map[string]any{"STAGE": "prod"},
			"clean_checkout": true,
		},
		Credentials: buildkiteTestCredentials,
	})
	if err != nil {
		t.Fatalf("create_build: %v", err)
	}
	if method != http.MethodPost || path != "/organizations/acme/pipelines/deploy/builds" {
		t.Fatalf("request = %s %s", method, path)
	}
	if body["commit"] != "abc123" || body["branch"] != "main" || body["message"] != "ship it" || body["clean_checkout"] != true {
		t.Fatalf("body = %#v", body)
	}
	if env, ok := body["env"].(map[string]any); !ok || env["STAGE"] != "prod" {
		t.Fatalf("env = %#v", body["env"])
	}
	if _, ok := body["author"]; ok {
		t.Fatalf("unexpected author in body: %#v", body)
	}
}

func TestBuildkiteGetBuild(t *testing.T) {
	t.Parallel()

	var path, query string
	executor := newBuildkiteTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		path, query = r.URL.Path, r.URL.RawQuery
		_, _ = w.Write([]byte(`{"id":"b1","number":3}`))
	})

	_, err := executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID:    "buildkite.get_build",
		Input:       map[string]any{"org_slug": "acme", "pipeline_slug": "deploy", "number": float64(3), "include_retried_jobs": true},
		Credentials: buildkiteTestCredentials,
	})
	if err != nil {
		t.Fatalf("get_build: %v", err)
	}
	if path != "/organizations/acme/pipelines/deploy/builds/3" || query != "include_retried_jobs=true" {
		t.Fatalf("request = %q %q", path, query)
	}
}

func TestBuildkiteInvalidInput(t *testing.T) {
	t.Parallel()

	executor := newBuildkiteTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {})

	for _, test := range []struct {
		action string
		input  map[string]any
	}{
		{"buildkite.get_organization", map[string]any{}},
		{"buildkite.get_build", map[string]any{"org_slug": "acme", "pipeline_slug": "deploy", "number": float64(0)}},
		{"buildkite.list_builds_for_organization", map[string]any{"org_slug": "acme", "per_page": float64(101)}},
		{"buildkite.create_build", map[string]any{"org_slug": "acme", "pipeline_slug": "deploy", "commit": "abc"}},
	} {
		_, err := executor.Execute(context.Background(), contract.ExecuteRequest{
			ActionID:    test.action,
			Input:       test.input,
			Credentials: buildkiteTestCredentials,
		})
		providertest.RequireRuntimeStatus(t, err, "invalid_input", http.StatusUnprocessableEntity)
	}
}

func TestBuildkiteUpstreamError(t *testing.T) {
	t.Parallel()

	executor := newBuildkiteTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusInternalServerError)
		_, _ = w.Write([]byte(`{"message":"boom"}`))
	})

	_, err := executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID:    "buildkite.get_current_user",
		Credentials: buildkiteTestCredentials,
	})
	providertest.RequireRuntimeStatus(t, err, "provider_error", http.StatusBadGateway)
}

func TestBuildkiteCredentialError(t *testing.T) {
	t.Parallel()

	executor := newBuildkiteTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {})

	_, err := executor.Execute(context.Background(), contract.ExecuteRequest{ActionID: "buildkite.get_current_user"})
	providertest.RequireRuntimeStatus(t, err, "connection_credential_invalid", http.StatusUnprocessableEntity)
}
