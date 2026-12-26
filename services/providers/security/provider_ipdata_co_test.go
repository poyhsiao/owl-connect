package security

import (
	"context"
	"io"
	"net/http"
	"strings"
	"testing"

	"app/services/contract"
	"app/services/providers/providertest"
)

func TestIPDataCoExecutorActions(t *testing.T) {
	t.Parallel()
	var calls []string
	var lastQuery string
	executor := NewIPDataCoExecutor()
	server := providertest.NewProviderTestServer(t, func(w http.ResponseWriter, r *http.Request) {
		calls = append(calls, r.Method+" "+r.URL.Path)
		lastQuery = r.URL.Query().Get("api-key")
		switch r.URL.Path {
		case "/count":
			_, _ = io.WriteString(w, `42`)
			return
		case "/city":
			_, _ = io.WriteString(w, `"Mountain View"`)
			return
		case "/is_eu":
			_, _ = io.WriteString(w, `false`)
			return
		case "/latitude":
			_, _ = io.WriteString(w, `37.4`)
			return
		}
		_, _ = io.WriteString(w, `{"ip":"8.8.8.8","city":"Mountain View","is_eu":false,"latitude":37.4,"asn":{"asn":"AS15169"},"threat":{"is_threat":false}}`)
	})
	executor.client = server.Client()
	executor.baseURL = server.URL
	executor.euBaseURL = server.URL

	creds := `{"apiKey":"secret"}`
	for _, test := range []struct {
		action string
		input  map[string]any
	}{
		{"ipdata_co.lookup_current_ip", map[string]any{}},
		{"ipdata_co.lookup_ip", map[string]any{"ip": "8.8.8.8"}},
		{"ipdata_co.lookup_current_ip_eu", map[string]any{}},
		{"ipdata_co.lookup_ip_eu", map[string]any{"ip": "8.8.8.8"}},
		{"ipdata_co.bulk_lookup", map[string]any{"ips": []any{"8.8.8.8"}}},
		{"ipdata_co.lookup_basic_asn_by_ip", map[string]any{"ip": "8.8.8.8"}},
		{"ipdata_co.lookup_advanced_asn", map[string]any{"asn": float64(15169)}},
		{"ipdata_co.get_company_by_ip", map[string]any{"ip": "8.8.8.8"}},
		{"ipdata_co.get_threat_by_ip", map[string]any{}},
		{"ipdata_co.get_city", map[string]any{}},
		{"ipdata_co.get_is_eu", map[string]any{"ip": "8.8.8.8"}},
		{"ipdata_co.get_latitude", map[string]any{"ip": "8.8.8.8"}},
		{"ipdata_co.get_count", map[string]any{}},
	} {
		if _, err := executor.Execute(context.Background(), contract.ExecuteRequest{
			ActionID: test.action, Input: test.input, Credentials: creds,
		}); err != nil {
			t.Fatalf("%s: %v", test.action, err)
		}
	}
	if lastQuery != "secret" || len(calls) != 13 || calls[1] != "GET /v1/8.8.8.8/" {
		t.Fatalf("calls=%#v query=%q", calls, lastQuery)
	}
}

func TestIPDataCoExecutorValidationAndCredentialErrors(t *testing.T) {
	t.Parallel()
	executor := NewIPDataCoExecutor()
	executor.client = providertest.NewProviderTestServer(t, func(w http.ResponseWriter, r *http.Request) {
		t.Errorf("unexpected upstream call")
	}).Client()

	for _, credentials := range []string{"", "not-json", `{}`} {
		_, err := executor.Execute(context.Background(), contract.ExecuteRequest{
			ActionID: "ipdata_co.lookup_current_ip", Credentials: credentials,
		})
		providertest.AssertRuntimeCode(t, err, "connection_credential_invalid")
	}
	for _, test := range []struct {
		action string
		input  map[string]any
	}{
		{"ipdata_co.lookup_ip", map[string]any{}},
		{"ipdata_co.lookup_advanced_asn", map[string]any{"asn": float64(-1)}},
		{"ipdata_co.bulk_lookup", map[string]any{"ips": []any{}}},
		{"ipdata_co.unknown", map[string]any{}},
	} {
		_, err := executor.Execute(context.Background(), contract.ExecuteRequest{
			ActionID: test.action, Input: test.input, Credentials: `{"apiKey":"secret"}`,
		})
		if strings.HasSuffix(test.action, "unknown") {
			providertest.AssertRuntimeCode(t, err, "action_not_found")
		} else {
			providertest.AssertRuntimeCode(t, err, "invalid_input")
		}
	}
}

func TestIPDataCoExecutorUpstreamErrorRedactsSecret(t *testing.T) {
	t.Parallel()
	executor := NewIPDataCoExecutor()
	server := providertest.NewProviderTestServer(t, func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusTooManyRequests)
		_, _ = io.WriteString(w, `{"message":"limit for secret"}`)
	})
	executor.client = server.Client()
	executor.baseURL = server.URL
	executor.euBaseURL = server.URL

	_, err := executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID: "ipdata_co.lookup_current_ip", Credentials: `{"apiKey":"secret"}`,
	})
	providertest.RequireRuntimeStatus(t, err, "rate_limited", http.StatusTooManyRequests)
	if strings.Contains(err.Error(), "secret") {
		t.Fatalf("secret leaked: %v", err)
	}
}
