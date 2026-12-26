package productivity

import (
	"context"
	"errors"
	"io"
	"net/http"
	"strings"
	"testing"

	"app/services/contract"
	"app/services/providers/providertest"
)

const hackerrankWorkTestCredentials = `{"apiKey":"hrw_secret"}`

func newHackerrankWorkTestExecutor(t *testing.T, handler http.HandlerFunc) *hackerrankWorkExecutor {
	t.Helper()

	server := providertest.NewProviderTestServer(t, handler)
	executor := NewHackerrankWorkExecutor()
	executor.client, executor.baseURL = server.Client(), server.URL

	return executor
}

func TestHackerrankWorkActions(t *testing.T) {
	t.Parallel()

	var seen []string
	executor := newHackerrankWorkTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		seen = append(seen, r.Method+" "+r.URL.RequestURI())
		if r.Header.Get("Authorization") != "Bearer hrw_secret" {
			t.Errorf("authorization = %q", r.Header.Get("Authorization"))
		}
		_, _ = io.WriteString(w, `{"data":[{"id":"test_1"}],"total":1,"page_total":1,"offset":0}`)
	})

	out, err := executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID: "hackerrank_work.list_tests", Credentials: hackerrankWorkTestCredentials,
		Input: map[string]any{"limit": 10},
	})
	if err != nil {
		t.Fatalf("list_tests: %v", err)
	}
	record := out.(map[string]any)
	if len(record["tests"].([]any)) != 1 || record["pagination"].(map[string]any)["total"] != "1" {
		t.Fatalf("list_tests output = %#v", record)
	}
	_, err = executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID: "hackerrank_work.search_test_candidates", Credentials: hackerrankWorkTestCredentials,
		Input: map[string]any{"test_id": "t 1", "search": "Ada"},
	})
	if err != nil {
		t.Fatalf("search_test_candidates: %v", err)
	}
	_, err = executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID: "hackerrank_work.get_test_candidate", Credentials: hackerrankWorkTestCredentials,
		Input: map[string]any{"test_id": "t 1", "candidate_id": "c 1", "additional_fields": []any{"score", "status"}},
	})
	if err != nil {
		t.Fatalf("get_test_candidate: %v", err)
	}
	if len(seen) != 3 || !strings.Contains(seen[0], "limit=10") ||
		!strings.Contains(seen[1], "search=Ada") ||
		!strings.Contains(seen[2], "additional_fields=score%2Cstatus") {
		t.Fatalf("seen = %#v", seen)
	}
}

func TestHackerrankWorkValidationAndErrors(t *testing.T) {
	t.Parallel()

	executor := newHackerrankWorkTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusUnauthorized)
		_, _ = io.WriteString(w, `{"message":"bad key hrw_secret"}`)
	})

	_, err := executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID: "hackerrank_work.search_test_candidates", Credentials: hackerrankWorkTestCredentials,
	})
	providertest.AssertRuntimeCode(t, err, contract.ErrInvalidInput.Code)

	for _, credentials := range []string{"", "not-json", `{"apiKey":""}`} {
		_, err = executor.Execute(context.Background(), contract.ExecuteRequest{
			ActionID: "hackerrank_work.list_tests", Credentials: credentials,
		})
		providertest.RequireRuntimeStatus(t, err, contract.ErrCredentialInvalid.Code, http.StatusUnprocessableEntity)
	}
	_, err = executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID: "hackerrank_work.list_tests", Credentials: hackerrankWorkTestCredentials,
	})
	providertest.RequireRuntimeStatus(t, err, "provider_error", http.StatusBadGateway)
	var runtimeError *contract.RuntimeError
	if !errors.As(err, &runtimeError) || strings.Contains(runtimeError.Message, "hrw_secret") ||
		!strings.Contains(runtimeError.Message, "[REDACTED]") {
		t.Fatalf("error leaked secret: %v", err)
	}
	_, err = executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID: "hackerrank_work.unknown", Credentials: hackerrankWorkTestCredentials,
	})
	providertest.AssertRuntimeCode(t, err, contract.ErrActionNotFound.Code)
}
