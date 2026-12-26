package devtools

import (
	"encoding/json"
	"io"
	"net/http"
	"strings"
	"testing"

	"app/services/contract"
	"app/services/providers/providertest"
)

const openstatusCredentials = `{"apiKey":"os-secret"}`

func newOpenstatusTestExecutor(t *testing.T, handler http.HandlerFunc) *openstatusExecutor {
	t.Helper()

	server := providertest.NewProviderTestServer(t, handler)
	executor := NewOpenstatusExecutor()
	executor.client = server.Client()
	executor.baseURL = server.URL

	return executor
}

func TestOpenstatusActions(t *testing.T) {
	t.Parallel()

	bodies := map[string]map[string]any{}
	executor := newOpenstatusTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodPost || r.Header.Get("x-openstatus-key") != "os-secret" {
			t.Errorf("bad request: %s %q", r.Method, r.Header.Get("x-openstatus-key"))
		}
		var body map[string]any
		_ = json.NewDecoder(r.Body).Decode(&body)
		bodies[r.URL.Path] = body
		switch r.URL.Path {
		case "/rpc/openstatus.monitor.v1.MonitorService/ListMonitors":
			_, _ = io.WriteString(w, `{"httpMonitors":[{"id":"m1"}],"tcpMonitors":[],"dnsMonitors":[],"totalSize":1}`)
		case "/rpc/openstatus.monitor.v1.MonitorService/GetMonitor":
			_, _ = io.WriteString(w, `{"monitor":{"id":"m1"}}`)
		case "/rpc/openstatus.monitor.v1.MonitorService/GetMonitorStatus":
			_, _ = io.WriteString(w, `{"id":"m1","regions":[]}`)
		case "/rpc/openstatus.monitor.v1.MonitorService/GetMonitorSummary":
			_, _ = io.WriteString(w, `{"availability":99.9}`)
		case "/rpc/openstatus.monitor.v1.MonitorService/ListMonitorHTTPResponseLogs":
			_, _ = io.WriteString(w, `{"logs":[{"status":200}],"pagination":{"next":null}}`)
		case "/rpc/openstatus.monitor.v1.MonitorService/TriggerMonitor",
			"/rpc/openstatus.monitor.v1.MonitorService/DeleteMonitor":
			_, _ = io.WriteString(w, `{"success":true}`)
		case "/rpc/openstatus.monitor.v1.MonitorService/CreateHTTPMonitor",
			"/rpc/openstatus.monitor.v1.MonitorService/UpdateHTTPMonitor":
			_, _ = io.WriteString(w, `{"monitor":{"id":"m1","name":"Site"}}`)
		default:
			w.WriteHeader(http.StatusNotFound)
			_, _ = io.WriteString(w, `{"message":"missing"}`)
		}
	})

	cases := []struct {
		action string
		input  map[string]any
		method string
	}{
		{"openstatus.list_monitors", map[string]any{"limit": 10, "offset": 0}, "ListMonitors"},
		{"openstatus.get_monitor", map[string]any{"id": "m1"}, "GetMonitor"},
		{"openstatus.get_monitor_status", map[string]any{"id": "m1"}, "GetMonitorStatus"},
		{"openstatus.get_monitor_summary", map[string]any{"id": "m1", "timeRange": "24h"}, "GetMonitorSummary"},
		{"openstatus.list_http_response_logs", map[string]any{"id": "m1", "limit": 5}, "ListMonitorHTTPResponseLogs"},
		{"openstatus.trigger_monitor", map[string]any{"id": "m1"}, "TriggerMonitor"},
		{"openstatus.delete_monitor", map[string]any{"id": "m1"}, "DeleteMonitor"},
		{
			"openstatus.create_http_monitor",
			map[string]any{"name": "Site", "url": "https://example.com", "periodicity": "1m", "active": true},
			"CreateHTTPMonitor",
		},
		{"openstatus.update_http_monitor", map[string]any{"id": "m1", "name": "Site2"}, "UpdateHTTPMonitor"},
	}
	for _, tc := range cases {
		t.Run(tc.action, func(t *testing.T) {
			out, err := executor.Execute(t.Context(), contract.ExecuteRequest{
				ActionID: tc.action, Input: tc.input, Credentials: openstatusCredentials,
			})
			if err != nil || out == nil {
				t.Fatalf("%s: %v, out=%v", tc.action, err, out)
			}
			path := "/rpc/openstatus.monitor.v1.MonitorService/" + tc.method
			if bodies[path] == nil {
				t.Fatalf("%s did not call %s", tc.action, path)
			}
		})
	}
	if bodies["/rpc/openstatus.monitor.v1.MonitorService/CreateHTTPMonitor"]["monitor"].(map[string]any)["name"] != "Site" {
		t.Fatalf("create body = %v", bodies["/rpc/openstatus.monitor.v1.MonitorService/CreateHTTPMonitor"])
	}
}

func TestOpenstatusValidationAndErrors(t *testing.T) {
	t.Parallel()

	executor := newOpenstatusTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusUnauthorized)
		_, _ = w.Write([]byte(`{"message":"os-secret rejected"}`))
	})

	for _, tc := range []struct {
		action string
		input  map[string]any
	}{
		{"openstatus.get_monitor", map[string]any{}},
		{"openstatus.delete_monitor", map[string]any{}},
		{"openstatus.create_http_monitor", map[string]any{"name": "Site"}},
		{"openstatus.update_http_monitor", map[string]any{"name": "Site"}},
	} {
		_, err := executor.Execute(t.Context(), contract.ExecuteRequest{
			ActionID: tc.action, Input: tc.input, Credentials: openstatusCredentials,
		})
		providertest.AssertRuntimeCode(t, err, contract.ErrInvalidInput.Code)
	}

	for _, bad := range []string{"", "not-json", `{"apiKey":""}`} {
		_, err := executor.Execute(t.Context(), contract.ExecuteRequest{
			ActionID: "openstatus.list_monitors", Credentials: bad,
		})
		providertest.AssertRuntimeCode(t, err, contract.ErrCredentialInvalid.Code)
	}

	_, err := executor.Execute(t.Context(), contract.ExecuteRequest{
		ActionID: "openstatus.list_monitors", Credentials: openstatusCredentials,
	})
	providertest.AssertRuntimeCode(t, err, "provider_error")
	if !strings.Contains(err.Error(), "[REDACTED]") || strings.Contains(err.Error(), "os-secret") {
		t.Fatalf("secret leaked: %v", err)
	}

	_, err = executor.Execute(t.Context(), contract.ExecuteRequest{
		ActionID: "openstatus.unknown", Credentials: openstatusCredentials,
	})
	providertest.AssertRuntimeCode(t, err, contract.ErrActionNotFound.Code)

	limited := newOpenstatusTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusTooManyRequests)
		_, _ = w.Write([]byte(`{"message":"slow down"}`))
	})
	_, err = limited.Execute(t.Context(), contract.ExecuteRequest{
		ActionID: "openstatus.list_monitors", Credentials: openstatusCredentials,
	})
	providertest.RequireRuntimeStatus(t, err, "rate_limited", http.StatusTooManyRequests)
}
