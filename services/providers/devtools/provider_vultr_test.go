package devtools

import (
	"context"
	"io"
	"net/http"
	"strings"
	"sync"
	"testing"

	"app/services/contract"
	"app/services/providers/providertest"
)

func newVultrTestExecutor(t *testing.T, handler http.HandlerFunc) *vultrExecutor {
	t.Helper()
	server := providertest.NewProviderTestServer(t, handler)
	executor := NewVultrExecutor()
	executor.client, executor.baseURL = server.Client(), server.URL
	return executor
}

func vultrExecute(executor *vultrExecutor, action string, input map[string]any, credentials string) (any, error) {
	return executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID: action, Input: input, Credentials: credentials,
	})
}

type vultrRecorded struct {
	path, method, auth, query, body string
}

func TestVultrActions(t *testing.T) {
	t.Parallel()
	var mu sync.Mutex
	var last vultrRecorded
	executor := newVultrTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		body, _ := io.ReadAll(r.Body)
		mu.Lock()
		last = vultrRecorded{r.URL.Path, r.Method, r.Header.Get("Authorization"), r.URL.RawQuery, string(body)}
		mu.Unlock()
		switch {
		case r.URL.Path == "/account":
			_, _ = w.Write([]byte(`{"account":{"email":"a@b.com"}}`))
		case r.URL.Path == "/instances/i1" && (r.Method == http.MethodGet || r.Method == http.MethodPatch):
			_, _ = w.Write([]byte(`{"instance":{"id":"i1"}}`))
		case r.URL.Path == "/instances" && r.Method == http.MethodPost:
			_, _ = w.Write([]byte(`{"instance":{"id":"i2"}}`))
		case r.URL.Path == "/instances/i1/reboot":
			w.WriteHeader(http.StatusNoContent)
		case r.URL.Path == "/instances/i1" && r.Method == http.MethodDelete:
			w.WriteHeader(http.StatusNoContent)
		case r.URL.Path == "/instances":
			_, _ = w.Write([]byte(`{"instances":[{"id":"i1"}],"meta":{"total":1}}`))
		default:
			key := map[string]string{
				"/os": "os", "/regions": "regions", "/plans": "plans", "/snapshots": "snapshots",
				"/firewalls": "firewall_groups", "/domains": "domains",
			}[r.URL.Path]
			if key == "" {
				key = "records"
			}
			_, _ = w.Write([]byte(`{"` + key + `":[{"id":1}],"meta":{}}`))
		}
	})
	get := func() vultrRecorded { mu.Lock(); defer mu.Unlock(); return last }
	const creds = `{"apiKey":"vultr-secret"}`

	out, err := vultrExecute(executor, "vultr.get_account", nil, creds)
	if err != nil {
		t.Fatalf("get_account: %v", err)
	}
	if got := get(); got.path != "/account" || got.auth != "Bearer vultr-secret" {
		t.Fatalf("request = %#v", got)
	}
	if out.(map[string]any)["account"].(map[string]any)["email"] != "a@b.com" {
		t.Fatalf("out = %#v", out)
	}

	out, err = vultrExecute(executor, "vultr.create_instance", map[string]any{
		"region": "ewr", "plan": "vc2-1c-1gb", "osId": float64(1743), "enableIpv6": true,
	}, creds)
	if err != nil {
		t.Fatalf("create_instance: %v", err)
	}
	if got := get(); got.method != http.MethodPost || !strings.Contains(got.body, `"os_id":1743`) || !strings.Contains(got.body, `"enable_ipv6":true`) {
		t.Fatalf("request = %#v", got)
	}
	if out.(map[string]any)["instance"].(map[string]any)["id"] != "i2" {
		t.Fatalf("out = %#v", out)
	}

	out, err = vultrExecute(executor, "vultr.manage_instance_power", map[string]any{
		"instanceId": "i1", "operation": "reboot",
	}, creds)
	if err != nil {
		t.Fatalf("manage_instance_power: %v", err)
	}
	if got := get(); got.path != "/instances/i1/reboot" || got.method != http.MethodPost {
		t.Fatalf("request = %#v", got)
	}
	if out.(map[string]any)["accepted"] != true {
		t.Fatalf("out = %#v", out)
	}

	out, err = vultrExecute(executor, "vultr.list_instances", map[string]any{"perPage": float64(10), "mainIp": "1.2.3.4"}, creds)
	if err != nil {
		t.Fatalf("list_instances: %v", err)
	}
	if got := get(); !strings.Contains(got.query, "per_page=10") || !strings.Contains(got.query, "main_ip=1.2.3.4") {
		t.Fatalf("query = %s", got.query)
	}
	if _, ok := out.(map[string]any)["instances"].([]any); !ok {
		t.Fatalf("out = %#v", out)
	}

	out, err = vultrExecute(executor, "vultr.list_operating_systems", nil, creds)
	if err != nil {
		t.Fatalf("list_operating_systems: %v", err)
	}
	if _, ok := out.(map[string]any)["operatingSystems"].([]any); !ok {
		t.Fatalf("out = %#v", out)
	}

	out, err = vultrExecute(executor, "vultr.delete_instance", map[string]any{"instanceId": "i1"}, creds)
	if err != nil {
		t.Fatalf("delete_instance: %v", err)
	}
	if out.(map[string]any)["deleted"] != true || out.(map[string]any)["instanceId"] != "i1" {
		t.Fatalf("out = %#v", out)
	}

	for _, tc := range []struct {
		action   string
		input    map[string]any
		wantPath string
	}{
		{"vultr.get_instance", map[string]any{"instanceId": "i1"}, "/instances/i1"},
		{"vultr.update_instance", map[string]any{"instanceId": "i1"}, "/instances/i1"},
		{"vultr.list_regions", nil, "/regions"},
		{"vultr.list_plans", nil, "/plans"},
		{"vultr.list_snapshots", nil, "/snapshots"},
		{"vultr.list_firewall_groups", nil, "/firewalls"},
		{"vultr.list_domains", nil, "/domains"},
		{"vultr.list_domain_records", map[string]any{"domain": "example.com"}, "/domains/example.com/records"},
	} {
		if _, err := vultrExecute(executor, tc.action, tc.input, creds); err != nil {
			t.Fatalf("%s: %v", tc.action, err)
		}
		if got := get(); got.path != tc.wantPath {
			t.Fatalf("%s path = %s, want %s", tc.action, got.path, tc.wantPath)
		}
	}
}

func TestVultrValidationAndErrors(t *testing.T) {
	t.Parallel()
	executor := newVultrTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusUnauthorized)
		_, _ = w.Write([]byte(`{"error":"bad vultr-secret"}`))
	})
	const creds = `{"apiKey":"vultr-secret"}`
	_, err := vultrExecute(executor, "vultr.manage_instance_power", map[string]any{"instanceId": "i1", "operation": "destroy"}, creds)
	providertest.AssertRuntimeCode(t, err, "invalid_input")
	_, err = vultrExecute(executor, "vultr.list_regions", map[string]any{"perPage": float64(999)}, creds)
	providertest.AssertRuntimeCode(t, err, "invalid_input")
	_, err = vultrExecute(executor, "vultr.get_account", nil, `{}`)
	providertest.AssertRuntimeCode(t, err, "connection_credential_invalid")
	_, err = vultrExecute(executor, "vultr.get_account", nil, creds)
	providertest.RequireRuntimeStatus(t, err, "provider_error", http.StatusBadGateway)
	if strings.Contains(err.Error(), "vultr-secret") {
		t.Fatalf("credential leaked in %v", err)
	}
}
