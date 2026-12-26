package security

import (
	"context"
	"net/http"
	"net/url"
	"strings"
	"testing"

	"app/services/contract"
	"app/services/providers/providertest"
)

const shodanTestCredentials = `{"apiKey":"shodan-secret"}`

func newShodanTestExecutor(t *testing.T, handler http.HandlerFunc) *shodanExecutor {
	t.Helper()
	server := providertest.NewProviderTestServer(t, handler)
	executor := NewShodanExecutor()
	executor.client, executor.baseURL = server.Client(), server.URL
	return executor
}

func TestShodanActions(t *testing.T) {
	t.Parallel()

	cases := []struct {
		action   string
		input    map[string]any
		wantPath string
		wantKey  string
		response string
	}{
		{"shodan.get_api_info", nil, "/api-info", "", `{"plan":"dev","monitored_ips":1,"query_credits":10,"scan_credits":1}`},
		{"shodan.search_hosts", map[string]any{"query": "apache", "page": 2}, "/shodan/host/search", "query=apache", `{"matches":[{"ip":"1.1.1.1"}],"total":1}`},
		{"shodan.count_search_results", map[string]any{"query": "apache"}, "/shodan/host/count", "query=apache", `{"total":7}`},
		{"shodan.get_host", map[string]any{"ip": "1.1.1.1"}, "/shodan/host/1.1.1.1", "", `{"ip":"1.1.1.1"}`},
		{"shodan.get_domain_info", map[string]any{"domain": "example.com"}, "/dns/domain/example.com", "", `{"domain":"example.com","subdomains":["www"]}`},
		{"shodan.resolve_hostnames", map[string]any{"hostnames": []any{"a.example.com"}}, "/dns/resolve", "hostnames=a.example.com", `{"a.example.com":"1.1.1.1"}`},
		{"shodan.reverse_dns_lookup", map[string]any{"ips": []any{"1.1.1.1"}}, "/dns/reverse", "ips=1.1.1.1", `{"1.1.1.1":["a.example.com"]}`},
	}

	for _, tc := range cases {
		t.Run(tc.action, func(t *testing.T) {
			t.Parallel()
			executor := newShodanTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
				if r.Method != http.MethodGet || r.URL.Path != tc.wantPath {
					t.Errorf("request = %s %s, want GET %s", r.Method, r.URL.Path, tc.wantPath)
				}
				if got := r.URL.Query().Get("key"); got != "shodan-secret" {
					t.Errorf("key = %q", got)
				}
				if tc.wantKey != "" {
					values, _ := urlParseQuery(tc.wantKey)
					for k, v := range values {
						if r.URL.Query().Get(k) != v {
							t.Errorf("query[%s] = %q, want %q", k, r.URL.Query().Get(k), v)
						}
					}
				}
				_, _ = w.Write([]byte(tc.response))
			})
			out, err := executor.Execute(context.Background(), contract.ExecuteRequest{
				ActionID: tc.action, Credentials: shodanTestCredentials, Input: tc.input,
			})
			if err != nil {
				t.Fatalf("Execute: %v", err)
			}
			if _, ok := out.(map[string]any); !ok {
				t.Fatalf("output = %T, want object", out)
			}
		})
	}
}

func urlParseQuery(raw string) (map[string]string, error) {
	values, err := url.ParseQuery(raw)
	if err != nil {
		return nil, err
	}
	out := map[string]string{}
	for k, v := range values {
		out[k] = v[0]
	}
	return out, nil
}

func TestShodanValidationAndErrors(t *testing.T) {
	t.Parallel()

	executor := newShodanTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusUnauthorized)
		_, _ = w.Write([]byte(`{"error":"shodan-secret rejected"}`))
	})

	_, err := executor.Execute(context.Background(), contract.ExecuteRequest{ActionID: "shodan.get_api_info", Credentials: `bad`})
	providertest.AssertRuntimeCode(t, err, contract.ErrCredentialInvalid.Code)

	_, err = executor.Execute(context.Background(), contract.ExecuteRequest{ActionID: "shodan.search_hosts", Credentials: shodanTestCredentials})
	providertest.AssertRuntimeCode(t, err, contract.ErrInvalidInput.Code)

	_, err = executor.Execute(context.Background(), contract.ExecuteRequest{ActionID: "shodan.reverse_dns_lookup", Credentials: shodanTestCredentials, Input: map[string]any{"ips": []any{"1.1.1.1,2.2.2.2"}}})
	providertest.AssertRuntimeCode(t, err, contract.ErrInvalidInput.Code)

	_, err = executor.Execute(context.Background(), contract.ExecuteRequest{ActionID: "shodan.get_api_info", Credentials: shodanTestCredentials})
	providertest.AssertRuntimeCode(t, err, contract.ErrProviderRequest.Code)
	if !strings.Contains(err.Error(), "[REDACTED]") || strings.Contains(err.Error(), "shodan-secret") {
		t.Fatalf("secret leaked: %v", err)
	}

	_, err = executor.Execute(context.Background(), contract.ExecuteRequest{ActionID: "shodan.unknown", Credentials: shodanTestCredentials})
	providertest.AssertRuntimeCode(t, err, contract.ErrActionNotFound.Code)

	limited := newShodanTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusTooManyRequests)
		_, _ = w.Write([]byte(`{"error":"slow down"}`))
	})
	_, err = limited.Execute(context.Background(), contract.ExecuteRequest{ActionID: "shodan.get_api_info", Credentials: shodanTestCredentials})
	providertest.RequireRuntimeStatus(t, err, "rate_limited", http.StatusTooManyRequests)
}
