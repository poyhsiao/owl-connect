package security

import (
	"context"
	"io"
	"net/http"
	"net/url"
	"testing"

	"app/services/contract"
	"app/services/providers/providertest"
)

const ciscoMerakiTestCredentials = `{"apiKey":"test-key"}`

func newCiscoMerakiTestExecutor(t *testing.T, handler http.HandlerFunc) *ciscoMerakiExecutor {
	t.Helper()

	server := providertest.NewProviderTestServer(t, handler)
	executor := NewCiscoMerakiExecutor()
	executor.client, executor.baseURL = server.Client(), server.URL

	return executor
}

func TestCiscoMerakiListOrganizations(t *testing.T) {
	t.Parallel()

	var gotKey string
	executor := newCiscoMerakiTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		gotKey = r.Header.Get("X-Cisco-Meraki-API-Key")
		if r.URL.Path != "/organizations" || r.URL.Query().Get("perPage") != "3" {
			t.Errorf("request = %s?%s", r.URL.Path, r.URL.RawQuery)
		}
		w.Header().Set("link", `<https://api.meraki.com/api/v1/organizations?startingAfter=2>; rel="next"`)
		_, _ = io.WriteString(w, `[{"id":"1","name":"Acme"}]`)
	})

	out, err := executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID:    "cisco_meraki.list_organizations",
		Input:       map[string]any{"perPage": float64(3)},
		Credentials: ciscoMerakiTestCredentials,
	})
	if err != nil {
		t.Fatalf("list_organizations: %v", err)
	}
	if gotKey != "test-key" {
		t.Errorf("key = %q", gotKey)
	}
	payload := out.(map[string]any)
	if payload["link"] != `<https://api.meraki.com/api/v1/organizations?startingAfter=2>; rel="next"` {
		t.Fatalf("link = %#v", payload["link"])
	}
	organizations := payload["organizations"].([]any)
	if len(organizations) != 1 || organizations[0].(map[string]any)["name"] != "Acme" {
		t.Fatalf("organizations = %#v", organizations)
	}
}

func TestCiscoMerakiListNetworksFilters(t *testing.T) {
	t.Parallel()

	var gotQuery url.Values
	executor := newCiscoMerakiTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		gotQuery = r.URL.Query()
		if r.URL.Path != "/organizations/org-1/networks" {
			t.Errorf("path = %q", r.URL.Path)
		}
		_, _ = io.WriteString(w, `[]`)
	})

	out, err := executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID: "cisco_meraki.list_organization_networks",
		Input: map[string]any{
			"organizationId": "org-1",
			"tags":           []any{"a", "b"},
			"productTypes":   []any{"switch"},
			"perPage":        float64(10),
		},
		Credentials: ciscoMerakiTestCredentials,
	})
	if err != nil {
		t.Fatalf("list_organization_networks: %v", err)
	}
	if got := gotQuery["tags"]; len(got) != 2 || got[0] != "a" || got[1] != "b" {
		t.Errorf("tags = %v", got)
	}
	if gotQuery.Get("productTypes") != "switch" || gotQuery.Get("perPage") != "10" {
		t.Errorf("query = %v", gotQuery)
	}
	if gotQuery.Has("organizationId") {
		t.Errorf("organizationId should be omitted from the query")
	}
	if out.(map[string]any)["link"] != nil {
		t.Fatalf("link = %#v", out.(map[string]any)["link"])
	}
}

func TestCiscoMerakiGetDevice(t *testing.T) {
	t.Parallel()

	executor := newCiscoMerakiTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		if r.URL.EscapedPath() != "/devices/Q2XX-AAAA-BBBB" {
			t.Errorf("path = %q", r.URL.EscapedPath())
		}
		_, _ = io.WriteString(w, `{"serial":"Q2XX-AAAA-BBBB","name":"office"}`)
	})

	out, err := executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID:    "cisco_meraki.get_device",
		Input:       map[string]any{"serial": "Q2XX-AAAA-BBBB"},
		Credentials: ciscoMerakiTestCredentials,
	})
	if err != nil {
		t.Fatalf("get_device: %v", err)
	}
	if out.(map[string]any)["device"].(map[string]any)["name"] != "office" {
		t.Fatalf("payload = %#v", out)
	}
}

func TestCiscoMerakiInputErrors(t *testing.T) {
	t.Parallel()

	executor := newCiscoMerakiTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		t.Errorf("unexpected request %s", r.URL.Path)
	})

	for _, test := range []struct {
		name   string
		action string
		input  map[string]any
	}{
		{"missing organization", "cisco_meraki.list_organization_networks", map[string]any{}},
		{"missing serial", "cisco_meraki.get_device", map[string]any{}},
	} {
		t.Run(test.name, func(t *testing.T) {
			t.Parallel()
			_, err := executor.Execute(context.Background(), contract.ExecuteRequest{
				ActionID: test.action, Input: test.input, Credentials: ciscoMerakiTestCredentials,
			})
			providertest.RequireRuntimeStatus(t, err, "invalid_input", http.StatusUnprocessableEntity)
		})
	}
}

func TestCiscoMerakiUpstreamError(t *testing.T) {
	t.Parallel()

	executor := newCiscoMerakiTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusInternalServerError)
		_, _ = io.WriteString(w, `{"errors":["boom test-key"]}`)
	})

	_, err := executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID:    "cisco_meraki.list_organizations",
		Credentials: ciscoMerakiTestCredentials,
	})
	providertest.RequireRuntimeStatus(t, err, "provider_error", http.StatusBadGateway)
	if got := err.Error(); got != "boom [REDACTED]" {
		t.Fatalf("message = %q", got)
	}
}

func TestCiscoMerakiCredentialErrors(t *testing.T) {
	t.Parallel()

	executor := newCiscoMerakiTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		t.Errorf("unexpected request %s", r.URL.Path)
	})

	for _, credentials := range []string{"", "not json", `{"apiKey":" "}`} {
		_, err := executor.Execute(context.Background(), contract.ExecuteRequest{
			ActionID: "cisco_meraki.list_organizations", Credentials: credentials,
		})
		providertest.RequireRuntimeStatus(t, err, "connection_credential_invalid", http.StatusUnprocessableEntity)
	}
}

func TestCiscoMerakiUnknownAction(t *testing.T) {
	t.Parallel()

	executor := NewCiscoMerakiExecutor()
	_, err := executor.Execute(context.Background(), contract.ExecuteRequest{ActionID: "cisco_meraki.nope"})
	providertest.AssertRuntimeCode(t, err, "action_not_found")
}
