package devtools

import (
	"context"
	"net/http"
	"strings"
	"testing"

	"app/services/contract"
	"app/services/providers/providertest"
)

const tabapiTestCredentials = `{"apiKey":"tab-secret"}`

func newTabapiTestExecutor(t *testing.T, handler http.HandlerFunc) *tabapiExecutor {
	t.Helper()
	server := providertest.NewProviderTestServer(t, handler)
	executor := NewTabapiExecutor()
	executor.client, executor.baseURL = server.Client(), server.URL
	return executor
}

func TestTabapiActions(t *testing.T) {
	t.Parallel()
	cases := []struct {
		action   string
		input    map[string]any
		method   string
		wantPath string
		response string
	}{
		{action: "tabapi.get_domain_traffic", input: map[string]any{"domain": "example.com", "months": 3}, method: http.MethodGet, wantPath: "/domains/example.com/traffic?months=3", response: `{"domain":"example.com"}`},
		{action: "tabapi.get_domain_whois", input: map[string]any{"domain": "example.com"}, method: http.MethodGet, wantPath: "/domains/example.com/whois", response: `{"domain":"example.com"}`},
		{action: "tabapi.get_domain_rdap", input: map[string]any{"domain": "example.com"}, method: http.MethodGet, wantPath: "/domains/example.com/rdap", response: `{"ldhName":"example.com"}`},
		{action: "tabapi.get_dns_records", input: map[string]any{"domain": "example.com", "type": "A"}, method: http.MethodGet, wantPath: "/domains/example.com/dns?type=A", response: `{"domain":"example.com","records":[]}`},
		{action: "tabapi.get_domain_backlinks", input: map[string]any{"domain": "example.com"}, method: http.MethodGet, wantPath: "/domains/example.com/backlinks", response: `{"domain":"example.com","backlinks":[]}`},
		{action: "tabapi.google_search", input: map[string]any{"q": "go"}, method: http.MethodGet, wantPath: "/search/google?q=go", response: `{"organic_results":[]}`},
		{action: "tabapi.find_adsense_publisher_sites", input: map[string]any{"pub_id": "pub-1"}, method: http.MethodGet, wantPath: "/publishers/pub-1/sites", response: `{"publisher_id":"pub-1","sites":[]}`},
		{action: "tabapi.extract_url_markdown", input: map[string]any{"url": "https://example.com"}, method: http.MethodPost, wantPath: "/markdown", response: `{"source":"https://example.com","output":"# Hi"}`},
		{action: "tabapi.capture_url_screenshot", input: map[string]any{"url": "https://example.com"}, method: http.MethodPost, wantPath: "/screenshot", response: `{"source":"https://example.com","output":"https://img.example.com/a.png"}`},
	}
	for _, tc := range cases {
		t.Run(tc.action, func(t *testing.T) {
			t.Parallel()
			executor := newTabapiTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
				if r.Method != tc.method || r.URL.RequestURI() != tc.wantPath {
					t.Errorf("request = %s %s, want %s %s", r.Method, r.URL.RequestURI(), tc.method, tc.wantPath)
				}
				if got := r.Header.Get("Authorization"); got != "Bearer tab-secret" {
					t.Errorf("authorization = %q", got)
				}
				_, _ = w.Write([]byte(tc.response))
			})
			out, err := executor.Execute(context.Background(), contract.ExecuteRequest{
				ActionID: tc.action, Credentials: tabapiTestCredentials, Input: tc.input,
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

func TestTabapiValidationAndErrors(t *testing.T) {
	t.Parallel()
	executor := newTabapiTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusUnauthorized)
		_, _ = w.Write([]byte(`{"error":{"message":"tab-secret rejected"}}`))
	})
	_, err := executor.Execute(context.Background(), contract.ExecuteRequest{ActionID: "tabapi.google_search", Credentials: "bad"})
	providertest.AssertRuntimeCode(t, err, contract.ErrCredentialInvalid.Code)
	_, err = executor.Execute(context.Background(), contract.ExecuteRequest{ActionID: "tabapi.google_search", Credentials: tabapiTestCredentials})
	providertest.AssertRuntimeCode(t, err, contract.ErrInvalidInput.Code)
	_, err = executor.Execute(context.Background(), contract.ExecuteRequest{ActionID: "tabapi.google_search", Credentials: tabapiTestCredentials, Input: map[string]any{"q": "go"}})
	providertest.AssertRuntimeCode(t, err, contract.ErrCredentialInvalid.Code)
	if !strings.Contains(err.Error(), "[REDACTED]") || strings.Contains(err.Error(), "tab-secret") {
		t.Fatalf("secret leaked: %v", err)
	}
	_, err = executor.Execute(context.Background(), contract.ExecuteRequest{ActionID: "tabapi.unknown", Credentials: tabapiTestCredentials})
	providertest.AssertRuntimeCode(t, err, contract.ErrActionNotFound.Code)
}
