package security

import (
	"app/services/contract"
	"app/services/providers/providertest"
	"context"
	"io"
	"net/http"
	"net/url"
	"testing"
)

func ip2locationTestExecutor(t *testing.T, handler http.HandlerFunc) *ip2locationExecutor {
	t.Helper()

	server := providertest.NewProviderTestServer(t, handler)
	executor := NewIp2locationExecutor()
	executor.client = server.Client()
	executor.baseURL, executor.whoisURL, executor.domainsURL = server.URL, server.URL, server.URL

	return executor
}

func TestIp2locationExecutorSendsKeyAndFormat(t *testing.T) {
	t.Parallel()
	var lastPath string
	var lastQuery url.Values
	executor := ip2locationTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		lastPath, lastQuery = r.URL.Path, r.URL.Query()
		_, _ = io.WriteString(w, `{"ip":"8.8.8.8","country_code":"US","country_name":"United States"}`)
	})

	out, err := executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID:    "ip2location.get_ip_geolocation",
		Input:       map[string]any{"ip": "8.8.8.8", "lang": "en"},
		Credentials: `{"apiKey":"secret"}`,
	})
	if err != nil {
		t.Fatalf("execute: %v", err)
	}
	if lastPath != "/" {
		t.Fatalf("path = %q", lastPath)
	}
	for name, value := range map[string]string{"key": "secret", "format": "json", "ip": "8.8.8.8", "lang": "en"} {
		if got := lastQuery.Get(name); got != value {
			t.Fatalf("%s = %q, want %q", name, got, value)
		}
	}
	if out.(map[string]any)["country_code"] != "US" {
		t.Fatalf("output = %#v", out)
	}
}

func TestIp2locationExecutorWhoisAndHostedDomains(t *testing.T) {
	t.Parallel()
	paths := make(map[string]url.Values)
	executor := ip2locationTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		paths[r.URL.Path] = r.URL.Query()
		_, _ = io.WriteString(w, `{"domain":"example.com"}`)
	})

	if _, err := executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID:    "ip2location.get_domain_whois",
		Input:       map[string]any{"domain": "example.com"},
		Credentials: `{"apiKey":"secret"}`,
	}); err != nil {
		t.Fatalf("whois: %v", err)
	}
	if _, err := executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID:    "ip2location.list_hosted_domains",
		Input:       map[string]any{"ip": "8.8.8.8", "page": float64(2)},
		Credentials: `{"apiKey":"secret"}`,
	}); err != nil {
		t.Fatalf("hosted: %v", err)
	}
	if paths["/v2"] == nil || paths["/domains"] == nil {
		t.Fatalf("paths = %#v", paths)
	}
	for name, want := range map[string]string{"ip": "8.8.8.8", "page": "2", "key": "secret"} {
		if got := paths["/domains"].Get(name); got != want {
			t.Fatalf("hosted %s = %q, want %q", name, got, want)
		}
	}
}

func TestIp2locationExecutorInputValidation(t *testing.T) {
	t.Parallel()
	executor := ip2locationTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		t.Errorf("unexpected upstream call")
	})

	cases := []struct {
		action string
		input  map[string]any
	}{
		{"ip2location.get_ip_geolocation", map[string]any{}},
		{"ip2location.get_ip_geolocation", map[string]any{"ip": "not-an-ip"}},
		{"ip2location.get_domain_whois", map[string]any{}},
		{"ip2location.list_hosted_domains", map[string]any{"ip": "8.8.8.8", "page": float64(0)}},
	}
	for _, test := range cases {
		_, err := executor.Execute(context.Background(), contract.ExecuteRequest{
			ActionID:    test.action,
			Input:       test.input,
			Credentials: `{"apiKey":"secret"}`,
		})
		providertest.AssertRuntimeCode(t, err, "invalid_input")
	}

	_, err := executor.Execute(context.Background(), contract.ExecuteRequest{ActionID: "ip2location.unknown", Credentials: `{"apiKey":"secret"}`})
	providertest.AssertRuntimeCode(t, err, "action_not_found")
}

func TestIp2locationExecutorUpstreamErrors(t *testing.T) {
	t.Parallel()
	tests := []struct {
		name   string
		status int
		body   string
		code   string
	}{
		{"api key", http.StatusUnauthorized, `{"error":{"error_code":10001,"error_message":"Invalid API key."}}`, "provider_error"},
		{"server error", http.StatusInternalServerError, `{"message":"boom"}`, "provider_error"},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			t.Parallel()
			executor := ip2locationTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
				w.WriteHeader(test.status)
				_, _ = io.WriteString(w, test.body)
			})

			_, err := executor.Execute(context.Background(), contract.ExecuteRequest{
				ActionID:    "ip2location.get_ip_geolocation",
				Input:       map[string]any{"ip": "8.8.8.8"},
				Credentials: `{"apiKey":"secret"}`,
			})
			providertest.AssertRuntimeCode(t, err, test.code)
		})
	}
}

func TestIp2locationExecutorCredentialValidation(t *testing.T) {
	t.Parallel()
	executor := ip2locationTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		t.Errorf("unexpected upstream call")
	})

	for _, credentials := range []string{"", "not-json", `{}`, `{"apiKey":"  "}`} {
		_, err := executor.Execute(context.Background(), contract.ExecuteRequest{
			ActionID:    "ip2location.get_ip_geolocation",
			Input:       map[string]any{"ip": "8.8.8.8"},
			Credentials: credentials,
		})
		providertest.AssertRuntimeCode(t, err, "connection_credential_invalid")
	}
}
