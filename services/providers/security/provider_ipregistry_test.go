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

func TestIPRegistryExecutorActions(t *testing.T) {
	t.Parallel()
	var calls []string
	var auth string
	var bodies []string
	executor := NewIPRegistryExecutor()
	server := providertest.NewProviderTestServer(t, func(w http.ResponseWriter, r *http.Request) {
		calls = append(calls, r.Method+" "+r.URL.Path+"?"+r.URL.RawQuery)
		auth = r.Header.Get("Authorization")
		if r.Method == http.MethodPost {
			raw, _ := io.ReadAll(r.Body)
			bodies = append(bodies, string(raw))
		}
		_, _ = io.WriteString(w, `{"ip":"8.8.8.8"}`)
	})
	executor.client = server.Client()
	executor.baseURL = server.URL

	creds := `{"apiKey":"secret"}`
	for _, test := range []struct {
		action string
		input  map[string]any
	}{
		{"ipregistry.lookup_ip", map[string]any{"ipAddress": "8.8.8.8", "includeHostname": true}},
		{"ipregistry.batch_lookup_ips", map[string]any{"ipAddresses": []any{"8.8.8.8"}}},
		{"ipregistry.parse_user_agents", map[string]any{"userAgents": []any{"Mozilla/5.0"}}},
		{"ipregistry.lookup_asn", map[string]any{"asn": "15169"}},
		{"ipregistry.batch_lookup_asns", map[string]any{"asns": []any{"15169"}}},
	} {
		if _, err := executor.Execute(context.Background(), contract.ExecuteRequest{
			ActionID: test.action, Input: test.input, Credentials: creds,
		}); err != nil {
			t.Fatalf("%s: %v", test.action, err)
		}
	}
	if auth != "ApiKey secret" || len(calls) != 5 || !strings.Contains(calls[0], "hostname=true") {
		t.Fatalf("calls=%#v auth=%q", calls, auth)
	}
	if len(bodies) != 3 || bodies[2] != `["AS15169"]` {
		t.Fatalf("bodies=%#v", bodies)
	}
}

func TestIPRegistryExecutorValidationAndCredentialErrors(t *testing.T) {
	t.Parallel()
	executor := NewIPRegistryExecutor()
	executor.client = providertest.NewProviderTestServer(t, func(w http.ResponseWriter, r *http.Request) {
		t.Errorf("unexpected upstream call")
	}).Client()

	for _, credentials := range []string{"", "not-json", `{}`} {
		_, err := executor.Execute(context.Background(), contract.ExecuteRequest{
			ActionID: "ipregistry.lookup_ip", Input: map[string]any{"ipAddress": "8.8.8.8"}, Credentials: credentials,
		})
		providertest.AssertRuntimeCode(t, err, "connection_credential_invalid")
	}
	for _, test := range []struct {
		action string
		input  map[string]any
	}{
		{"ipregistry.lookup_ip", map[string]any{}},
		{"ipregistry.batch_lookup_ips", map[string]any{"ipAddresses": "8.8.8.8"}},
		{"ipregistry.lookup_asn", map[string]any{}},
		{"ipregistry.unknown", map[string]any{}},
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

func TestIPRegistryExecutorUpstreamErrorRedactsSecret(t *testing.T) {
	t.Parallel()
	executor := NewIPRegistryExecutor()
	server := providertest.NewProviderTestServer(t, func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusForbidden)
		_, _ = io.WriteString(w, `{"message":"invalid key secret"}`)
	})
	executor.client = server.Client()
	executor.baseURL = server.URL

	_, err := executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID: "ipregistry.lookup_ip", Input: map[string]any{"ipAddress": "8.8.8.8"}, Credentials: `{"apiKey":"secret"}`,
	})
	providertest.AssertRuntimeCode(t, err, "provider_error")
	if strings.Contains(err.Error(), "secret") {
		t.Fatalf("secret leaked: %v", err)
	}
}
