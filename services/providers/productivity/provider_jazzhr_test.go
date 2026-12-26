package productivity

import (
	"context"
	"net/http"
	"strings"
	"testing"

	"app/services/contract"
	"app/services/providers/providertest"
)

const jazzhrTestCredentials = `{"apiKey":"secret-key"}`

func newJazzhrTestExecutor(t *testing.T, handler http.HandlerFunc) *JazzhrExecutor {
	t.Helper()

	server := providertest.NewProviderTestServer(t, handler)
	return &JazzhrExecutor{Client: server.Client(), BaseURL: server.URL}
}

func TestJazzhrListAndGet(t *testing.T) {
	t.Parallel()

	executor := newJazzhrTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		if got := r.URL.Query().Get("apikey"); got != "secret-key" {
			t.Errorf("apikey = %q", got)
		}
		switch r.URL.Path {
		case "/jobs", "/jobs/title/Engineer/page/2":
			_, _ = w.Write([]byte(`[{"id":"1","title":"Engineer"}]`))
		case "/jobs/42":
			_, _ = w.Write([]byte(`{"id":"42","title":"Engineer"}`))
		case "/applicants":
			_, _ = w.Write([]byte(`{"applicants":[{"id":"7"}]}`))
		case "/users/9":
			_, _ = w.Write([]byte(`{"id":"9","email":"a@example.test"}`))
		default:
			t.Errorf("unexpected path %q", r.URL.Path)
			w.WriteHeader(http.StatusNotFound)
		}
	})

	out, err := executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID:    "jazzhr.list_jobs",
		Credentials: jazzhrTestCredentials,
		Input:       map[string]any{"title": "Engineer", "page": 2},
	})
	if err != nil {
		t.Fatalf("list_jobs: %v", err)
	}
	jobs, ok := out.(map[string]any)["jobs"].([]any)
	if !ok || len(jobs) != 1 {
		t.Fatalf("jobs = %#v", out)
	}
	out, err = executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID: "jazzhr.get_job", Credentials: jazzhrTestCredentials,
		Input: map[string]any{"job_id": "42"},
	})
	if err != nil || out.(map[string]any)["job"].(map[string]any)["id"] != "42" {
		t.Fatalf("get_job = %#v, %v", out, err)
	}
	out, err = executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID: "jazzhr.list_applicants", Credentials: jazzhrTestCredentials,
	})
	if err != nil || len(out.(map[string]any)["applicants"].([]any)) != 1 {
		t.Fatalf("list_applicants = %#v, %v", out, err)
	}
	out, err = executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID: "jazzhr.get_user", Credentials: jazzhrTestCredentials,
		Input: map[string]any{"user_id": "9"},
	})
	if err != nil || out.(map[string]any)["user"].(map[string]any)["email"] != "a@example.test" {
		t.Fatalf("get_user = %#v, %v", out, err)
	}
}

func TestJazzhrValidationAndCredentialErrors(t *testing.T) {
	t.Parallel()

	executor := newJazzhrTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		t.Error("request must not reach JazzHR")
	})
	for _, input := range []map[string]any{
		{"job_id": ""}, {"job_id": "a/b?x=1"}, {"applicant_id": 42}, {"user_id": "../etc"},
	} {
		_, err := executor.Execute(context.Background(), contract.ExecuteRequest{
			ActionID: "jazzhr.get_job", Credentials: jazzhrTestCredentials, Input: input,
		})
		if err == nil {
			t.Fatalf("expected validation error for %#v", input)
		}
		providertest.AssertRuntimeCode(t, err, contract.ErrInvalidInput.Code)
	}
	for _, credentials := range []string{"", "not json", `{"apiKey":"  "}`} {
		_, err := executor.Execute(context.Background(), contract.ExecuteRequest{
			ActionID: "jazzhr.list_jobs", Credentials: credentials,
		})
		providertest.RequireRuntimeStatus(t, err, "connection_credential_invalid", http.StatusUnprocessableEntity)
	}
	_, err := executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID: "jazzhr.unknown", Credentials: jazzhrTestCredentials,
	})
	providertest.RequireRuntimeStatus(t, err, contract.ErrActionNotFound.Code, http.StatusNotFound)
}

func TestJazzhrUpstreamErrorRedactsSecret(t *testing.T) {
	t.Parallel()

	executor := newJazzhrTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusUnauthorized)
		_, _ = w.Write([]byte(`{"error":"invalid apikey secret-key"}`))
	})
	_, err := executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID: "jazzhr.list_jobs", Credentials: jazzhrTestCredentials,
	})
	if err == nil {
		t.Fatal("expected upstream error")
	}
	if strings.Contains(err.Error(), "secret-key") {
		t.Fatalf("secret leaked in error: %v", err)
	}
	providertest.AssertRuntimeCode(t, err, contract.ErrProviderRequest.Code)
}
