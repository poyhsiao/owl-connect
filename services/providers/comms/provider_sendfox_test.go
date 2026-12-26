package comms

import (
	"context"
	"encoding/json"
	"net/http"
	"strings"
	"testing"

	"app/services/contract"
	"app/services/providers/providertest"
)

const sendfoxTestCredentials = `{"apiKey":"sendfox-secret"}`

func newSendfoxTestExecutor(t *testing.T, handler http.HandlerFunc) *sendfoxExecutor {
	t.Helper()
	server := providertest.NewProviderTestServer(t, handler)
	executor := NewSendfoxExecutor()
	executor.client, executor.baseURL = server.Client(), server.URL
	return executor
}

func TestSendfoxActions(t *testing.T) {
	t.Parallel()

	cases := []struct {
		action, method, path string
		input                map[string]any
		response             string
	}{
		{"sendfox.list_contacts", http.MethodGet, "/contacts?query=ada", map[string]any{"query": "ada"}, `{"data":[{"id":1}],"current_page":1,"total":1,"per_page":10}`},
		{"sendfox.create_contact", http.MethodPost, "/contacts", map[string]any{"email": "ada@example.com"}, `{"id":1}`},
		{"sendfox.get_contact", http.MethodGet, "/contacts/1", map[string]any{"contact_id": 1}, `{"id":1}`},
		{"sendfox.update_contact", http.MethodPatch, "/contacts/1", map[string]any{"contact_id": 1, "first_name": "Ada"}, `{"id":1}`},
		{"sendfox.delete_contact", http.MethodDelete, "/contacts/1", map[string]any{"contact_id": 1}, `{}`},
		{"sendfox.unsubscribe_contact", http.MethodPatch, "/unsubscribe", map[string]any{"email": "ada@example.com"}, `{}`},
		{"sendfox.list_contact_lists", http.MethodGet, "/lists", nil, `{"data":[{"id":2}],"current_page":1,"total":1,"per_page":10}`},
		{"sendfox.create_contact_list", http.MethodPost, "/lists", map[string]any{"name": "News"}, `{"id":2}`},
		{"sendfox.get_contact_list", http.MethodGet, "/lists/2", map[string]any{"list_id": 2}, `{"id":2}`},
		{"sendfox.update_contact_list", http.MethodPatch, "/lists/2", map[string]any{"list_id": 2, "name": "News2"}, `{"id":2}`},
		{"sendfox.delete_contact_list", http.MethodDelete, "/lists/2", map[string]any{"list_id": 2}, `{}`},
		{"sendfox.list_contacts_in_list", http.MethodGet, "/lists/2/contacts", map[string]any{"list_id": 2}, `{"data":[{"id":1}]}`},
		{"sendfox.add_contact_to_list", http.MethodPost, "/lists/2/contacts", map[string]any{"list_id": 2, "contact_id": 1}, `{}`},
		{"sendfox.remove_contact_from_list", http.MethodDelete, "/lists/2/contacts/1", map[string]any{"list_id": 2, "contact_id": 1}, `{}`},
	}
	for _, tc := range cases {
		t.Run(tc.action, func(t *testing.T) {
			t.Parallel()
			executor := newSendfoxTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
				if r.Method != tc.method || r.URL.RequestURI() != tc.path {
					t.Errorf("request = %s %s, want %s %s", r.Method, r.URL.RequestURI(), tc.method, tc.path)
				}
				if got := r.Header.Get("Authorization"); got != "Bearer sendfox-secret" {
					t.Errorf("authorization = %q", got)
				}
				if r.Method == http.MethodPost || r.Method == http.MethodPatch {
					var body map[string]any
					if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
						t.Errorf("decode body: %v", err)
					}
				}
				_, _ = w.Write([]byte(tc.response))
			})
			out, err := executor.Execute(context.Background(), contract.ExecuteRequest{
				ActionID: tc.action, Credentials: sendfoxTestCredentials, Input: tc.input,
			})
			if err != nil {
				t.Fatalf("Execute: %v", err)
			}
			if _, ok := out.(map[string]any); !ok {
				t.Fatalf("output = %#v", out)
			}
		})
	}
}

func TestSendfoxValidationAndErrors(t *testing.T) {
	t.Parallel()

	executor := newSendfoxTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusBadRequest)
		_, _ = w.Write([]byte(`{"message":"sendfox-secret rejected"}`))
	})

	_, err := executor.Execute(context.Background(), contract.ExecuteRequest{ActionID: "sendfox.list_contacts", Credentials: `bad`})
	providertest.AssertRuntimeCode(t, err, contract.ErrCredentialInvalid.Code)

	_, err = executor.Execute(context.Background(), contract.ExecuteRequest{ActionID: "sendfox.get_contact", Credentials: sendfoxTestCredentials, Input: map[string]any{"contact_id": 0}})
	providertest.AssertRuntimeCode(t, err, contract.ErrInvalidInput.Code)

	_, err = executor.Execute(context.Background(), contract.ExecuteRequest{ActionID: "sendfox.list_contacts", Credentials: sendfoxTestCredentials})
	providertest.AssertRuntimeCode(t, err, contract.ErrInvalidInput.Code)

	_, err = executor.Execute(context.Background(), contract.ExecuteRequest{ActionID: "sendfox.unknown", Credentials: sendfoxTestCredentials})
	providertest.AssertRuntimeCode(t, err, contract.ErrActionNotFound.Code)

	limited := newSendfoxTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusTooManyRequests)
		_, _ = w.Write([]byte(`{"message":"slow down"}`))
	})
	_, err = limited.Execute(context.Background(), contract.ExecuteRequest{ActionID: "sendfox.list_contacts", Credentials: sendfoxTestCredentials})
	if err == nil || strings.Contains(err.Error(), "sendfox-secret") {
		t.Fatalf("error = %v", err)
	}
	providertest.RequireRuntimeStatus(t, err, "rate_limited", http.StatusTooManyRequests)
}
