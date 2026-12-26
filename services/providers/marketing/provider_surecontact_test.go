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

const surecontactTestCredentials = `{"apiKey":"sure-secret"}`

func newSurecontactTestExecutor(t *testing.T, handler http.HandlerFunc) *surecontactExecutor {
	t.Helper()
	server := providertest.NewProviderTestServer(t, handler)
	executor := NewSurecontactExecutor()
	executor.client, executor.baseURL = server.Client(), server.URL
	return executor
}

func TestSurecontactActions(t *testing.T) {
	t.Parallel()

	cases := []struct {
		action     string
		input      map[string]any
		wantMethod string
		wantPath   string
		wantQuery  string
		wantBody   map[string]any
		wantKey    string
	}{
		{action: "surecontact.list_contacts", input: map[string]any{"page": 2}, wantMethod: http.MethodGet, wantPath: "/contacts", wantQuery: "page=2", wantKey: "contacts"},
		{action: "surecontact.get_contact", input: map[string]any{"uuid": "c1"}, wantMethod: http.MethodGet, wantPath: "/contacts/c1", wantKey: "contact"},
		{action: "surecontact.get_contact_by_email", input: map[string]any{"email": "ada@example.com"}, wantMethod: http.MethodGet, wantPath: "/contacts/email/ada@example.com", wantKey: "contact"},
		{action: "surecontact.create_contact", input: map[string]any{"email": "ada@example.com", "firstName": "Ada"}, wantMethod: http.MethodPost, wantPath: "/contacts", wantBody: map[string]any{"email": "ada@example.com", "first_name": "Ada"}, wantKey: "contact"},
		{action: "surecontact.upsert_contact", input: map[string]any{"email": "ada@example.com"}, wantMethod: http.MethodPost, wantPath: "/contacts/upsert", wantKey: "contact"},
		{action: "surecontact.update_contact", input: map[string]any{"contactUuid": "c1", "firstName": "Ada"}, wantMethod: http.MethodPut, wantPath: "/contacts/c1", wantKey: "contact"},
		{action: "surecontact.delete_contact", input: map[string]any{"uuid": "c1"}, wantMethod: http.MethodDelete, wantPath: "/contacts/c1", wantKey: "success"},
		{action: "surecontact.attach_contact_tags", input: map[string]any{"contactUuid": "c1", "uuids": []any{"t1"}}, wantMethod: http.MethodPost, wantPath: "/contacts/c1/tags/attach", wantBody: map[string]any{"tag_uuids": []any{"t1"}}, wantKey: "success"},
		{action: "surecontact.detach_contact_tags", input: map[string]any{"contactUuid": "c1", "uuids": []any{"t1"}}, wantMethod: http.MethodPost, wantPath: "/contacts/c1/tags/detach", wantKey: "success"},
		{action: "surecontact.attach_contact_lists", input: map[string]any{"contactUuid": "c1", "uuids": []any{"l1"}}, wantMethod: http.MethodPost, wantPath: "/contacts/c1/lists/attach", wantBody: map[string]any{"list_uuids": []any{"l1"}}, wantKey: "success"},
		{action: "surecontact.detach_contact_lists", input: map[string]any{"contactUuid": "c1", "uuids": []any{"l1"}}, wantMethod: http.MethodPost, wantPath: "/contacts/c1/lists/detach", wantKey: "success"},
		{action: "surecontact.list_lists", wantMethod: http.MethodGet, wantPath: "/lists", wantKey: "lists"},
		{action: "surecontact.get_list", input: map[string]any{"uuid": "l1"}, wantMethod: http.MethodGet, wantPath: "/lists/l1", wantKey: "list"},
		{action: "surecontact.create_list", input: map[string]any{"name": "VIP"}, wantMethod: http.MethodPost, wantPath: "/lists", wantKey: "list"},
		{action: "surecontact.update_list", input: map[string]any{"listUuid": "l1", "name": "VIP2"}, wantMethod: http.MethodPut, wantPath: "/lists/l1", wantKey: "list"},
		{action: "surecontact.delete_list", input: map[string]any{"uuid": "l1"}, wantMethod: http.MethodDelete, wantPath: "/lists/l1", wantKey: "success"},
		{action: "surecontact.add_contacts_to_list", input: map[string]any{"listUuid": "l1", "contactUuids": []any{"c1"}}, wantMethod: http.MethodPost, wantPath: "/lists/l1/contacts/add", wantBody: map[string]any{"contact_uuids": []any{"c1"}}, wantKey: "success"},
		{action: "surecontact.remove_contacts_from_list", input: map[string]any{"listUuid": "l1", "contactUuids": []any{"c1"}}, wantMethod: http.MethodPost, wantPath: "/lists/l1/contacts/remove", wantKey: "success"},
		{action: "surecontact.list_tags", wantMethod: http.MethodGet, wantPath: "/tags", wantKey: "tags"},
		{action: "surecontact.get_tag", input: map[string]any{"uuid": "t1"}, wantMethod: http.MethodGet, wantPath: "/tags/t1", wantKey: "tag"},
		{action: "surecontact.create_tag", input: map[string]any{"name": "Lead"}, wantMethod: http.MethodPost, wantPath: "/tags", wantKey: "tag"},
		{action: "surecontact.update_tag", input: map[string]any{"tagUuid": "t1", "name": "Hot"}, wantMethod: http.MethodPut, wantPath: "/tags/t1", wantKey: "tag"},
		{action: "surecontact.delete_tag", input: map[string]any{"uuid": "t1"}, wantMethod: http.MethodDelete, wantPath: "/tags/t1", wantKey: "success"},
	}

	for _, tc := range cases {
		t.Run(tc.action, func(t *testing.T) {
			t.Parallel()
			executor := newSurecontactTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
				if r.Method != tc.wantMethod || r.URL.Path != tc.wantPath {
					t.Errorf("request = %s %s, want %s %s", r.Method, r.URL.Path, tc.wantMethod, tc.wantPath)
				}
				if got := r.Header.Get("x-api-key"); got != "sure-secret" {
					t.Errorf("x-api-key = %q", got)
				}
				if tc.wantQuery != "" && r.URL.RawQuery != tc.wantQuery {
					t.Errorf("query = %q, want %q", r.URL.RawQuery, tc.wantQuery)
				}
				if tc.wantBody != nil {
					var body map[string]any
					if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
						t.Errorf("decode body: %v", err)
					}
					for key, want := range tc.wantBody {
						got, _ := json.Marshal(body[key])
						expected, _ := json.Marshal(want)
						if string(got) != string(expected) {
							t.Errorf("body[%s] = %s, want %s", key, got, expected)
						}
					}
				}
				if tc.wantKey == "contacts" || tc.wantKey == "lists" || tc.wantKey == "tags" {
					_, _ = w.Write([]byte(`{"` + tc.wantKey + `":[{"uuid":"1"}],"meta":{"current_page":1,"total":1}}`))
					return
				}
				_, _ = w.Write([]byte(`{"success":true,"uuid":"1","contact":{"uuid":"1"},"list":{"uuid":"1"},"tag":{"uuid":"1"}}`))
			})
			out, err := executor.Execute(context.Background(), contract.ExecuteRequest{
				ActionID: tc.action, Credentials: surecontactTestCredentials, Input: tc.input,
			})
			if err != nil {
				t.Fatalf("Execute: %v", err)
			}
			record, ok := out.(map[string]any)
			if !ok || record[tc.wantKey] == nil {
				t.Fatalf("output = %v, want key %s", out, tc.wantKey)
			}
		})
	}
}

