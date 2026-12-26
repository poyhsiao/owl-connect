package knowledge

import (
	"context"
	"net/http"
	"strings"
	"testing"

	"app/services/contract"
	"app/services/providers/providertest"
)

func genderAPITestExecutor(t *testing.T, handler http.HandlerFunc) *genderAPIExecutor {
	t.Helper()
	server := providertest.NewProviderTestServer(t, handler)
	executor := NewGenderAPIExecutor()
	executor.baseURL = server.URL
	return executor
}

func TestGenderAPIActions(t *testing.T) {
	t.Parallel()
	credentials := `{"apiKey":"gender-secret"}`

	t.Run("query gender by first name", func(t *testing.T) {
		t.Parallel()
		var gotMethod, gotPath, gotAuth, gotBody string
		executor := genderAPITestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
			gotMethod, gotPath, gotAuth = r.Method, r.URL.Path, r.Header.Get("Authorization")
			buf := make([]byte, r.ContentLength)
			_, _ = r.Body.Read(buf)
			gotBody = string(buf)
			_, _ = w.Write([]byte(`{"gender":"female","accuracy":0.99,"name":"Alice","country_code":"US"}`))
		})
		out, err := executor.Execute(context.Background(), contract.ExecuteRequest{
			ActionID: "gender_api.query_gender_by_first_name", Credentials: credentials,
			Input: map[string]any{"first_name": "Alice", "country": "US"},
		})
		if err != nil {
			t.Fatalf("query_gender_by_first_name: %v", err)
		}
		if gotMethod != http.MethodPost || gotPath != "/v2/gender/by-first-name" || gotAuth != "Bearer gender-secret" {
			t.Fatalf("upstream = %s %s auth=%q", gotMethod, gotPath, gotAuth)
		}
		if !strings.Contains(gotBody, `"first_name":"Alice"`) || !strings.Contains(gotBody, `"country":"US"`) {
			t.Fatalf("body = %s", gotBody)
		}
		if out.(map[string]any)["gender"] != "female" {
			t.Fatalf("output = %#v", out)
		}
	})

	t.Run("other query actions", func(t *testing.T) {
		t.Parallel()
		paths := map[string]string{
			"gender_api.query_gender_by_full_name":     "/v2/gender/by-full-name",
			"gender_api.query_gender_by_email_address": "/v2/gender/by-email-address",
			"gender_api.get_country_of_origin":         "/v2/country-of-origin",
			"gender_api.get_statistics":                "/v2/statistic",
		}
		inputs := map[string]map[string]any{
			"gender_api.query_gender_by_full_name":     {"full_name": "Alice Smith"},
			"gender_api.query_gender_by_email_address": {"email": "alice@example.com"},
			"gender_api.get_country_of_origin":         {"first_name": "Alice"},
			"gender_api.get_statistics":                {},
		}
		for action, wantPath := range paths {
			var gotPath, gotMethod string
			executor := genderAPITestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
				gotPath, gotMethod = r.URL.Path, r.Method
				_, _ = w.Write([]byte(`{"ok":true}`))
			})
			out, err := executor.Execute(context.Background(), contract.ExecuteRequest{
				ActionID: action, Credentials: credentials, Input: inputs[action],
			})
			if err != nil {
				t.Fatalf("%s: %v", action, err)
			}
			if gotPath != wantPath || (action == "gender_api.get_statistics" && gotMethod != http.MethodGet) {
				t.Fatalf("%s: upstream = %s %s", action, gotMethod, gotPath)
			}
			if out.(map[string]any)["ok"] != true {
				t.Fatalf("%s: output = %#v", action, out)
			}
		}
	})
}

func TestGenderAPIErrors(t *testing.T) {
	t.Parallel()
	credentials := `{"apiKey":"gender-secret"}`

	t.Run("input validation", func(t *testing.T) {
		t.Parallel()
		executor := NewGenderAPIExecutor()
		for _, tc := range []struct {
			action string
			input  map[string]any
		}{
			{"gender_api.query_gender_by_first_name", map[string]any{}},
			{"gender_api.query_gender_by_full_name", map[string]any{}},
			{"gender_api.query_gender_by_email_address", map[string]any{}},
			{"gender_api.get_country_of_origin", map[string]any{}},
			{"gender_api.unknown", map[string]any{}},
		} {
			_, err := executor.Execute(context.Background(), contract.ExecuteRequest{ActionID: tc.action, Credentials: credentials, Input: tc.input})
			if tc.action == "gender_api.unknown" {
				providertest.AssertRuntimeCode(t, err, "action_not_found")
			} else {
				providertest.AssertRuntimeCode(t, err, "invalid_input")
			}
		}
	})

	t.Run("credential errors", func(t *testing.T) {
		t.Parallel()
		executor := NewGenderAPIExecutor()
		for _, cred := range []string{"", "not-json", `{"apiKey":""}`} {
			_, err := executor.Execute(context.Background(), contract.ExecuteRequest{
				ActionID: "gender_api.get_statistics", Credentials: cred, Input: map[string]any{},
			})
			providertest.AssertRuntimeCode(t, err, "connection_credential_invalid")
		}
	})

	t.Run("upstream errors and secret redaction", func(t *testing.T) {
		t.Parallel()
		executor := genderAPITestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
			w.WriteHeader(http.StatusPaymentRequired)
			_, _ = w.Write([]byte(`{"title":"limit reached","detail":"quota exceeded gender-secret"}`))
		})
		_, err := executor.Execute(context.Background(), contract.ExecuteRequest{
			ActionID: "gender_api.get_statistics", Credentials: credentials, Input: map[string]any{},
		})
		if err == nil || strings.Contains(err.Error(), "gender-secret") {
			t.Fatalf("expected redacted error, got %v", err)
		}
		providertest.AssertRuntimeCode(t, err, "rate_limited")

		upstream := genderAPITestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
			w.WriteHeader(http.StatusUnauthorized)
			_, _ = w.Write([]byte(`{"title":"invalid-auth-token","detail":"bad key"}`))
		})
		_, err = upstream.Execute(context.Background(), contract.ExecuteRequest{
			ActionID: "gender_api.get_statistics", Credentials: credentials, Input: map[string]any{},
		})
		providertest.RequireRuntimeStatus(t, err, "provider_error", http.StatusBadGateway)
	})
}
