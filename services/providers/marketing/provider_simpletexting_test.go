package marketing

import (
	"context"
	"encoding/json"
	"net/http"
	"strings"
	"testing"

	"app/services/contract"
	"app/services/providers/providertest"
)

const simpletextingTestCredentials = `{"apiKey":"st-secret"}`

func newSimpletextingTestExecutor(t *testing.T, handler http.HandlerFunc) *simpletextingExecutor {
	t.Helper()
	server := providertest.NewProviderTestServer(t, handler)
	executor := NewSimpletextingExecutor()
	executor.client, executor.baseURL = server.Client(), server.URL
	return executor
}

func TestSimpletextingActions(t *testing.T) {
	t.Parallel()
	var gotMethod, gotPath, gotAuth, gotQuery, gotBody string
	executor := newSimpletextingTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		gotMethod, gotPath, gotAuth, gotQuery = r.Method, r.URL.Path, r.Header.Get("Authorization"), r.URL.RawQuery
		var body map[string]any
		_ = json.NewDecoder(r.Body).Decode(&body)
		raw, _ := json.Marshal(body)
		gotBody = string(raw)
		if strings.Contains(gotPath, "/contacts") && r.Method == http.MethodDelete && !strings.Contains(gotPath, "/contact-lists/") {
			w.WriteHeader(http.StatusNoContent)
			return
		}
		_, _ = w.Write([]byte(`{"email":"owner@example.com","contacts":[]}`))
	})

	for _, tc := range []struct {
		action, method, path string
		input                map[string]any
	}{
		{"simpletexting.get_account", http.MethodGet, "/api/tenant", nil},
		{"simpletexting.list_contacts", http.MethodGet, "/api/contacts", map[string]any{"page": float64(2), "size": float64(10)}},
		{"simpletexting.list_contact_lists", http.MethodGet, "/api/contact-lists", nil},
		{"simpletexting.list_segments", http.MethodGet, "/api/contact-segments", nil},
		{"simpletexting.list_custom_fields", http.MethodGet, "/api/custom-fields", nil},
		{"simpletexting.get_contact", http.MethodGet, "/api/contacts/c1", map[string]any{"contactIdOrNumber": "c1"}},
		{"simpletexting.delete_contact", http.MethodDelete, "/api/contacts/c1", map[string]any{"contactIdOrNumber": "c1"}},
		{"simpletexting.create_contact", http.MethodPost, "/api/contacts", map[string]any{"contactPhone": "15551234567", "upsert": true}},
		{"simpletexting.update_contact", http.MethodPut, "/api/contacts/c1", map[string]any{"contactIdOrNumber": "c1", "firstName": "A"}},
		{"simpletexting.get_contact_list", http.MethodGet, "/api/contact-lists/list1", map[string]any{"listIdOrName": "list1"}},
		{"simpletexting.delete_contact_list", http.MethodDelete, "/api/contact-lists/list1", map[string]any{"listIdOrName": "list1"}},
		{"simpletexting.create_contact_list", http.MethodPost, "/api/contact-lists", map[string]any{"name": "VIP"}},
		{"simpletexting.update_contact_list", http.MethodPut, "/api/contact-lists/list1", map[string]any{"listIdOrName": "list1", "name": "VIP2"}},
		{"simpletexting.add_contact_to_list", http.MethodPost, "/api/contact-lists/list1/contacts", map[string]any{"listIdOrName": "list1", "contactPhoneOrId": "15551234567"}},
		{"simpletexting.remove_contact_from_list", http.MethodDelete, "/api/contact-lists/list1/contacts/15551234567", map[string]any{"listIdOrName": "list1", "contactPhoneOrId": "15551234567"}},
	} {
		out, err := executor.Execute(context.Background(), contract.ExecuteRequest{
			ActionID: tc.action, Input: tc.input, Credentials: simpletextingTestCredentials,
		})
		if err != nil {
			t.Fatalf("%s: %v", tc.action, err)
		}
		if gotMethod != tc.method || gotPath != tc.path || gotAuth != "Bearer st-secret" {
			t.Fatalf("%s got %s %s auth=%s", tc.action, gotMethod, gotPath, gotAuth)
		}
		if out == nil {
			t.Fatalf("%s out=nil", tc.action)
		}
		if tc.action == "simpletexting.list_contacts" && !strings.Contains(gotQuery, "page=2") {
			t.Fatalf("query=%s", gotQuery)
		}
		if tc.action == "simpletexting.create_contact" && (!strings.Contains(gotQuery, "upsert=true") || !strings.Contains(gotBody, "15551234567")) {
			t.Fatalf("query=%s body=%s", gotQuery, gotBody)
		}
	}
}

func TestSimpletextingValidationAndErrors(t *testing.T) {
	t.Parallel()
	executor := newSimpletextingTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusUnauthorized)
		_, _ = w.Write([]byte(`{"message":"bad st-secret"}`))
	})

	_, err := executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID: "simpletexting.get_contact", Input: map[string]any{"contactIdOrNumber": ".."}, Credentials: simpletextingTestCredentials,
	})
	providertest.AssertRuntimeCode(t, err, "invalid_input")
	_, err = executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID: "simpletexting.get_account", Credentials: simpletextingTestCredentials,
	})
	providertest.RequireRuntimeStatus(t, err, "provider_error", http.StatusBadGateway)
	if strings.Contains(err.Error(), "st-secret") || !strings.Contains(err.Error(), "[REDACTED]") {
		t.Fatalf("secret leaked: %v", err)
	}
	for _, credentials := range []string{"", "not-json", `{"apiKey":" "}`} {
		_, err = executor.Execute(context.Background(), contract.ExecuteRequest{
			ActionID: "simpletexting.get_account", Credentials: credentials,
		})
		providertest.AssertRuntimeCode(t, err, "connection_credential_invalid")
	}
	_, err = executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID: "simpletexting.unknown", Credentials: simpletextingTestCredentials,
	})
	providertest.AssertRuntimeCode(t, err, "action_not_found")
}
