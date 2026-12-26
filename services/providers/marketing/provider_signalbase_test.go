package marketing

import (
	"context"
	"net/http"
	"strings"
	"testing"

	"app/services/contract"
	"app/services/providers/providertest"
)

const signalbaseTestCredentials = `{"apiKey":"signalbase-secret"}`

func newSignalbaseTestExecutor(t *testing.T, handler http.HandlerFunc) *signalbaseExecutor {
	t.Helper()
	server := providertest.NewProviderTestServer(t, handler)
	executor := NewSignalbaseExecutor()
	executor.client, executor.baseURL = server.Client(), server.URL
	return executor
}

func TestSignalbaseActions(t *testing.T) {
	t.Parallel()
	var gotPath, gotAuth, gotQuery string
	executor := newSignalbaseTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		gotPath, gotAuth, gotQuery = r.URL.Path, r.Header.Get("Authorization"), r.URL.RawQuery
		_, _ = w.Write([]byte(`{"data":[],"meta":{"creditsRemaining":50}}`))
	})
	for action, path := range map[string]string{
		"signalbase.list_companies":           "/companies",
		"signalbase.list_funding_signals":     "/signals/funding",
		"signalbase.list_acquisition_signals": "/signals/acquisitions",
		"signalbase.list_hiring_signals":      "/signals/hiring",
		"signalbase.list_job_change_signals":  "/signals/job-changes",
		"signalbase.list_investors":           "/signals/investors",
	} {
		out, err := executor.Execute(context.Background(), contract.ExecuteRequest{
			ActionID: action, Input: map[string]any{"limit": float64(5), "countries": "US", "ignored": []any{"x"}},
			Credentials: signalbaseTestCredentials,
		})
		if err != nil {
			t.Fatalf("%s: %v", action, err)
		}
		if gotPath != path || gotAuth != "Bearer signalbase-secret" || !strings.Contains(gotQuery, "limit=5") || !strings.Contains(gotQuery, "countries=US") || strings.Contains(gotQuery, "ignored") {
			t.Fatalf("%s path=%s auth=%s query=%s", action, gotPath, gotAuth, gotQuery)
		}
		if out.(map[string]any)["data"] == nil {
			t.Fatalf("out=%#v", out)
		}
	}
}

func TestSignalbaseValidationAndErrors(t *testing.T) {
	t.Parallel()
	executor := newSignalbaseTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusTooManyRequests)
		_, _ = w.Write([]byte(`{"error":"rate limit hit for signalbase-secret"}`))
	})
	_, err := executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID: "signalbase.list_companies", Credentials: signalbaseTestCredentials,
	})
	providertest.RequireRuntimeStatus(t, err, "rate_limited", http.StatusTooManyRequests)
	if strings.Contains(err.Error(), "signalbase-secret") || !strings.Contains(err.Error(), "[REDACTED]") {
		t.Fatalf("secret leaked: %v", err)
	}
	for _, credentials := range []string{"", "not-json", `{"apiKey":" "}`} {
		_, err = executor.Execute(context.Background(), contract.ExecuteRequest{
			ActionID: "signalbase.list_companies", Credentials: credentials,
		})
		providertest.AssertRuntimeCode(t, err, "connection_credential_invalid")
	}
	_, err = executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID: "signalbase.unknown", Credentials: signalbaseTestCredentials,
	})
	providertest.AssertRuntimeCode(t, err, "action_not_found")
}
