package security

import (
	"context"
	"net/http"
	"strings"
	"testing"

	"app/services/contract"
	"app/services/providers/providertest"
)

const neutrinoTestCredentials = `{"apiKey":"neutrino-secret","userId":"user-42"}`

func newNeutrinoTestExecutor(t *testing.T, handler http.HandlerFunc) *neutrinoExecutor {
	t.Helper()
	server := providertest.NewProviderTestServer(t, handler)
	executor := NewNeutrinoExecutor()
	executor.client, executor.baseURL = server.Client(), server.URL
	return executor
}

func TestNeutrinoActions(t *testing.T) {
	t.Parallel()

	cases := []struct {
		action string
		input  map[string]any
		path   string
		query  string
		output string
	}{
		{"neutrino.validate_email", map[string]any{"email": "a@b.com", "fix-typos": true}, "/email-validate", "email=a%40b.com&fix-typos=true", `{"valid":true}`},
		{"neutrino.validate_phone", map[string]any{"number": "+15551234", "country-code": "us", "ip": "1.1.1.1"}, "/phone-validate", "country-code=US&ip=1.1.1.1&number=%2B15551234", `{"valid":true}`},
		{"neutrino.get_ip_info", map[string]any{"ip": "1.1.1.1", "reverse-lookup": false}, "/ip-info", "ip=1.1.1.1&reverse-lookup=false", `{"country":"AU"}`},
		{"neutrino.lookup_domain", map[string]any{"host": "example.com", "live": true}, "/domain-lookup", "host=example.com&live=true", `{"host":"example.com"}`},
		{"neutrino.check_ip_blocklist", map[string]any{"ip": "1.1.1.1", "vpn-lookup": true}, "/ip-blocklist", "ip=1.1.1.1&vpn-lookup=true", `{"blocklist":false}`},
	}

	for _, tc := range cases {
		t.Run(tc.action, func(t *testing.T) {
			called := false
			executor := newNeutrinoTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
				called = true
				if r.Method != http.MethodGet || r.URL.Path != tc.path || r.URL.RawQuery != tc.query {
					t.Errorf("%s %s?%s, want GET %s?%s", r.Method, r.URL.Path, r.URL.RawQuery, tc.path, tc.query)
				}
				if r.Header.Get("API-Key") != "neutrino-secret" || r.Header.Get("User-ID") != "user-42" {
					t.Errorf("missing neutrino auth headers")
				}
				w.Header().Set("Content-Type", "application/json")
				_, _ = w.Write([]byte(tc.output))
			})
			out, err := executor.Execute(context.Background(), contract.ExecuteRequest{
				ActionID: tc.action, Input: tc.input, Credentials: neutrinoTestCredentials,
			})
			if err != nil {
				t.Fatalf("Execute: %v", err)
			}
			if !called || out == nil {
				t.Fatal("upstream not called or nil output")
			}
		})
	}
}

func TestNeutrinoValidationAndErrors(t *testing.T) {
	t.Parallel()

	executor := newNeutrinoTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusBadRequest)
		_, _ = w.Write([]byte(`{"message":"neutrino-secret is invalid"}`))
	})

	for _, tc := range []struct {
		action string
		input  map[string]any
	}{
		{"neutrino.validate_email", map[string]any{}},
		{"neutrino.validate_phone", map[string]any{}},
		{"neutrino.get_ip_info", map[string]any{}},
		{"neutrino.lookup_domain", map[string]any{}},
		{"neutrino.check_ip_blocklist", map[string]any{}},
	} {
		_, err := executor.Execute(context.Background(), contract.ExecuteRequest{
			ActionID: tc.action, Input: tc.input, Credentials: neutrinoTestCredentials,
		})
		providertest.AssertRuntimeCode(t, err, contract.ErrInvalidInput.Code)
	}

	_, err := executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID: "neutrino.get_ip_info", Input: map[string]any{"ip": "1.1.1.1"}, Credentials: `{"apiKey":"x"}`,
	})
	providertest.AssertRuntimeCode(t, err, contract.ErrCredentialInvalid.Code)

	_, err = executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID: "neutrino.get_ip_info", Input: map[string]any{"ip": "1.1.1.1"}, Credentials: neutrinoTestCredentials,
	})
	providertest.AssertRuntimeCode(t, err, "provider_error")
	if !strings.Contains(err.Error(), "[REDACTED]") || strings.Contains(err.Error(), "neutrino-secret") {
		t.Fatalf("secret leaked: %v", err)
	}

	_, err = executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID: "neutrino.unknown", Credentials: neutrinoTestCredentials,
	})
	providertest.AssertRuntimeCode(t, err, contract.ErrActionNotFound.Code)

	limited := newNeutrinoTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusTooManyRequests)
		_, _ = w.Write([]byte(`{"message":"slow down"}`))
	})
	_, err = limited.Execute(context.Background(), contract.ExecuteRequest{
		ActionID: "neutrino.get_ip_info", Input: map[string]any{"ip": "1.1.1.1"}, Credentials: neutrinoTestCredentials,
	})
	providertest.RequireRuntimeStatus(t, err, "rate_limited", http.StatusTooManyRequests)
}