func TestSurecontactValidationAndErrors(t *testing.T) {
	t.Parallel()

	executor := newSurecontactTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusUnauthorized)
		_, _ = w.Write([]byte(`{"message":"sure-secret rejected"}`))
	})
	_, err := executor.Execute(context.Background(), contract.ExecuteRequest{ActionID: "surecontact.list_contacts", Credentials: `bad`})
	providertest.AssertRuntimeCode(t, err, contract.ErrCredentialInvalid.Code)

	_, err = executor.Execute(context.Background(), contract.ExecuteRequest{ActionID: "surecontact.get_contact", Credentials: surecontactTestCredentials})
	providertest.AssertRuntimeCode(t, err, contract.ErrInvalidInput.Code)

	_, err = executor.Execute(context.Background(), contract.ExecuteRequest{ActionID: "surecontact.list_contacts", Credentials: surecontactTestCredentials})
	if !strings.Contains(err.Error(), "[REDACTED]") || strings.Contains(err.Error(), "sure-secret") {
		t.Fatalf("secret leaked: %v", err)
	}

	_, err = executor.Execute(context.Background(), contract.ExecuteRequest{ActionID: "surecontact.unknown", Credentials: surecontactTestCredentials})
	providertest.AssertRuntimeCode(t, err, contract.ErrActionNotFound.Code)

	limited := newSurecontactTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusTooManyRequests)
		_, _ = w.Write([]byte(`{"message":"slow down"}`))
	})
	_, err = limited.Execute(context.Background(), contract.ExecuteRequest{ActionID: "surecontact.list_contacts", Credentials: surecontactTestCredentials})
	providertest.RequireRuntimeStatus(t, err, "rate_limited", http.StatusTooManyRequests)
}
