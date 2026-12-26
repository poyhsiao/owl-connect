package marketing

import (
	"context"
	"net/http"
	"strings"
	"testing"

	"app/services/contract"
	"app/services/providers/providertest"
)

func getprospectTestExecutor(t *testing.T, handler http.HandlerFunc) *getprospectExecutor {
	t.Helper()
	server := providertest.NewProviderTestServer(t, handler)
	executor := NewGetprospectExecutor()
	executor.baseURL = server.URL
	return executor
}

func TestGetprospectActions(t *testing.T) {
	t.Parallel()
	credentials := `{"apiKey":"gp-secret"}`

	t.Run("find email", func(t *testing.T) {
		t.Parallel()
		var gotPath, gotQuery, gotKey string
		executor := getprospectTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
			gotPath, gotQuery, gotKey = r.URL.Path, r.URL.RawQuery, r.Header.Get("apiKey")
			_, _ = w.Write([]byte(`{"email":"alice@example.com","status":"valid","domain":"example.com","full_name":"Alice"}`))
		})
		out, err := executor.Execute(context.Background(), contract.ExecuteRequest{
			ActionID: "getprospect.find_email", Credentials: credentials,
			Input: map[string]any{"full_name": "Alice", "domain": "example.com"},
		})
		if err != nil {
			t.Fatalf("find_email: %v", err)
		}
		if gotPath != "/v2/email-finder" || gotKey != "gp-secret" || !strings.Contains(gotQuery, "full_name=Alice") {
			t.Fatalf("upstream = %s ?%s key=%q", gotPath, gotQuery, gotKey)
		}
		result := out.(map[string]any)
		if result["email"] != "alice@example.com" || result["status"] != "valid" || result["full_name"] != "Alice" || result["first_name"] != nil {
			t.Fatalf("result = %#v", result)
		}
	})

	t.Run("verify and lookup email", func(t *testing.T) {
		t.Parallel()
		seen := map[string]bool{}
		executor := getprospectTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
			seen[r.URL.Path] = true
			_, _ = w.Write([]byte(`{"email":"alice@example.com","status":"valid","account":"alice","domain":"example.com","domain_status":"valid","smtp_provider":"Google","free_email":false}`))
		})
		out, err := executor.Execute(context.Background(), contract.ExecuteRequest{
			ActionID: "getprospect.verify_email", Credentials: credentials,
			Input: map[string]any{"email": "alice@example.com"},
		})
		if err != nil {
			t.Fatalf("verify_email: %v", err)
		}
		if !seen["/v2/email-verifier"] || out.(map[string]any)["smtp_provider"] != "Google" {
			t.Fatalf("verify = %#v seen=%v", out, seen)
		}
		_, err = executor.Execute(context.Background(), contract.ExecuteRequest{
			ActionID: "getprospect.lookup_email", Credentials: credentials,
			Input: map[string]any{"email": "alice@example.com"},
		})
		if err != nil {
			t.Fatalf("lookup_email: %v", err)
		}
		if !seen["/public/v1/email/lookup"] {
			t.Fatalf("lookup did not call expected path: %v", seen)
		}
	})

	t.Run("search leads and companies", func(t *testing.T) {
		t.Parallel()
		var gotPath, gotBody string
		executor := getprospectTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
			gotPath = r.URL.Path
			buf := make([]byte, r.ContentLength)
			_, _ = r.Body.Read(buf)
			gotBody = string(buf)
			_, _ = w.Write([]byte(`{"data":[{"getProspectId":"1","lastUpdatedAt":"2026-01-01"}],"meta":{"totalPages":1,"totalItems":1,"savedItems":1,"pageSize":10,"page":1,"sort":{"column":"id","order":"asc"}}}`))
		})
		_, err := executor.Execute(context.Background(), contract.ExecuteRequest{
			ActionID: "getprospect.search_leads", Credentials: credentials,
			Input: map[string]any{"filters": map[string]any{"firstName": "Alice"}, "page": float64(1)},
		})
		if err != nil {
			t.Fatalf("search_leads: %v", err)
		}
		if gotPath != "/public/v1/insights/contacts" || !strings.Contains(gotBody, `"firstName":"Alice"`) {
			t.Fatalf("upstream = %s %s", gotPath, gotBody)
		}
		_, err = executor.Execute(context.Background(), contract.ExecuteRequest{
			ActionID: "getprospect.search_companies", Credentials: credentials,
			Input: map[string]any{"filters": map[string]any{"name": "Acme"}},
		})
		if err != nil {
			t.Fatalf("search_companies: %v", err)
		}
		if gotPath != "/public/v1/insights/companies" {
			t.Fatalf("path = %s", gotPath)
		}
	})
}

func TestGetprospectErrors(t *testing.T) {
	t.Parallel()
	credentials := `{"apiKey":"gp-secret"}`

	t.Run("input validation", func(t *testing.T) {
		t.Parallel()
		executor := NewGetprospectExecutor()
		for _, tc := range []struct {
			action string
			input  map[string]any
		}{
			{"getprospect.find_email", map[string]any{"full_name": "Alice"}},
			{"getprospect.find_email", map[string]any{"domain": "example.com"}},
			{"getprospect.search_leads", map[string]any{}},
			{"getprospect.search_companies", map[string]any{"filters": map[string]any{}}},
			{"getprospect.unknown", map[string]any{}},
		} {
			_, err := executor.Execute(context.Background(), contract.ExecuteRequest{ActionID: tc.action, Credentials: credentials, Input: tc.input})
			if tc.action == "getprospect.unknown" {
				providertest.AssertRuntimeCode(t, err, "action_not_found")
			} else {
				providertest.AssertRuntimeCode(t, err, "invalid_input")
			}
		}
	})

	t.Run("credential errors", func(t *testing.T) {
		t.Parallel()
		executor := NewGetprospectExecutor()
		for _, cred := range []string{"", "not-json", `{"apiKey":""}`} {
			_, err := executor.Execute(context.Background(), contract.ExecuteRequest{
				ActionID: "getprospect.verify_email", Credentials: cred, Input: map[string]any{"email": "a@b.com"},
			})
			providertest.AssertRuntimeCode(t, err, "connection_credential_invalid")
		}
	})

	t.Run("upstream errors and secret redaction", func(t *testing.T) {
		t.Parallel()
		executor := getprospectTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
			w.WriteHeader(http.StatusTooManyRequests)
			_, _ = w.Write([]byte(`{"message":"slow down gp-secret"}`))
		})
		_, err := executor.Execute(context.Background(), contract.ExecuteRequest{
			ActionID: "getprospect.verify_email", Credentials: credentials, Input: map[string]any{"email": "a@b.com"},
		})
		if err == nil || strings.Contains(err.Error(), "gp-secret") {
			t.Fatalf("expected redacted error, got %v", err)
		}
		providertest.AssertRuntimeCode(t, err, "rate_limited")

		upstream := getprospectTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
			w.WriteHeader(http.StatusUnauthorized)
			_, _ = w.Write([]byte(`{"message":"bad key"}`))
		})
		_, err = upstream.Execute(context.Background(), contract.ExecuteRequest{
			ActionID: "getprospect.verify_email", Credentials: credentials, Input: map[string]any{"email": "a@b.com"},
		})
		providertest.RequireRuntimeStatus(t, err, "provider_error", http.StatusBadGateway)
	})
}
