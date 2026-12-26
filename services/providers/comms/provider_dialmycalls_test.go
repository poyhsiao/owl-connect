package comms

import (
	"context"
	"io"
	"net/http"
	"strings"
	"testing"

	"app/services/contract"
	"app/services/providers/providertest"
)

const dialmycallsTestCredentials = `{"apiKey":"dmc-secret"}`

func newDialmycallsTestExecutor(t *testing.T, handler http.HandlerFunc) *dialmycallsExecutor {
	t.Helper()

	server := providertest.NewProviderTestServer(t, handler)
	return &dialmycallsExecutor{client: server.Client(), baseURL: server.URL + "/2.0"}
}

func TestDialmycallsActions(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name      string
		action    string
		input     map[string]any
		method    string
		path      string
		wantQuery string
		wantBody  string
	}{
		{"get_account", "dialmycalls.get_account", map[string]any{}, http.MethodGet, "/account", "", ""},
		{"create_contact", "dialmycalls.create_contact", map[string]any{"phone": "5551234"}, http.MethodPost, "/contact", "", `"phone":"5551234"`},
		{"get_contact", "dialmycalls.get_contact", map[string]any{"contact_id": "c/1"}, http.MethodGet, "/contact/c%2F1", "", ""},
		{"update_contact", "dialmycalls.update_contact", map[string]any{"contact_id": "c1", "phone": "555"}, http.MethodPut, "/contact/c1", "", `"phone":"555"`},
		{"delete_contact", "dialmycalls.delete_contact", map[string]any{"contact_id": "c1"}, http.MethodDelete, "/contact/c1", "", ""},
		{"list_contacts", "dialmycalls.list_contacts", map[string]any{"range_start": 1, "range_end": 50}, http.MethodGet, "/contacts", "", ""},
		{"list_group_contacts", "dialmycalls.list_group_contacts", map[string]any{"group_id": "g1"}, http.MethodGet, "/contacts/g1", "", ""},
		{"create_group", "dialmycalls.create_group", map[string]any{"name": "VIP"}, http.MethodPost, "/group", "", `"name":"VIP"`},
		{"get_group", "dialmycalls.get_group", map[string]any{"group_id": "g1"}, http.MethodGet, "/group/g1", "", ""},
		{"update_group", "dialmycalls.update_group", map[string]any{"group_id": "g1", "name": "VIP2"}, http.MethodPut, "/group/g1", "", `"name":"VIP2"`},
		{"delete_group", "dialmycalls.delete_group", map[string]any{"group_id": "g1"}, http.MethodDelete, "/group/g1", "", ""},
		{"list_groups", "dialmycalls.list_groups", map[string]any{}, http.MethodGet, "/groups", "", ""},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			t.Parallel()

			executor := newDialmycallsTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
				if got := strings.TrimPrefix(r.URL.EscapedPath(), "/2.0"); r.Method != test.method || got != test.path {
					t.Errorf("request = %s %s, want %s %s", r.Method, got, test.method, test.path)
				}
				if got := r.Header.Get("Authorization"); got != "Basic ZG1jLXNlY3JldDo=" {
					t.Errorf("Authorization = %q", got)
				}
				body, _ := io.ReadAll(r.Body)
				if test.wantBody != "" && !strings.Contains(string(body), test.wantBody) {
					t.Errorf("body = %s, want %q", body, test.wantBody)
				}
				_, _ = io.WriteString(w, `{"meta":{"status":200,"result":"success"},"results":{"ok":true}}`)
			})
			out, err := executor.Execute(context.Background(), contract.ExecuteRequest{
				ActionID: test.action, Credentials: dialmycallsTestCredentials, Input: test.input,
			})
			if err != nil {
				t.Fatalf("%s: %v", test.action, err)
			}
			record := out.(map[string]any)
			if record["meta"] == nil || record["results"] == nil {
				t.Errorf("output = %#v", out)
			}
		})
	}
}

func TestDialmycallsValidationCredentialAndUpstreamErrors(t *testing.T) {
	t.Parallel()

	executor := newDialmycallsTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusBadRequest)
		_, _ = io.WriteString(w, `{"meta":{"status":400,"result":"failure"},"results":{"error":{"message":"bad dmc-secret"}}}`)
	})
	_, err := executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID: "dialmycalls.get_account", Credentials: dialmycallsTestCredentials,
	})
	providertest.RequireRuntimeStatus(t, err, "provider_error", http.StatusBadRequest)
	if strings.Contains(err.Error(), "dmc-secret") {
		t.Errorf("secret leaked: %v", err)
	}

	for _, test := range []struct {
		action string
		input  map[string]any
	}{
		{"dialmycalls.create_contact", map[string]any{}},
		{"dialmycalls.get_group", map[string]any{}},
		{"dialmycalls.list_contacts", map[string]any{"range_start": 1, "range_end": 200}},
		{"dialmycalls.list_contacts", map[string]any{"range_start": 10, "range_end": 5}},
	} {
		_, err := executor.Execute(context.Background(), contract.ExecuteRequest{
			ActionID: test.action, Credentials: dialmycallsTestCredentials, Input: test.input,
		})
		providertest.AssertRuntimeCode(t, err, contract.ErrInvalidInput.Code)
	}

	_, err = executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID: "dialmycalls.get_account", Credentials: "",
	})
	providertest.AssertRuntimeCode(t, err, contract.ErrCredentialInvalid.Code)
}
