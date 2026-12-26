package devtools

import (
	"context"
	"io"
	"net/http"
	"strings"
	"testing"

	"app/services/contract"
	"app/services/providers/providertest"
)

const digitalOceanTestCredentials = `{"apiKey":"do-secret"}`

func newDigitalOceanTestExecutor(t *testing.T, handler http.HandlerFunc) *digitalOceanExecutor {
	t.Helper()

	server := providertest.NewProviderTestServer(t, handler)
	return &digitalOceanExecutor{client: server.Client(), baseURL: server.URL}
}

func TestDigitalOceanActions(t *testing.T) {
	t.Parallel()

	tests := []struct {
		action    string
		method    string
		path      string
		input     map[string]any
		wantQuery string
		wantBody  string
		wantKey   string
	}{
		{"digital_ocean.get_account", http.MethodGet, "/account", map[string]any{}, "", "", "account"},
		{"digital_ocean.list_droplets", http.MethodGet, "/droplets", map[string]any{"perPage": 20}, "per_page=20", "", "droplets"},
		{"digital_ocean.get_droplet", http.MethodGet, "/droplets/12", map[string]any{"dropletId": 12}, "", "", "droplet"},
		{"digital_ocean.manage_droplet_lifecycle", http.MethodPost, "/droplets/12/actions", map[string]any{"dropletId": 12, "type": "power_off"}, "", `"type":"power_off"`, "action"},
		{"digital_ocean.list_apps", http.MethodGet, "/apps", map[string]any{}, "", "", "apps"},
		{"digital_ocean.list_databases", http.MethodGet, "/databases", map[string]any{}, "", "", "databases"},
		{"digital_ocean.list_firewalls", http.MethodGet, "/firewalls", map[string]any{}, "", "", "firewalls"},
		{"digital_ocean.list_load_balancers", http.MethodGet, "/load_balancers", map[string]any{}, "", "", "loadBalancers"},
		{"digital_ocean.list_domains", http.MethodGet, "/domains", map[string]any{}, "", "", "domains"},
		{"digital_ocean.list_domain_records", http.MethodGet, "/domains/example.com/records", map[string]any{"domainName": "example.com"}, "", "", "domainRecords"},
		{"digital_ocean.list_vpcs", http.MethodGet, "/vpcs", map[string]any{}, "", "", "vpcs"},
	}
	for _, test := range tests {
		t.Run(test.action, func(t *testing.T) {
			t.Parallel()

			executor := newDigitalOceanTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
				if r.Method != test.method || r.URL.Path != test.path {
					t.Errorf("request = %s %s, want %s %s", r.Method, r.URL.Path, test.method, test.path)
				}
				if got := r.URL.RawQuery; got != test.wantQuery {
					t.Errorf("query = %q, want %q", got, test.wantQuery)
				}
				if got := r.Header.Get("Authorization"); got != "Bearer do-secret" {
					t.Errorf("Authorization = %q", got)
				}
				body, _ := io.ReadAll(r.Body)
				if test.wantBody != "" && !strings.Contains(string(body), test.wantBody) {
					t.Errorf("body = %s, want %q", body, test.wantBody)
				}
				_, _ = io.WriteString(w, `{"account":{"email":"a@b.c"},"droplets":[{"id":12}],"droplet":{"id":12},"action":{"id":1},"apps":[],"databases":[],"firewalls":[],"load_balancers":[],"domains":[],"domain_records":[],"vpcs":[]}`)
			})
			out, err := executor.Execute(context.Background(), contract.ExecuteRequest{
				ActionID: test.action, Credentials: digitalOceanTestCredentials, Input: test.input,
			})
			if err != nil {
				t.Fatalf("%s: %v", test.action, err)
			}
			if _, ok := out.(map[string]any)[test.wantKey]; !ok {
				t.Errorf("output = %#v, want key %q", out, test.wantKey)
			}
		})
	}
}

func TestDigitalOceanValidationCredentialAndUpstreamErrors(t *testing.T) {
	t.Parallel()

	executor := newDigitalOceanTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusUnauthorized)
		_, _ = io.WriteString(w, `{"message":"bad do-secret"}`)
	})
	_, err := executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID: "digital_ocean.get_account", Credentials: digitalOceanTestCredentials,
	})
	providertest.RequireRuntimeStatus(t, err, "provider_error", http.StatusBadGateway)
	if strings.Contains(err.Error(), "do-secret") {
		t.Errorf("secret leaked: %v", err)
	}

	for _, test := range []struct {
		action string
		input  map[string]any
	}{
		{"digital_ocean.get_droplet", map[string]any{"dropletId": 0}},
		{"digital_ocean.manage_droplet_lifecycle", map[string]any{"dropletId": 1}},
		{"digital_ocean.list_droplets", map[string]any{"perPage": 500}},
		{"digital_ocean.list_domain_records", map[string]any{}},
	} {
		_, err := executor.Execute(context.Background(), contract.ExecuteRequest{
			ActionID: test.action, Credentials: digitalOceanTestCredentials, Input: test.input,
		})
		providertest.AssertRuntimeCode(t, err, contract.ErrInvalidInput.Code)
	}

	_, err = executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID: "digital_ocean.get_account", Credentials: `{}`,
	})
	providertest.AssertRuntimeCode(t, err, contract.ErrCredentialInvalid.Code)
}
