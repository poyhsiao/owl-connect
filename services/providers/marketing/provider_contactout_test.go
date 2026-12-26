package marketing

import (
	"context"
	"io"
	"net/http"
	"strings"
	"testing"

	"app/services/contract"
	"app/services/providers/providertest"
)

const contactoutTestCredentials = `{"apiKey":"contactout-secret"}`

func newContactoutTestExecutor(t *testing.T, handler http.HandlerFunc) *contactoutExecutor {
	t.Helper()

	server := providertest.NewProviderTestServer(t, handler)
	executor := NewContactoutExecutor()
	executor.client, executor.baseURL = server.Client(), server.URL

	return executor
}

func TestContactoutGetAndPostActions(t *testing.T) {
	t.Parallel()

	var methods []string
	executor := newContactoutTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		methods = append(methods, r.Method+" "+r.URL.Path)
		if r.Header.Get("token") != "contactout-secret" || r.Header.Get("authorization") != "basic" {
			t.Errorf("headers = %v", r.Header)
		}
		switch {
		case r.Method == http.MethodGet:
			if r.URL.Query().Get("email") == "a@example.com" && r.URL.Path == "/v1/email/verify" {
				// expected
			}
			_, _ = io.WriteString(w, `{"status_code":200,"records":[]}`)
		case r.Method == http.MethodPost:
			_, _ = io.WriteString(w, `{"status_code":200,"data":[]}`)
		}
	})

	for _, test := range []struct {
		action string
		input  map[string]any
	}{
		{"contactout.enrich_linkedin_profile", map[string]any{"linkedin_url": "https://linkedin.com/in/a"}},
		{"contactout.enrich_email_profile", map[string]any{"email": "a@example.com"}},
		{"contactout.enrich_person", map[string]any{"linkedin_url": "https://linkedin.com/in/a"}},
		{"contactout.get_linkedin_contact_info", map[string]any{"linkedin_url": "https://linkedin.com/in/a"}},
		{"contactout.enrich_companies_by_domain", map[string]any{"domain": "example.com"}},
		{"contactout.search_people", map[string]any{"filters": map[string]any{"company": []any{"Acme"}}, "page": float64(1)}},
		{"contactout.count_people", map[string]any{"filters": map[string]any{"company": []any{"Acme"}}}},
		{"contactout.find_decision_makers", map[string]any{"domain": "example.com"}},
		{"contactout.search_companies", map[string]any{"filters": map[string]any{"name": []any{"Acme"}}}},
		{"contactout.get_linkedin_profile_by_email", map[string]any{"email": "a@example.com"}},
		{"contactout.check_personal_email_available", map[string]any{"linkedin_url": "https://linkedin.com/in/a"}},
		{"contactout.check_work_email_available", map[string]any{"linkedin_url": "https://linkedin.com/in/a"}},
		{"contactout.check_phone_available", map[string]any{"linkedin_url": "https://linkedin.com/in/a"}},
		{"contactout.verify_email", map[string]any{"email": "a@example.com"}},
		{"contactout.get_usage_stats", nil},
	} {
		if _, err := executor.Execute(context.Background(), contract.ExecuteRequest{
			ActionID: test.action, Input: test.input, Credentials: contactoutTestCredentials,
		}); err != nil {
			t.Fatalf("%s: %v", test.action, err)
		}
	}
	if len(methods) != 15 || methods[2] != "POST /v1/people/enrich" || methods[14] != "GET /v1/stats" {
		t.Fatalf("methods = %v", methods)
	}
}

func TestContactoutValidationCredentialsAndErrors(t *testing.T) {
	t.Parallel()

	executor := newContactoutTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusUnauthorized)
		_, _ = io.WriteString(w, `{"error":"contactout-secret rejected"}`)
	})

	for _, test := range []struct {
		action      string
		input       map[string]any
		credentials string
		code        string
		status      int
	}{
		{"contactout.enrich_person", map[string]any{}, contactoutTestCredentials, "invalid_input", http.StatusUnprocessableEntity},
		{"contactout.count_people", map[string]any{"filters": map[string]any{}}, contactoutTestCredentials, "invalid_input", http.StatusUnprocessableEntity},
		{"contactout.find_decision_makers", map[string]any{}, contactoutTestCredentials, "invalid_input", http.StatusUnprocessableEntity},
		{"contactout.verify_email", nil, "", "connection_credential_invalid", http.StatusUnprocessableEntity},
	} {
		_, err := executor.Execute(context.Background(), contract.ExecuteRequest{
			ActionID: test.action, Input: test.input, Credentials: test.credentials,
		})
		providertest.RequireRuntimeStatus(t, err, test.code, test.status)
	}

	_, err := executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID: "contactout.verify_email", Input: map[string]any{"email": "a@example.com"}, Credentials: contactoutTestCredentials,
	})
	providertest.RequireRuntimeStatus(t, err, "invalid_input", http.StatusUnprocessableEntity)
	if got := err.Error(); strings.Contains(got, "contactout-secret") || !strings.Contains(got, "[REDACTED]") {
		t.Fatalf("message = %q", got)
	}
}
