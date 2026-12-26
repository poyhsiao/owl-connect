package security

import (
	"context"
	"net/http"
	"strings"
	"testing"

	"app/models"
	"app/services/contract"
	"app/services/providers"
	"app/services/providers/providertest"
)

const piHoleTestCredentials = `{"apiKey":"piholesecret","baseUrl":"http://pi.hole.local"}`

func newPiHoleTestExecutor(t *testing.T, handler http.HandlerFunc, upload providers.TransitUploader, read providers.TransitReader) *piHoleExecutor {
	t.Helper()
	server := providertest.NewProviderTestServer(t, handler)
	executor := NewPiHoleExecutor(upload, read)
	executor.client = server.Client()
	// Resolve credential baseUrl to the fake server by injecting a test credential.
	return executor
}

func piHoleTestServerExecutor(t *testing.T, handler http.HandlerFunc, upload providers.TransitUploader, read providers.TransitReader) (*piHoleExecutor, string) {
	t.Helper()
	server := providertest.NewProviderTestServer(t, func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/api/auth" && r.Method == http.MethodPost {
			_, _ = w.Write([]byte(`{"session":{"valid":true,"sid":"sid-1","validity":300}}`))
			return
		}
		handler(w, r)
	})
	executor := NewPiHoleExecutor(upload, read)
	executor.client = server.Client()
	return executor, `{"apiKey":"piholesecret","baseUrl":"` + server.URL + `"}`
}

func TestPiHoleActions(t *testing.T) {
	t.Parallel()

	upload := func(_ context.Context, _ *models.RuntimeToken, name string, body []byte, _ string) (*models.FileRecord, error) {
		if name != "teleporter.zip" || string(body) != "zip-bytes" {
			t.Errorf("upload = %s %q", name, body)
		}
		return &models.FileRecord{ID: 5, Filename: name}, nil
	}
	read := func(_ context.Context, _ *models.RuntimeToken, id int64) (*models.FileRecord, []byte, error) {
		return &models.FileRecord{ID: id, Filename: "teleporter.zip"}, []byte("zip-bytes"), nil
	}
	var executor *piHoleExecutor
	var credentials string
	executor, credentials = piHoleTestServerExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("x-ftl-sid") != "sid-1" && r.URL.Path != "/api/auth" {
			t.Errorf("sid = %q", r.Header.Get("x-ftl-sid"))
		}
		switch {
		case r.URL.Path == "/api/stats/summary":
			_, _ = w.Write([]byte(`{"queries":10,"took":0.1}`))
		case r.URL.Path == "/api/dns/blocking" && r.Method == http.MethodGet:
			_, _ = w.Write([]byte(`{"blocking":"enabled","timer":null}`))
		case r.URL.Path == "/api/dns/blocking" && r.Method == http.MethodPost:
			_, _ = w.Write([]byte(`{"blocking":"disabled","timer":60}`))
		case r.URL.Path == "/api/action/gravity":
			_, _ = w.Write([]byte("[✓] done"))
		case r.URL.Path == "/api/teleporter" && r.Method == http.MethodGet:
			w.Header().Set("content-type", "application/zip")
			_, _ = w.Write([]byte("zip-bytes"))
		case r.URL.Path == "/api/teleporter" && r.Method == http.MethodPost:
			_, _ = w.Write([]byte(`{"files":["gravity.db"]}`))
		case r.URL.Path == "/api/groups" && r.Method == http.MethodGet:
			_, _ = w.Write([]byte(`{"groups":[{"name":"default","comment":"","enabled":true}]}`))
		case r.URL.Path == "/api/groups" && r.Method == http.MethodPost:
			_, _ = w.Write([]byte(`{"processed":{"success":[{"item":"team"}],"errors":[]}}`))
		case r.URL.Path == "/api/groups/team":
			_, _ = w.Write([]byte(`{"processed":{"success":[],"errors":[]}}`))
		case r.URL.Path == "/api/groups:batchDelete":
			_, _ = w.Write([]byte(`{"processed":{"success":[],"errors":[]}}`))
		default:
			_, _ = w.Write([]byte(`{"status":"ok","queries":[],"domains":[],"clients":[],"lists":[],"groups":[],"history":[],"config":{},"leases":[],"devices":[],"search":{},"types":{},"upstreams":[],"blocked":[],"files":[]}`))
		}
	}, upload, read)

	cases := []struct {
		name, action string
		input        map[string]any
	}{
		{"overview", "pi_hole.get_overview", nil},
		{"blocking status", "pi_hole.get_dns_blocking_status", nil},
		{"set blocking", "pi_hole.set_dns_blocking", map[string]any{"blocking": false, "timer": 60}},
		{"queries", "pi_hole.get_queries", map[string]any{"domain": "example.com"}},
		{"query types", "pi_hole.get_query_types", nil},
		{"top domains", "pi_hole.get_top_domains", map[string]any{"count": 5}},
		{"top clients", "pi_hole.get_top_clients", nil},
		{"recent blocked", "pi_hole.get_recent_blocked", nil},
		{"upstreams", "pi_hole.get_upstreams", nil},
		{"history", "pi_hole.get_history", nil},
		{"search domain", "pi_hole.search_domain", map[string]any{"domain": "example.com"}},
		{"get config", "pi_hole.get_config", nil},
		{"update config", "pi_hole.update_config", map[string]any{"config": map[string]any{"dns": map[string]any{"upstreams": []any{}}}}},
		{"run gravity", "pi_hole.run_gravity", nil},
		{"restart dns", "pi_hole.restart_dns", nil},
		{"flush logs", "pi_hole.flush_dns_logs", nil},
		{"export backup", "pi_hole.export_backup", nil},
		{"list groups", "pi_hole.list_groups", nil},
		{"create group", "pi_hole.create_group", map[string]any{"name": "team"}},
		{"update group", "pi_hole.update_group", map[string]any{"name": "default", "comment": "updated"}},
		{"delete group", "pi_hole.delete_group", map[string]any{"name": "team"}},
		{"batch delete groups", "pi_hole.batch_delete_groups", map[string]any{"items": []any{"team"}}},
		{"list lists", "pi_hole.list_lists", nil},
		{"create list", "pi_hole.create_list", map[string]any{"address": "https://list", "type": "block"}},
		{"delete list", "pi_hole.delete_list", map[string]any{"address": "https://list", "type": "block"}},
		{"list domains", "pi_hole.list_domains", map[string]any{"type": "allow", "kind": "exact"}},
		{"add domain", "pi_hole.add_domain", map[string]any{"domain": "a.com", "type": "allow", "kind": "exact"}},
		{"delete domain", "pi_hole.delete_domain", map[string]any{"domain": "a.com", "type": "allow", "kind": "exact"}},
		{"list clients", "pi_hole.list_clients", nil},
		{"create client", "pi_hole.create_client", map[string]any{"client": "10.0.0.1"}},
		{"delete client", "pi_hole.delete_client", map[string]any{"client": "10.0.0.1"}},
		{"batch delete clients", "pi_hole.batch_delete_clients", map[string]any{"items": []any{"10.0.0.1"}}},
		{"batch delete lists", "pi_hole.batch_delete_lists", map[string]any{"items": []any{map[string]any{"address": "https://list", "type": "block"}}}},
		{"batch delete domains", "pi_hole.batch_delete_domains", map[string]any{"items": []any{map[string]any{"domain": "a.com", "type": "allow", "kind": "exact"}}}},
		{"dhcp leases", "pi_hole.get_dhcp_leases", nil},
		{"network devices", "pi_hole.get_network_devices", nil},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			_, err := executor.Execute(context.Background(), contract.ExecuteRequest{
				ActionID: tc.action, Credentials: credentials, Input: tc.input,
			})
			if err != nil {
				t.Fatalf("Execute(%s) error = %v", tc.action, err)
			}
		})
	}

	token := &models.RuntimeToken{}
	importResult, err := executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID: "pi_hole.import_backup", Credentials: credentials, Token: token,
		Input: map[string]any{"file": map[string]any{"fileId": "7"}},
	})
	if err != nil || importResult.(map[string]any)["files"] == nil {
		t.Fatalf("import_backup = %v, err = %v", importResult, err)
	}
}

