package knowledge

import (
	"context"
	"encoding/json"
	"net/http"
	"strings"
	"testing"
	"time"

	"app/services/contract"
	"app/services/providers/providertest"
)

const panjivaTestCredential = `{"clientId":"panjiva-client","clientSecret":"panjiva-secret"}`

func newPanjivaTestExecutor(t *testing.T, handler http.HandlerFunc) *panjivaExecutor {
	t.Helper()

	server := providertest.NewProviderTestServer(t, handler)
	return &panjivaExecutor{client: server.Client(), baseURL: server.URL}
}

func panjivaFakeToken(t *testing.T, w http.ResponseWriter, r *http.Request) bool {
	t.Helper()
	if r.URL.Path != "/auth/token" {
		return false
	}
	var body map[string]string
	if err := json.NewDecoder(r.Body).Decode(&body); err != nil || body["client_id"] != "panjiva-client" || body["client_secret"] != "panjiva-secret" || body["grant_type"] != "client_credentials" {
		w.WriteHeader(http.StatusUnauthorized)
		_, _ = w.Write([]byte(`{"error":"invalid client credentials"}`))
		return true
	}
	_ = json.NewEncoder(w).Encode(map[string]any{
		"token":      "panjiva-access-token",
		"expires_at": time.Now().Add(time.Hour).UTC().Format(time.RFC3339),
	})
	return true
}

func TestPanjivaActions(t *testing.T) {
	t.Parallel()

	executor := newPanjivaTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		if panjivaFakeToken(t, w, r) {
			return
		}
		if r.Header.Get("authorization") != "Bearer panjiva-access-token" {
			t.Errorf("authorization = %s", r.Header.Get("authorization"))
		}
		switch {
		case r.URL.Path == "/shipments/search" && r.Method == http.MethodPost:
			_, _ = w.Write([]byte(`{"shipments":[]}`))
		case r.URL.Path == "/companies/network" && r.Method == http.MethodPost:
			_, _ = w.Write([]byte(`{"nodes":1}`))
		case r.URL.Path == "/metadata/data-source/us_shipment" && r.Method == http.MethodGet:
			_, _ = w.Write([]byte(`{"name":"us"}`))
		case r.URL.Path == "/metadata/data-source/us_shipment/schema" && r.Method == http.MethodGet:
			_, _ = w.Write([]byte(`{"fields":[]}`))
		case r.URL.Path == "/bulk/status/job-1" && r.Method == http.MethodGet:
			_, _ = w.Write([]byte(`{"status":"done"}`))
		default:
			t.Errorf("unexpected request: %s %s", r.Method, r.URL.Path)
			w.WriteHeader(http.StatusNotFound)
		}
	})

	cases := []struct {
		action string
		input  map[string]any
		want   string
	}{
		{"panjiva.search_shipments", map[string]any{"data_source": "us_shipment"}, "shipments"},
		{"panjiva.get_company_network", map[string]any{"company_id": "42"}, "network"},
		{"panjiva.get_data_source_metadata", map[string]any{"data_source": "us_shipment"}, "name"},
		{"panjiva.get_data_source_schema", map[string]any{"data_source": "us_shipment"}, "schemas"},
		{"panjiva.get_bulk_job_status", map[string]any{"job_id": "job-1"}, "status"},
	}
	for _, tc := range cases {
		out, err := executor.Execute(context.Background(), contract.ExecuteRequest{
			ActionID: tc.action, Credentials: panjivaTestCredential, Input: tc.input,
		})
		if err != nil {
			t.Fatalf("%s: %v", tc.action, err)
		}
		if _, ok := out.(map[string]any)[tc.want]; !ok {
			t.Fatalf("%s = %#v, missing %s", tc.action, out, tc.want)
		}
	}
}

func TestPanjivaErrors(t *testing.T) {
	t.Parallel()

	executor := newPanjivaTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		if panjivaFakeToken(t, w, r) {
			return
		}
		w.WriteHeader(http.StatusUnauthorized)
		_, _ = w.Write([]byte(`{"error":"invalid token panjiva-secret"}`))
	})
	_, err := executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID: "panjiva.search_shipments", Credentials: panjivaTestCredential,
		Input: map[string]any{"data_source": "us"},
	})
	providertest.AssertRuntimeCode(t, err, "provider_error")
	if strings.Contains(err.Error(), "panjiva-secret") || strings.Contains(err.Error(), "panjiva-access-token") {
		t.Fatalf("secret leaked: %v", err)
	}
	for _, credential := range []string{``, `not-json`, `{"clientId":"c"}`} {
		_, err := executor.Execute(context.Background(), contract.ExecuteRequest{
			ActionID: "panjiva.list_data_sources", Credentials: credential,
		})
		providertest.RequireRuntimeStatus(t, err, "connection_credential_invalid", 422)
	}
	_, err = executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID: "panjiva.list_data_sources", Credentials: panjivaTestCredential,
		Input: map[string]any{"dimensions": []any{
			map[string]any{"offset": 10, "size": 10}, map[string]any{"offset": 1, "size": 10},
		}},
	})
	providertest.AssertRuntimeCode(t, err, "invalid_input")
	_, err = executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID: "panjiva.get_data_source_metadata", Credentials: panjivaTestCredential,
		Input: map[string]any{"data_source": "a/b"},
	})
	providertest.AssertRuntimeCode(t, err, "invalid_input")
	_, err = executor.Execute(context.Background(), contract.ExecuteRequest{ActionID: "panjiva.unknown"})
	providertest.AssertRuntimeCode(t, err, "action_not_found")
	_, err = executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID: "panjiva.list_data_sources", Credentials: `{"clientId":"c","clientSecret":"s"}`,
	})
	providertest.AssertRuntimeCode(t, err, "provider_error")
	if strings.Contains(err.Error(), "panjiva-secret") {
		t.Fatalf("secret leaked: %v", err)
	}
}
