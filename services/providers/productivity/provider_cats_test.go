package productivity

import (
	"context"
	"io"
	"net/http"
	"testing"

	"app/services/contract"
	"app/services/providers/providertest"
)

func catsTestExecutor(t *testing.T, handler http.HandlerFunc) *catsExecutor {
	t.Helper()
	server := providertest.NewProviderTestServer(t, handler)
	executor := NewCatsExecutor()
	executor.client = server.Client()
	executor.baseURL = server.URL

	return executor
}

func catsExecute(executor *catsExecutor, action string, input map[string]any, credentials string) (any, error) {
	return executor.Execute(context.Background(), contract.ExecuteRequest{ActionID: action, Input: input, Credentials: credentials})
}

func TestCatsExecutorListCandidates(t *testing.T) {
	t.Parallel()
	executor := catsTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/candidates" || r.URL.Query().Get("page") != "2" || r.URL.Query().Get("per_page") != "10" {
			t.Errorf("request = %s", r.URL)
		}
		if r.Header.Get("Authorization") != "Token secret" {
			t.Errorf("authorization = %q", r.Header.Get("Authorization"))
		}
		w.Header().Set("x-pagination-total-pages", "4")
		_, _ = io.WriteString(w, `{"_embedded":{"candidates":[{"id":1,"name":"Ada"}]},"total":31}`)
	})

	out, err := catsExecute(executor, "cats.list_candidates", map[string]any{"page": 2, "perPage": 10}, `{"apiKey":"secret"}`)
	if err != nil {
		t.Fatalf("execute: %v", err)
	}
	result, _ := out.(map[string]any)
	candidates, _ := result["candidates"].([]any)
	if len(candidates) != 1 {
		t.Fatalf("candidates = %#v", result["candidates"])
	}
	pagination, _ := result["pagination"].(map[string]any)
	if pagination["total"] != 31 || pagination["totalPages"] != 4 {
		t.Fatalf("pagination = %#v", pagination)
	}
}

func TestCatsExecutorGetJob(t *testing.T) {
	t.Parallel()
	executor := catsTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/jobs/9" {
			t.Errorf("path = %s", r.URL.Path)
		}
		_, _ = io.WriteString(w, `{"id":9,"title":"Engineer"}`)
	})

	out, err := catsExecute(executor, "cats.get_job", map[string]any{"jobId": 9}, `{"apiKey":"secret"}`)
	if err != nil {
		t.Fatalf("execute: %v", err)
	}
	result, _ := out.(map[string]any)
	job, _ := result["job"].(map[string]any)
	if job["title"] != "Engineer" {
		t.Fatalf("job = %#v", job)
	}
}

func TestCatsExecutorInvalidInput(t *testing.T) {
	t.Parallel()
	executor := catsTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		t.Errorf("unexpected upstream call")
	})

	for _, test := range []struct {
		action string
		input  map[string]any
	}{
		{"cats.get_candidate", map[string]any{}},
		{"cats.get_candidate", map[string]any{"candidateId": 0}},
		{"cats.search_jobs", map[string]any{}},
		{"cats.list_companies", map[string]any{"page": 0}},
		{"cats.list_companies", map[string]any{"perPage": 101}},
	} {
		_, err := catsExecute(executor, test.action, test.input, `{"apiKey":"secret"}`)
		providertest.AssertRuntimeCode(t, err, "invalid_input")
	}

	_, err := catsExecute(executor, "cats.unknown", nil, `{"apiKey":"secret"}`)
	providertest.AssertRuntimeCode(t, err, "action_not_found")
}

func TestCatsExecutorUpstreamError(t *testing.T) {
	t.Parallel()
	executor := catsTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusInternalServerError)
		_, _ = io.WriteString(w, `{"message":"boom"}`)
	})

	_, err := catsExecute(executor, "cats.get_site", nil, `{"apiKey":"secret"}`)
	providertest.AssertRuntimeCode(t, err, "provider_error")
}

func TestCatsExecutorCredentialError(t *testing.T) {
	t.Parallel()
	executor := catsTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		t.Errorf("unexpected upstream call")
	})

	for _, credentials := range []string{"", `{}`, `{"apiKey":" "}`, `not-json`} {
		_, err := catsExecute(executor, "cats.get_site", nil, credentials)
		providertest.AssertRuntimeCode(t, err, "connection_credential_invalid")
	}
}
