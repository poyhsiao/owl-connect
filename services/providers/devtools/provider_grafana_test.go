package devtools

import (
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"app/services/contract"
	"app/services/providers/providertest"
)

func newGrafanaTestExecutor(t *testing.T, handler http.HandlerFunc) (*grafanaExecutor, string) {
	t.Helper()
	server := httptest.NewTLSServer(handler)
	t.Cleanup(server.Close)
	executor := NewGrafanaExecutor()
	executor.client = server.Client()
	return executor, `{"apiKey":"test-key","baseUrl":"` + server.URL + `"}`
}

func TestGrafanaActions(t *testing.T) {
	t.Parallel()

	var gotAuth, gotMethod, gotPath, gotQuery, gotBody string
	executor, credentials := newGrafanaTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		gotAuth, gotMethod, gotPath, gotQuery = r.Header.Get("Authorization"), r.Method, r.URL.EscapedPath(), r.URL.RawQuery
		raw, _ := io.ReadAll(r.Body)
		gotBody = string(raw)
		switch {
		case r.URL.Path == "/apis/folder.grafana.app":
			_, _ = w.Write([]byte(`{"versions":[{"version":"v0alpha1"},{"version":"v1beta1"},{"version":"v1"}]}`))
		case r.URL.Path == "/apis/dashboard.grafana.app":
			_, _ = w.Write([]byte(`{"versions":[{"version":"v1beta1"}]}`))
		case strings.HasSuffix(r.URL.Path, "/folders"):
			_, _ = w.Write([]byte(`{"items":[{"metadata":{"name":"f1"},"spec":{"title":"Ops"}}],"metadata":{"continue":"next"}}`))
		case strings.HasSuffix(r.URL.Path, "/dashboards"):
			_, _ = w.Write([]byte(`{"metadata":{"name":"d1","annotations":{"grafana.app/folder":"f1"}},"spec":{"title":"Overview"}}`))
		case r.URL.Path == "/api/search":
			_, _ = w.Write([]byte(`[{"uid":"d1","title":"Overview","id":1,"isStarred":true}]`))
		case r.URL.Path == "/api/datasources":
			_, _ = w.Write([]byte(`[{"uid":"ds1","name":"Prom","type":"prometheus"}]`))
		default:
			_, _ = w.Write([]byte(`{"ok":true}`))
		}
	})

	folders, err := executor.Execute(devtoolsAllowPrivateContext(), contract.ExecuteRequest{
		ActionID:    "grafana.list_folders",
		Input:       map[string]any{"limit": float64(5), "continueToken": "tok"},
		Credentials: credentials,
	})
	if err != nil {
		t.Fatalf("list_folders: %v", err)
	}
	if gotAuth != "Bearer test-key" || gotMethod != http.MethodGet ||
		gotPath != "/apis/folder.grafana.app/v1/namespaces/default/folders" || gotQuery != "continue=tok&limit=5" {
		t.Fatalf("auth=%q method=%q path=%q query=%q", gotAuth, gotMethod, gotPath, gotQuery)
	}
	if folders.(map[string]any)["continueToken"] != "next" {
		t.Fatalf("folders = %#v", folders)
	}

	_, err = executor.Execute(devtoolsAllowPrivateContext(), contract.ExecuteRequest{
		ActionID:    "grafana.create_dashboard",
		Input:       map[string]any{"spec": map[string]any{"title": "Overview"}, "folderUid": "f1", "namespace": "my org"},
		Credentials: credentials,
	})
	if err != nil {
		t.Fatalf("create_dashboard: %v", err)
	}
	if gotMethod != http.MethodPost || gotPath != "/apis/dashboard.grafana.app/v1beta1/namespaces/my%20org/dashboards" {
		t.Fatalf("method=%q path=%q", gotMethod, gotPath)
	}
	if gotBody != `{"metadata":{"annotations":{"grafana.app/folder":"f1"}},"spec":{"title":"Overview"}}` {
		t.Fatalf("body = %s", gotBody)
	}

	_, err = executor.Execute(devtoolsAllowPrivateContext(), contract.ExecuteRequest{
		ActionID:    "grafana.search_dashboards",
		Input:       map[string]any{"tags": []any{"prod", "ops"}, "starred": true, "type": "dash-db"},
		Credentials: credentials,
	})
	if err != nil {
		t.Fatalf("search_dashboards: %v", err)
	}
	if gotPath != "/api/search" || !strings.Contains(gotQuery, "tag=prod") || !strings.Contains(gotQuery, "tag=ops") ||
		!strings.Contains(gotQuery, "starred=true") || !strings.Contains(gotQuery, "type=dash-db") {
		t.Fatalf("path=%q query=%q", gotPath, gotQuery)
	}

	_, err = executor.Execute(devtoolsAllowPrivateContext(), contract.ExecuteRequest{
		ActionID:    "grafana.create_data_source",
		Input:       map[string]any{"dataSource": map[string]any{"name": "Prom", "type": "prometheus"}},
		Credentials: credentials,
	})
	if err != nil {
		t.Fatalf("create_data_source: %v", err)
	}
	if gotPath != "/api/datasources" || gotMethod != http.MethodPost ||
		gotBody != `{"name":"Prom","type":"prometheus"}` {
		t.Fatalf("method=%q path=%q body=%s", gotMethod, gotPath, gotBody)
	}
}

func TestGrafanaValidationCredentialAndUpstreamError(t *testing.T) {
	t.Parallel()
	executor, credentials := newGrafanaTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusUnauthorized)
		_, _ = w.Write([]byte(`{"message":"bad key test-key"}`))
	})
	_, err := executor.Execute(devtoolsAllowPrivateContext(), contract.ExecuteRequest{
		ActionID: "grafana.list_data_sources", Credentials: credentials,
	})
	providertest.RequireRuntimeStatus(t, err, "provider_error", http.StatusBadGateway)
	if !strings.Contains(err.Error(), "[REDACTED]") || strings.Contains(err.Error(), "test-key") {
		t.Fatalf("message = %q", err.Error())
	}
	for _, tc := range []struct {
		action string
		input  map[string]any
	}{
		{"grafana.get_folder", map[string]any{"uid": " "}},
		{"grafana.create_folder", map[string]any{}},
		{"grafana.create_dashboard", map[string]any{}},
		{"grafana.create_data_source", map[string]any{}},
	} {
		_, err := executor.Execute(devtoolsAllowPrivateContext(), contract.ExecuteRequest{ActionID: tc.action, Input: tc.input, Credentials: credentials})
		providertest.AssertRuntimeCode(t, err, "invalid_input")
	}
	for _, creds := range []string{"", "not json", `{"apiKey":" "}`, `{"apiKey":"test-key"}`} {
		_, err := executor.Execute(devtoolsAllowPrivateContext(), contract.ExecuteRequest{ActionID: "grafana.list_data_sources", Credentials: creds})
		providertest.AssertRuntimeCode(t, err, "connection_credential_invalid")
	}
	_, err = executor.Execute(devtoolsAllowPrivateContext(), contract.ExecuteRequest{ActionID: "grafana.nope"})
	providertest.AssertRuntimeCode(t, err, "action_not_found")
}
