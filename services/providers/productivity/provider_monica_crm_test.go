package productivity

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"strings"
	"testing"

	"app/services/contract"
	"app/services/providers/providertest"
)

const monicaCrmTestCredentials = `{"apiKey":"monica-secret"}`

func newMonicaCrmTestExecutor(t *testing.T, handler http.HandlerFunc) *monicaCrmExecutor {
	t.Helper()

	server := providertest.NewProviderTestServer(t, handler)
	executor := NewMonicaCrmExecutor()
	executor.client, executor.baseURL = server.Client(), server.URL

	return executor
}

func TestMonicaCrmActions(t *testing.T) {
	t.Parallel()

	cases := []struct {
		action, method, path string
		input                map[string]any
		wantBody             map[string]any
	}{
		{"monica_crm.list_contacts", http.MethodGet, "/contacts", map[string]any{"page": 2, "limit": 10, "query": "Ada"}, nil},
		{"monica_crm.get_contact", http.MethodGet, "/contacts/7", map[string]any{"contactId": 7}, nil},
		{"monica_crm.list_notes", http.MethodGet, "/contacts/7/notes", map[string]any{"contactId": 7}, nil},
		{"monica_crm.get_note", http.MethodGet, "/notes/9", map[string]any{"noteId": 9}, nil},
		{"monica_crm.create_note", http.MethodPost, "/notes", map[string]any{"body": "Hello", "contactId": 7, "isFavorited": true}, map[string]any{"body": "Hello", "contact_id": float64(7), "is_favorited": float64(1)}},
		{"monica_crm.update_note", http.MethodPut, "/notes/9", map[string]any{"noteId": 9, "body": "Updated", "contactId": 7, "isFavorited": false}, map[string]any{"body": "Updated", "contact_id": float64(7), "is_favorited": float64(0)}},
		{"monica_crm.delete_note", http.MethodDelete, "/notes/9", map[string]any{"noteId": 9}, nil},
	}

	for _, tc := range cases {
		t.Run(tc.action, func(t *testing.T) {
			var gotMethod, gotPath, gotAuth string
			var gotBody map[string]any
			executor := newMonicaCrmTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
				gotMethod, gotPath, gotAuth = r.Method, r.URL.Path, r.Header.Get("Authorization")
				_ = json.NewDecoder(r.Body).Decode(&gotBody)
				_, _ = io.WriteString(w, `{"data":{"id":1}}`)
			})
			out, err := executor.Execute(context.Background(), contract.ExecuteRequest{
				ActionID: tc.action, Input: tc.input, Credentials: monicaCrmTestCredentials,
			})
			if err != nil {
				t.Fatalf("%s: %v", tc.action, err)
			}
			if gotMethod != tc.method || gotPath != tc.path || gotAuth != "Bearer monica-secret" {
				t.Errorf("request = %s %s auth=%q", gotMethod, gotPath, gotAuth)
			}
			for key, value := range tc.wantBody {
				if gotBody[key] != value {
					t.Errorf("body[%q] = %#v, want %#v", key, gotBody[key], value)
				}
			}
			if out == nil {
				t.Fatal("nil output")
			}
		})
	}
}

func TestMonicaCrmValidationAndErrors(t *testing.T) {
	t.Parallel()

	executor := newMonicaCrmTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusUnauthorized)
		_, _ = io.WriteString(w, `{"message":"bad monica-secret"}`)
	})

	_, err := executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID: "monica_crm.get_contact", Credentials: monicaCrmTestCredentials,
	})
	providertest.AssertRuntimeCode(t, err, contract.ErrInvalidInput.Code)

	_, err = executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID: "monica_crm.create_note", Input: map[string]any{"body": "x"}, Credentials: monicaCrmTestCredentials,
	})
	providertest.AssertRuntimeCode(t, err, contract.ErrInvalidInput.Code)

	_, err = executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID: "monica_crm.list_contacts", Credentials: `{}`,
	})
	providertest.AssertRuntimeCode(t, err, contract.ErrCredentialInvalid.Code)

	_, err = executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID: "monica_crm.unknown", Credentials: monicaCrmTestCredentials,
	})
	providertest.AssertRuntimeCode(t, err, contract.ErrActionNotFound.Code)

	_, err = executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID: "monica_crm.list_contacts", Credentials: monicaCrmTestCredentials,
	})
	providertest.AssertRuntimeCode(t, err, "provider_error")
	if !strings.Contains(err.Error(), "[REDACTED]") || strings.Contains(err.Error(), "monica-secret") {
		t.Fatalf("secret leaked: %v", err)
	}
}
