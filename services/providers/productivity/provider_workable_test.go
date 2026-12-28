package productivity

import (
	"context"
	"net/http"
	"strings"
	"testing"

	"app/services/contract"
	"app/services/providers/providertest"
)

const workableTestCredentials = `{"apiKey":"workable-secret","subdomain":"acme"}`

func newWorkableTestExecutor(t *testing.T, handler http.HandlerFunc) *workableExecutor {
	t.Helper()
	server := providertest.NewProviderTestServer(t, handler)
	executor := NewWorkableExecutor()
	executor.client, executor.baseURL, executor.overrideBaseURL = server.Client(), server.URL, true
	return executor
}

func TestWorkableActions(t *testing.T) {
	t.Parallel()
	var gotPath, gotAuth, gotQuery string
	executor := newWorkableTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		gotPath, gotAuth, gotQuery = r.URL.Path, r.Header.Get("Authorization"), r.URL.RawQuery
		switch {
		case r.URL.Path == "/jobs" && r.URL.Query().Get("shortcode") == "":
			_, _ = w.Write([]byte(`{"jobs":[{"shortcode":"ENG"}],"paging":{"next":null}}`))
		case strings.HasPrefix(r.URL.Path, "/jobs/"):
			_, _ = w.Write([]byte(`{"shortcode":"ENG","title":"Engineer"}`))
		case r.URL.Path == "/candidates":
			_, _ = w.Write([]byte(`{"candidates":[{"id":"c1","name":"Ada"}],"paging":{}}`))
		case strings.HasPrefix(r.URL.Path, "/candidates/"):
			_, _ = w.Write([]byte(`{"candidate":{"id":"c1","name":"Ada"}}`))
		default:
			w.WriteHeader(http.StatusNotFound)
		}
	})

	out, err := executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID: "workable.list_jobs", Credentials: workableTestCredentials,
		Input: map[string]any{"include_fields": []any{"full", "sections"}, "limit": float64(10)},
	})
	if err != nil {
		t.Fatalf("list_jobs: %v", err)
	}
	if gotPath != "/jobs" || gotAuth != "Bearer workable-secret" || !strings.Contains(gotQuery, "include_fields=full%2Csections") ||
		len(out.(map[string]any)["jobs"].([]any)) != 1 {
		t.Fatalf("path=%s auth=%s query=%s out=%#v", gotPath, gotAuth, gotQuery, out)
	}

	out, err = executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID: "workable.get_job", Credentials: workableTestCredentials,
		Input: map[string]any{"shortcode": "ENG"},
	})
	if err != nil || gotPath != "/jobs/ENG" || out.(map[string]any)["job"].(map[string]any)["title"] != "Engineer" {
		t.Fatalf("get_job: err=%v path=%s out=%#v", err, gotPath, out)
	}

	out, err = executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID: "workable.list_candidates", Credentials: workableTestCredentials,
		Input: map[string]any{"stage": "sourced"},
	})
	if err != nil || len(out.(map[string]any)["candidates"].([]any)) != 1 || !strings.Contains(gotQuery, "stage=sourced") {
		t.Fatalf("list_candidates: err=%v query=%s out=%#v", err, gotQuery, out)
	}

	out, err = executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID: "workable.get_candidate", Credentials: workableTestCredentials,
		Input: map[string]any{"id": "c1"},
	})
	if err != nil || gotPath != "/candidates/c1" || out.(map[string]any)["candidate"].(map[string]any)["name"] != "Ada" {
		t.Fatalf("get_candidate: err=%v path=%s out=%#v", err, gotPath, out)
	}
}

func TestWorkableValidationAndErrors(t *testing.T) {
	t.Parallel()
	executor := newWorkableTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		if strings.HasPrefix(r.URL.Path, "/jobs/") || strings.HasPrefix(r.URL.Path, "/candidates/") {
			w.WriteHeader(http.StatusNotFound)
			_, _ = w.Write([]byte(`{"error":"job workable-secret not found"}`))
			return
		}
		w.WriteHeader(http.StatusUnauthorized)
		_, _ = w.Write([]byte(`{"error":"invalid token workable-secret"}`))
	})

	_, err := executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID: "workable.get_job", Credentials: workableTestCredentials,
	})
	providertest.AssertRuntimeCode(t, err, contract.ErrInvalidInput.Code)
	_, err = executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID: "workable.get_candidate", Credentials: workableTestCredentials,
	})
	providertest.AssertRuntimeCode(t, err, contract.ErrInvalidInput.Code)

	_, err = executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID: "workable.list_jobs", Credentials: workableTestCredentials,
	})
	providertest.RequireRuntimeStatus(t, err, "provider_error", http.StatusBadGateway)
	if strings.Contains(err.Error(), "workable-secret") || !strings.Contains(err.Error(), "[REDACTED]") {
		t.Fatalf("secret leaked: %v", err)
	}

	for _, credentials := range []string{
		"", "not-json", `{"apiKey":" "}`, `{"apiKey":"workable-secret"}`,
		`{"apiKey":"workable-secret","subdomain":"bad.host"}`,
	} {
		_, err = executor.Execute(context.Background(), contract.ExecuteRequest{
			ActionID: "workable.list_jobs", Credentials: credentials,
		})
		providertest.AssertRuntimeCode(t, err, contract.ErrCredentialInvalid.Code)
	}
	_, err = executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID: "workable.unknown", Credentials: workableTestCredentials,
	})
	providertest.AssertRuntimeCode(t, err, contract.ErrActionNotFound.Code)
}
