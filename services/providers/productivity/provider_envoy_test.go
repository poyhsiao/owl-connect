package productivity

import (
	"context"
	"io"
	"net/http"
	"strings"
	"testing"

	"app/services/contract"
	"app/services/providers/providertest"
)

func newEnvoyTestExecutor(t *testing.T, handler http.HandlerFunc) *envoyExecutor {
	t.Helper()

	server := providertest.NewProviderTestServer(t, handler)
	executor := NewEnvoyExecutor()
	executor.baseURL = server.URL

	return executor
}

func TestEnvoyActions(t *testing.T) {
	t.Parallel()

	var apiKey, invitesQuery string
	var paths []string
	executor := newEnvoyTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		apiKey = r.Header.Get("x-api-key")
		paths = append(paths, r.URL.Path)
		if r.URL.Path == "/v1/invites" {
			invitesQuery = r.URL.RawQuery
		}
		segments := strings.Split(strings.Trim(r.URL.Path, "/"), "/")
		last := segments[len(segments)-1]
		switch last {
		case "locations", "employees", "flows", "invites":
			_, _ = io.WriteString(w, `{"data":[{"id":"1"}],"meta":{"total":1}}`)
		default:
			_, _ = io.WriteString(w, `{"data":{"id":"1"},"meta":{}}`)
		}
	})

	credentials := `{"apiKey":"s3cr3t-key"}`
	cases := []struct {
		action string
		input  map[string]any
	}{
		{"envoy.list_locations", map[string]any{"enabled": true, "page": 1}},
		{"envoy.get_location", map[string]any{"id": "loc1"}},
		{"envoy.list_employees", map[string]any{"email": "a@example.com"}},
		{"envoy.get_employee", map[string]any{"id": "emp1"}},
		{"envoy.list_flows", map[string]any{"locationIds": []any{"a", "b"}}},
		{"envoy.get_flow", map[string]any{"id": "flow1"}},
		{"envoy.list_invites", map[string]any{"ids": []any{"i1", "i2"}, "perPage": 5}},
		{"envoy.get_invite", map[string]any{"id": "inv1"}},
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
	if apiKey != "s3cr3t-key" || len(paths) != 8 || paths[0] != "/rest/v1/locations" || !strings.Contains(invitesQuery, "ids=i1%2Ci2") {
		t.Fatalf("apiKey=%q paths=%v query=%q", apiKey, paths, invitesQuery)
	}
}

func TestEnvoyValidationAndErrors(t *testing.T) {
	t.Parallel()

	executor := newEnvoyTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusUnauthorized)
		_, _ = io.WriteString(w, `{"message":"s3cr3t-key denied"}`)
	})
	credentials := `{"apiKey":"s3cr3t-key"}`

	for _, tc := range []struct {
		action string
		input  map[string]any
	}{
		{"envoy.get_location", nil},
		{"envoy.get_employee", nil},
		{"envoy.unknown", nil},
	} {
		expect := "invalid_input"
		if tc.action == "envoy.unknown" {
			expect = "action_not_found"
		}
		_, err := executor.Execute(context.Background(), contract.ExecuteRequest{
			ActionID: tc.action, Credentials: credentials, Input: tc.input,
		})
		providertest.AssertRuntimeCode(t, err, expect)
	}
	for _, invalid := range []string{"", "not-json", `{"apiKey":""}`} {
		_, err := executor.Execute(context.Background(), contract.ExecuteRequest{
			ActionID: "envoy.list_locations", Credentials: invalid,
		})
		providertest.AssertRuntimeCode(t, err, "connection_credential_invalid")
	}
	_, err := executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID: "envoy.list_locations", Credentials: credentials,
	})
	providertest.RequireRuntimeStatus(t, err, "provider_error", 502)
	if strings.Contains(err.Error(), "s3cr3t-key") {
		t.Fatalf("secret leaked: %v", err)
	}
}

func TestEnvoyProxy(t *testing.T) {
	t.Parallel()

	server := providertest.NewProviderTestServer(t, func(w http.ResponseWriter, r *http.Request) {
		_, _ = io.WriteString(w, `{"key":"s3cr3t-key"}`)
	})
	proxy := NewEnvoyProxy()
	proxy.baseURL = strings.Replace(server.URL, "127.0.0.1", "localhost", 1)
	proxy.forward.Resolve = providertest.PublicResolve

	response, err := proxy.Proxy(providertest.ProxyTestContext(t), contract.ProxyRequest{
		Method: http.MethodGet, Path: "/v1/employees",
		Credentials: `{"apiKey":"s3cr3t-key","baseUrl":"` + strings.Replace(server.URL, "127.0.0.1", "localhost", 1) + `"}`,
	})
	if err != nil {
		t.Fatalf("proxy: %v", err)
	}
	if strings.Contains(string(response.Body), "s3cr3t-key") {
		t.Fatalf("proxy leaked key: %s", response.Body)
	}
}
