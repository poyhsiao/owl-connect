package devtools

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"strings"
	"testing"

	"app/services/contract"
	"app/services/providers/providertest"
)

const litescrapeTestCredentials = `{"apiKey":"lscr-secret"}`

func newLitescrapeTestExecutor(t *testing.T, handler http.HandlerFunc) *litescrapeExecutor {
	t.Helper()

	server := providertest.NewProviderTestServer(t, handler)
	executor := NewLitescrapeExecutor()
	executor.client, executor.baseURL = server.Client(), server.URL
	return executor
}

func TestLitescrapeAllActionsResolve(t *testing.T) {
	t.Parallel()

	count := 0
	for actionID := range litescrapeActionSpecs {
		if _, _, ok := litescrapeResolveSpec(strings.TrimPrefix(actionID, "litescrape.")); !ok {
			t.Errorf("action %q does not resolve", actionID)
		}
		count++
	}
	for name, tool := range litescrapeToolSpecs {
		if _, _, ok := litescrapeResolveSpec(name); !ok || tool.path == "" {
			t.Errorf("tool %q does not resolve", name)
		}
		if _, _, ok := litescrapeResolveSpec("submit_" + name); !ok {
			t.Errorf("async tool %q does not resolve", name)
		}
		count += 2
	}
	if count != 290 {
		t.Fatalf("resolved %d actions, want 290", count)
	}
}

func TestLitescrapeActions(t *testing.T) {
	t.Parallel()

	executor := newLitescrapeTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/api/feedback/tok1" && r.Header.Get("authorization") != "Bearer lscr-secret" {
			t.Errorf("authorization=%q", r.Header.Get("authorization"))
		}
		switch {
		case r.URL.Path == "/api/keys/status":
			_, _ = io.WriteString(w, `{"status":"active","calls_remaining":100}`)
		case r.URL.Path == "/api/google/search":
			var body map[string]any
			_ = json.NewDecoder(r.Body).Decode(&body)
			if body["q"] != "cat" || r.URL.Query().Get("timeout") != "30" {
				t.Errorf("body=%#v query=%v", body, r.URL.Query())
			}
			_, _ = io.WriteString(w, `{"organic_results":[{"title":"Cat"}]}`)
		case r.URL.Path == "/api/google/search/async":
			var body map[string]any
			_ = json.NewDecoder(r.Body).Decode(&body)
			if body["q"] != "cat" || r.Header.Get("Idempotency-Key") == "" {
				t.Errorf("body=%#v headers=%v", body, r.Header)
			}
			_, _ = io.WriteString(w, `{"job_id":"job123","state":"queued"}`)
		case r.URL.Path == "/api/batch/jobs/job123":
			_, _ = io.WriteString(w, `{"job_id":"job123","state":"succeeded","status_code":200}`)
		case r.URL.Path == "/api/billing/auto-top-up" && r.Method == http.MethodPatch:
			var body map[string]any
			_ = json.NewDecoder(r.Body).Decode(&body)
			if body["enabled"] != false {
				t.Errorf("body=%#v", body)
			}
			_, _ = io.WriteString(w, `{"enabled":false}`)
		case r.URL.Path == "/api/feedback/tok1":
			if r.Header.Get("authorization") != "" {
				t.Errorf("feedback must not include auth header")
			}
			_, _ = io.WriteString(w, `{"ok":true}`)
		default:
			t.Errorf("unexpected %s %s", r.Method, r.URL.Path)
		}
	})

	for _, action := range []string{
		"litescrape.get_key_status", "litescrape.google_search",
		"litescrape.submit_google_search", "litescrape.get_job",
		"litescrape.disable_auto_top_up", "litescrape.submit_feedback",
	} {
		input := map[string]any{}
		switch action {
		case "litescrape.google_search":
			input["q"] = "cat"
			input["timeout"] = float64(30)
		case "litescrape.submit_google_search":
			input["body"] = map[string]any{"q": "cat"}
			input["idempotencyKey"] = "0123456789abcdef"
		case "litescrape.get_job":
			input["job_id"] = "job123"
		case "litescrape.submit_feedback":
			input["token"] = "tok1"
			input["rating"] = float64(5)
		}
		if _, err := executor.Execute(context.Background(), contract.ExecuteRequest{
			ActionID: action, Input: input, Credentials: litescrapeTestCredentials,
		}); err != nil {
			t.Errorf("%s: %v", action, err)
		}
	}
}

func TestLitescrapeInputCredentialAndUpstreamErrors(t *testing.T) {
	t.Parallel()

	executor := newLitescrapeTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusInternalServerError)
		_, _ = io.WriteString(w, `{"error_code":"internal","message":"lscr-secret leaked"}`)
	})

	for _, req := range []contract.ExecuteRequest{
		{ActionID: "litescrape.google_search", Credentials: litescrapeTestCredentials},
		{ActionID: "litescrape.google_search", Input: map[string]any{"q": "cat", "page_token": "p1"}, Credentials: litescrapeTestCredentials},
		{ActionID: "litescrape.get_job", Input: map[string]any{"job_id": ".."}, Credentials: litescrapeTestCredentials},
		{ActionID: "litescrape.submit_google_search", Input: map[string]any{"q": "cat"}, Credentials: litescrapeTestCredentials},
	} {
		_, err := executor.Execute(context.Background(), req)
		providertest.RequireRuntimeStatus(t, err, "invalid_input", http.StatusUnprocessableEntity)
	}
	_, err := executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID: "litescrape.get_key_status", Credentials: `{}`,
	})
	providertest.RequireRuntimeStatus(t, err, "connection_credential_invalid", http.StatusUnprocessableEntity)

	_, err = executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID: "litescrape.get_key_status", Credentials: litescrapeTestCredentials,
	})
	providertest.RequireRuntimeStatus(t, err, "provider_error", http.StatusBadGateway)
	if strings.Contains(err.Error(), "lscr-secret") || !strings.Contains(err.Error(), "[REDACTED]") {
		t.Fatalf("error not redacted: %v", err)
	}

	_, err = executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID: "litescrape.unknown", Credentials: litescrapeTestCredentials,
	})
	providertest.RequireRuntimeStatus(t, err, "action_not_found", http.StatusNotFound)
}