func TestPiHoleValidationAndErrors(t *testing.T) {
	t.Parallel()

	executor, credentials := piHoleTestServerExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusForbidden)
		_, _ = w.Write([]byte(`{"error":{"message":"bad piholesecret"}}`))
	}, nil, nil)

	_, err := executor.Execute(context.Background(), contract.ExecuteRequest{ActionID: "pi_hole.get_overview", Credentials: `bad`})
	providertest.AssertRuntimeCode(t, err, contract.ErrCredentialInvalid.Code)

	_, err = executor.Execute(context.Background(), contract.ExecuteRequest{ActionID: "pi_hole.set_dns_blocking", Credentials: credentials})
	providertest.AssertRuntimeCode(t, err, contract.ErrInvalidInput.Code)

	_, err = executor.Execute(context.Background(), contract.ExecuteRequest{ActionID: "pi_hole.get_overview", Credentials: `{"apiKey":"piholesecret"}`})
	providertest.AssertRuntimeCode(t, err, contract.ErrCredentialInvalid.Code)

	_, err = executor.Execute(context.Background(), contract.ExecuteRequest{ActionID: "pi_hole.unknown", Credentials: credentials})
	providertest.AssertRuntimeCode(t, err, contract.ErrActionNotFound.Code)

	_, err = executor.Execute(context.Background(), contract.ExecuteRequest{ActionID: "pi_hole.get_overview", Credentials: credentials})
	providertest.AssertRuntimeCode(t, err, contract.ErrCredentialInvalid.Code)
	if strings.Contains(err.Error(), "piholesecret") {
		t.Fatalf("secret leaked: %v", err)
	}
}
