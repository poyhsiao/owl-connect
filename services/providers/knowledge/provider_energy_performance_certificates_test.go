package knowledge

import (
	"context"
	"io"
	"net/http"
	"strings"
	"testing"

	"app/services/contract"
	"app/services/providers/providertest"
)

func newEnergyPerformanceCertificatesTestExecutor(t *testing.T, handler http.HandlerFunc) *energyPerformanceCertificatesExecutor {
	t.Helper()

	server := providertest.NewProviderTestServer(t, handler)
	executor := NewEnergyPerformanceCertificatesExecutor()
	executor.baseURL = server.URL

	return executor
}

func TestEnergyPerformanceCertificatesActions(t *testing.T) {
	t.Parallel()

	var authorization, searchQuery, certificateQuery string
	executor := newEnergyPerformanceCertificatesTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		authorization = r.Header.Get("authorization")
		switch r.URL.Path {
		case "/api/domestic/search", "/api/non-domestic/search", "/api/display/search":
			if r.URL.Path == "/api/domestic/search" {
				searchQuery = r.URL.RawQuery
			}
			_, _ = io.WriteString(w, `{"rows":[{"address":"1 Main"}],"pagination":{"current_page":1}}`)
		case "/api/certificate":
			certificateQuery = r.URL.RawQuery
			_, _ = io.WriteString(w, `{"rows":[{"certificateNumber":"1234"}]}`)
		default:
			w.WriteHeader(http.StatusNotFound)
			_, _ = io.WriteString(w, `{"message":"missing"}`)
		}
	})

	credentials := `{"apiKey":"s3cr3t-key"}`
	cases := []struct {
		action string
		input  map[string]any
	}{
		{"energy_performance_certificates.search_domestic_certificates", map[string]any{"postcode": "SW1A 1AA", "energyRatings": []any{"A", "B"}, "pageSize": 10}},
		{"energy_performance_certificates.search_non_domestic_certificates", map[string]any{"address": "Main"}},
		{"energy_performance_certificates.search_display_certificates", map[string]any{"uprn": 12345}},
		{"energy_performance_certificates.get_certificate", map[string]any{"certificateNumber": "1234"}},
	}
	for _, tc := range cases {
		result, err := executor.Execute(context.Background(), contract.ExecuteRequest{
			ActionID: tc.action, Credentials: credentials, Input: tc.input,
		})
		if err != nil {
			t.Fatalf("%s: %v", tc.action, err)
		}
		if result == nil {
			t.Fatalf("%s: nil result", tc.action)
		}
	}
	if authorization != "Bearer s3cr3t-key" || !strings.Contains(searchQuery, "efficiency_rating%5B%5D=A") || certificateQuery != "certificate_number=1234" {
		t.Fatalf("auth=%q search=%q cert=%q", authorization, searchQuery, certificateQuery)
	}
}

func TestEnergyPerformanceCertificatesValidationAndErrors(t *testing.T) {
	t.Parallel()

	executor := newEnergyPerformanceCertificatesTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusUnauthorized)
		_, _ = io.WriteString(w, `{"message":"s3cr3t-key denied"}`)
	})
	credentials := `{"apiKey":"s3cr3t-key"}`

	for _, tc := range []struct {
		action string
		input  map[string]any
	}{
		{"energy_performance_certificates.search_domestic_certificates", nil},
		{"energy_performance_certificates.unknown", nil},
	} {
		expect := "invalid_input"
		if tc.action == "energy_performance_certificates.unknown" {
			expect = "action_not_found"
		}
		_, err := executor.Execute(context.Background(), contract.ExecuteRequest{
			ActionID: tc.action, Credentials: credentials, Input: tc.input,
		})
		providertest.AssertRuntimeCode(t, err, expect)
	}
	for _, invalid := range []string{"", "not-json", `{"apiKey":""}`} {
		_, err := executor.Execute(context.Background(), contract.ExecuteRequest{
			ActionID: "energy_performance_certificates.get_certificate", Credentials: invalid,
		})
		providertest.AssertRuntimeCode(t, err, "connection_credential_invalid")
	}
	_, err := executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID: "energy_performance_certificates.get_certificate", Credentials: credentials,
	})
	providertest.RequireRuntimeStatus(t, err, "provider_error", 502)
	if strings.Contains(err.Error(), "s3cr3t-key") {
		t.Fatalf("secret leaked: %v", err)
	}
}

func TestEnergyPerformanceCertificatesProxy(t *testing.T) {
	t.Parallel()

	server := providertest.NewProviderTestServer(t, func(w http.ResponseWriter, r *http.Request) {
		_, _ = io.WriteString(w, `{"key":"s3cr3t-key"}`)
	})
	proxy := NewEnergyPerformanceCertificatesProxy()
	proxy.baseURL = strings.Replace(server.URL, "127.0.0.1", "localhost", 1)
	proxy.forward.Resolve = providertest.PublicResolve

	response, err := proxy.Proxy(providertest.ProxyTestContext(t), contract.ProxyRequest{
		Method: http.MethodGet, Path: "/api/codes",
		Credentials: `{"apiKey":"s3cr3t-key","baseUrl":"` + strings.Replace(server.URL, "127.0.0.1", "localhost", 1) + `"}`,
	})
	if err != nil {
		t.Fatalf("proxy: %v", err)
	}
	if strings.Contains(string(response.Body), "s3cr3t-key") {
		t.Fatalf("proxy leaked key: %s", response.Body)
	}
}
