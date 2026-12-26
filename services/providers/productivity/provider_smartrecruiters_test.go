package productivity

import (
	"context"
	"net/http"
	"strings"
	"testing"

	"app/services/contract"
	"app/services/providers/providertest"
)

const smartrecruitersTestCredentials = `{"apiKey":"smartrecruiters-secret"}`

func newSmartrecruitersTestExecutor(t *testing.T, handler http.HandlerFunc) *smartrecruitersExecutor {
	t.Helper()
	server := providertest.NewProviderTestServer(t, handler)
	executor := NewSmartrecruitersExecutor()
	executor.client, executor.baseURL = server.Client(), server.URL
	return executor
}

func TestSmartrecruitersActions(t *testing.T) {
	t.Parallel()

	cases := []struct {
		action   string
		input    map[string]any
		wantPath string
		wantKey  string
		response string
	}{
		{action: "smartrecruiters.list_jobs", input: map[string]any{"city": []any{"Taipei"}}, wantPath: "/jobs", wantKey: "jobs",
			response: `{"content":[{"id":"j1"}],"limit":10,"nextPageId":"p2"}`},
		{action: "smartrecruiters.get_job", input: map[string]any{"jobId": "j1"}, wantPath: "/jobs/j1", wantKey: "job", response: `{"id":"j1"}`},
		{action: "smartrecruiters.search_candidates", input: map[string]any{"q": "go"}, wantPath: "/candidates", wantKey: "candidates",
			response: `{"content":[{"id":"c1"}],"limit":10}`},
		{action: "smartrecruiters.get_candidate", input: map[string]any{"candidateId": "c1"}, wantPath: "/candidates/c1", wantKey: "candidate", response: `{"id":"c1"}`},
	}

	for _, tc := range cases {
		t.Run(tc.action, func(t *testing.T) {
			t.Parallel()
			executor := newSmartrecruitersTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
				if r.URL.Path != tc.wantPath {
					t.Errorf("path = %s, want %s", r.URL.Path, tc.wantPath)
				}
				if got := r.Header.Get("X-SmartToken"); got != "smartrecruiters-secret" {
					t.Errorf("X-SmartToken = %q", got)
				}
				_, _ = w.Write([]byte(tc.response))
			})
			out, err := executor.Execute(context.Background(), contract.ExecuteRequest{
				ActionID: tc.action, Credentials: smartrecruitersTestCredentials, Input: tc.input,
			})
			if err != nil {
				t.Fatalf("Execute: %v", err)
			}
			result, ok := out.(map[string]any)
			if !ok {
				t.Fatalf("output = %T, want object", out)
			}
			if _, ok := result[tc.wantKey]; !ok {
				t.Fatalf("missing %q in %#v", tc.wantKey, result)
			}
		})
	}
}

func TestSmartrecruitersValidationAndErrors(t *testing.T) {
	t.Parallel()

	executor := newSmartrecruitersTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusBadRequest)
		_, _ = w.Write([]byte(`{"message":"invalid smartrecruiters-secret"}`))
	})

	_, err := executor.Execute(context.Background(), contract.ExecuteRequest{ActionID: "smartrecruiters.list_jobs", Credentials: `bad`})
	providertest.AssertRuntimeCode(t, err, contract.ErrCredentialInvalid.Code)

	_, err = executor.Execute(context.Background(), contract.ExecuteRequest{ActionID: "smartrecruiters.get_job", Credentials: smartrecruitersTestCredentials})
	providertest.AssertRuntimeCode(t, err, contract.ErrInvalidInput.Code)

	_, err = executor.Execute(context.Background(), contract.ExecuteRequest{ActionID: "smartrecruiters.unknown", Credentials: smartrecruitersTestCredentials})
	providertest.AssertRuntimeCode(t, err, contract.ErrActionNotFound.Code)

	_, err = executor.Execute(context.Background(), contract.ExecuteRequest{ActionID: "smartrecruiters.list_jobs", Credentials: smartrecruitersTestCredentials})
	providertest.RequireRuntimeStatus(t, err, "provider_error", http.StatusBadRequest)
	if strings.Contains(err.Error(), "smartrecruiters-secret") || !strings.Contains(err.Error(), "[REDACTED]") {
		t.Fatalf("secret leaked: %v", err)
	}

	limited := newSmartrecruitersTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusTooManyRequests)
		_, _ = w.Write([]byte(`{"message":"slow down"}`))
	})
	_, err = limited.Execute(context.Background(), contract.ExecuteRequest{ActionID: "smartrecruiters.list_jobs", Credentials: smartrecruitersTestCredentials})
	providertest.RequireRuntimeStatus(t, err, "rate_limited", http.StatusTooManyRequests)
}
