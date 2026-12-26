package marketing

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

func TestLeadmagicExecutor(t *testing.T) {
	t.Parallel()

	type recorded struct {
		method, path, apiKey, body string
	}
	var last recorded
	server := providertest.NewProviderTestServer(t, func(w http.ResponseWriter, r *http.Request) {
		raw, _ := io.ReadAll(r.Body)
		last = recorded{r.Method, r.URL.Path, r.Header.Get("X-API-Key"), string(raw)}
		w.Header().Set("content-type", "application/json")
		_, _ = io.WriteString(w, `{"credits":42,"ok":true}`)
	})
	executor := NewLeadmagicExecutor()
	executor.client, executor.baseURL = server.Client(), server.URL
	credentials := `{"apiKey":"lm-secret"}`

	for _, tc := range []struct {
		action, method, path string
		input                map[string]any
		wantField            string
		wantValue            string
	}{
		{"leadmagic.get_credits", http.MethodGet, "/credits", nil, "", ""},
		{"leadmagic.validate_email", http.MethodPost, "/people/email-validation", map[string]any{"email": "a@example.com"}, "email", "a@example.com"},
		{"leadmagic.find_work_email", http.MethodPost, "/people/email-finder", map[string]any{"firstName": "Ada", "domain": "acme.com"}, "first_name", "Ada"},
		{"leadmagic.find_mobile", http.MethodPost, "/people/mobile-finder", map[string]any{"workEmail": "a@example.com"}, "work_email", "a@example.com"},
		{"leadmagic.enrich_profile", http.MethodPost, "/people/profile-search", map[string]any{"profileUrl": "https://linkedin.com/in/a"}, "profile_url", "https://linkedin.com/in/a"},
		{"leadmagic.enrich_company", http.MethodPost, "/companies/company-search", map[string]any{"companyDomain": "acme.com"}, "company_domain", "acme.com"},
	} {
		last = recorded{}
		if _, err := executor.Execute(context.Background(), contract.ExecuteRequest{
			ActionID: tc.action, Credentials: credentials, Input: tc.input,
		}); err != nil {
			t.Fatalf("%s: %v", tc.action, err)
		}
		if last.method != tc.method || last.path != tc.path || last.apiKey != "lm-secret" {
			t.Fatalf("%s request = %#v", tc.action, last)
		}
		if tc.wantField != "" {
			var body map[string]any
			_ = json.Unmarshal([]byte(last.body), &body)
			if body[tc.wantField] != tc.wantValue {
				t.Fatalf("%s body = %s, want %s=%s", tc.action, last.body, tc.wantField, tc.wantValue)
			}
		}
	}

	for _, tc := range []struct {
		action string
		input  map[string]any
	}{
		{"leadmagic.validate_email", map[string]any{}},
		{"leadmagic.find_mobile", map[string]any{}},
		{"leadmagic.enrich_profile", map[string]any{}},
		{"leadmagic.enrich_company", map[string]any{}},
		{"leadmagic.find_work_email", map[string]any{}},
	} {
		_, err := executor.Execute(context.Background(), contract.ExecuteRequest{
			ActionID: tc.action, Credentials: credentials, Input: tc.input,
		})
		providertest.AssertRuntimeCode(t, err, "invalid_input")
	}

	_, err := executor.Execute(context.Background(), contract.ExecuteRequest{ActionID: "leadmagic.get_credits"})
	providertest.AssertRuntimeCode(t, err, "connection_credential_invalid")

	_, err = executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID: "leadmagic.unknown", Credentials: credentials,
	})
	providertest.AssertRuntimeCode(t, err, "action_not_found")

	errorServer := providertest.NewProviderTestServer(t, func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusTooManyRequests)
		_, _ = io.WriteString(w, `{"message":"slow down lm-secret"}`)
	})
	executor.client, executor.baseURL = errorServer.Client(), errorServer.URL
	_, err = executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID: "leadmagic.get_credits", Credentials: credentials,
	})
	providertest.RequireRuntimeStatus(t, err, "rate_limited", http.StatusTooManyRequests)
	if strings.Contains(err.Error(), "lm-secret") {
		t.Fatalf("secret leaked: %v", err)
	}
}
