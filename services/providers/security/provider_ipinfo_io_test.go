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

func TestIPInfoIOExecutorActions(t *testing.T) {
	t.Parallel()
	var calls []string
	var sawBearer bool
	executor := NewIPInfoIOExecutor()
	server := providertest.NewProviderTestServer(t, func(w http.ResponseWriter, r *http.Request) {
		calls = append(calls, r.Method+" "+r.URL.Path+"?"+r.URL.RawQuery)
		if r.Header.Get("Authorization") == "Bearer secret" {
			sawBearer = true
		}
		switch {
		case strings.HasSuffix(r.URL.Path, "/json"):
			_, _ = io.WriteString(w, `{"ip":"8.8.8.8","city":"Mountain View","country":"US","loc":"37.4,-122.1","asn":{"asn":"AS15169","route":"8.8.8.0/24"},"company":{"name":"Google"},"carrier":{"name":""}}`)
		case r.URL.Path == "/batch" || r.URL.Path == "/batch/lite" || r.URL.Path == "/tools/map" || r.URL.Path == "/me":
			_, _ = io.WriteString(w, `{"status":"ok","reportUrl":"https://example.com/map","8.8.8.8":{"country":"US"},"geo":{"city":"Mountain View"},"country":"US"}`)
		case strings.Count(strings.Trim(r.URL.Path, "/"), "/") == 1 &&
			!strings.HasPrefix(r.URL.Path, "/lite/") && !strings.HasPrefix(r.URL.Path, "/lookup/"):
			w.Header().Set("content-type", "text/plain")
			_, _ = io.WriteString(w, "US")
		default:
			_, _ = io.WriteString(w, `{"ip":"8.8.8.8","country":"US","country_code":"US"}`)
		}
	})
	executor.client = server.Client()
	executor.legacyBaseURL = server.URL
	executor.liteBaseURL = server.URL + "/lite"
	executor.lookupBaseURL = server.URL + "/lookup"
	executor.batchLiteBaseURL = server.URL

	creds := `{"apiKey":"secret"}`
	for _, test := range []struct {
		action string
		input  map[string]any
	}{
		{"ipinfo_io.get_ip_info", map[string]any{"ip": "8.8.8.8"}},
		{"ipinfo_io.get_current_ip", map[string]any{}},
		{"ipinfo_io.get_current_ip_info", map[string]any{}},
		{"ipinfo_io.get_current_loc", map[string]any{}},
		{"ipinfo_io.get_current_region", map[string]any{}},
		{"ipinfo_io.get_ip_by_ip", map[string]any{"ip": "8.8.8.8"}},
		{"ipinfo_io.get_ip_info_by_ip", map[string]any{"ip": "8.8.8.8"}},
		{"ipinfo_io.get_location_by_ip", map[string]any{"ip": "8.8.8.8"}},
		{"ipinfo_io.get_geo_by_ip", map[string]any{"ip": "8.8.8.8"}},
		{"ipinfo_io.get_city_by_ip", map[string]any{"ip": "8.8.8.8"}},
		{"ipinfo_io.get_region_by_ip", map[string]any{"ip": "8.8.8.8"}},
		{"ipinfo_io.get_country_by_ip", map[string]any{"ip": "8.8.8.8"}},
		{"ipinfo_io.get_postal_by_ip", map[string]any{"ip": "8.8.8.8"}},
		{"ipinfo_io.get_timezone_by_ip", map[string]any{"ip": "8.8.8.8"}},
		{"ipinfo_io.get_hostname_by_ip", map[string]any{"ip": "8.8.8.8"}},
		{"ipinfo_io.get_org_by_ip", map[string]any{"ip": "8.8.8.8"}},
		{"ipinfo_io.get_company_info", map[string]any{"ip": "8.8.8.8"}},
		{"ipinfo_io.get_carrier_info", map[string]any{"ip": "8.8.8.8"}},
		{"ipinfo_io.get_privacy_details", map[string]any{"ip": "8.8.8.8"}},
		{"ipinfo_io.get_abuse_contact", map[string]any{"ip": "8.8.8.8"}},
		{"ipinfo_io.get_lite_field_by_ip", map[string]any{"ip": "8.8.8.8", "field": "country"}},
		{"ipinfo_io.get_core_field_by_me", map[string]any{"field": "country"}},
		{"ipinfo_io.get_plus_field_by_me", map[string]any{"field": "geo"}},
		{"ipinfo_io.batch_lookup", map[string]any{"ips": []any{"8.8.8.8"}}},
		{"ipinfo_io.batch_lite_lookup", map[string]any{"queries": []any{"8.8.8.8"}}},
		{"ipinfo_io.map_ips", map[string]any{"ipAddresses": []any{"8.8.8.8"}}},
		{"ipinfo_io.get_token_info", map[string]any{}},
	} {
		if _, err := executor.Execute(context.Background(), contract.ExecuteRequest{
			ActionID: test.action, Input: test.input, Credentials: creds,
		}); err != nil {
			t.Fatalf("%s: %v", test.action, err)
		}
	}
	if len(calls) < 27 || !sawBearer || !strings.Contains(calls[len(calls)-1], "token=secret") {
		t.Fatalf("calls=%d sawBearer=%v last=%q", len(calls), sawBearer, calls[len(calls)-1])
	}
}

func TestIPInfoIOExecutorValidationAndCredentialErrors(t *testing.T) {
	t.Parallel()
	executor := NewIPInfoIOExecutor()
	executor.client = providertest.NewProviderTestServer(t, func(w http.ResponseWriter, r *http.Request) {
		t.Errorf("unexpected upstream call")
	}).Client()

	for _, credentials := range []string{"", "not-json", `{}`} {
		_, err := executor.Execute(context.Background(), contract.ExecuteRequest{
			ActionID: "ipinfo_io.get_current_ip", Credentials: credentials,
		})
		providertest.AssertRuntimeCode(t, err, "connection_credential_invalid")
	}
	for _, test := range []struct {
		action string
		input  map[string]any
	}{
		{"ipinfo_io.get_ip_by_ip", map[string]any{}},
		{"ipinfo_io.get_lite_field_by_ip", map[string]any{"ip": "8.8.8.8"}},
		{"ipinfo_io.batch_lookup", map[string]any{}},
		{"ipinfo_io.map_ips", map[string]any{}},
		{"ipinfo_io.unknown", map[string]any{}},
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

func TestIPInfoIOExecutorUpstreamErrorRedactsSecret(t *testing.T) {
	t.Parallel()
	executor := NewIPInfoIOExecutor()
	server := providertest.NewProviderTestServer(t, func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusUnauthorized)
		_, _ = io.WriteString(w, `{"error":{"message":"bad token secret"}}`)
	})
	executor.client = server.Client()
	executor.legacyBaseURL = server.URL
	executor.liteBaseURL = server.URL + "/lite"
	executor.lookupBaseURL = server.URL + "/lookup"
	executor.batchLiteBaseURL = server.URL

	_, err := executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID: "ipinfo_io.get_current_ip", Credentials: `{"apiKey":"secret"}`,
	})
	providertest.AssertRuntimeCode(t, err, "provider_error")
	if strings.Contains(err.Error(), "secret") {
		t.Fatalf("secret leaked: %v", err)
	}
}
