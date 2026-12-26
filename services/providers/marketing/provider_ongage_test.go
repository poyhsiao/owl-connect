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

const ongageTestCredentials = `{"apiKey":"ongage-secret"}`

func newOngageTestExecutor(t *testing.T, handler http.HandlerFunc) *ongageExecutor {
	t.Helper()
	server := providertest.NewProviderTestServer(t, handler)
	executor := NewOngageExecutor()
	executor.client, executor.baseURL = server.Client(), server.URL
	return executor
}

func TestOngageActions(t *testing.T) {
	t.Parallel()

	cases := []struct {
		action string
		input  map[string]any
		method string
		path   string
		query  string
		body   any
		reply  string
	}{
		{"ongage.list_lists", map[string]any{"limit": 5, "type": "sending"}, http.MethodGet, "/api/lists", "limit=5&type=sending", nil, `{"metadata":{"total":1},"payload":[{"id":10}]}`},
		{"ongage.get_list", map[string]any{"listId": 10}, http.MethodGet, "/api/lists/10", "", nil, `{"metadata":{},"payload":{"id":10}}`},
		{"ongage.get_contact_by_email", map[string]any{"listId": 10, "email": "a@b.com"}, http.MethodGet, "/10/api/contacts/by_email/a@b.com", "", nil, `{"metadata":{},"payload":{"email":"a@b.com"}}`},
		{"ongage.get_contact_by_id", map[string]any{"listId": 10, "contactId": "c1"}, http.MethodGet, "/10/api/contacts/by_id/c1", "", nil, `{"metadata":{},"payload":{"id":"c1"}}`},
		{"ongage.upsert_contacts", map[string]any{"listId": 10, "contacts": []any{map[string]any{"email": "a@b.com"}}}, http.MethodPost, "/10/api/v2/contacts", "", map[string]any{"email": "a@b.com"}, `{"metadata":{},"payload":{"success":true}}`},
		{"ongage.update_contacts", map[string]any{"listId": 10, "contacts": []any{map[string]any{"email": "a@b.com"}}}, http.MethodPut, "/10/api/v2/contacts", "", map[string]any{"email": "a@b.com"}, `{"metadata":{},"payload":{"success":true}}`},
		{"ongage.change_contact_status", map[string]any{"listId": 10, "changeTo": "unsubscribe", "emails": []any{"a@b.com"}}, http.MethodPost, "/10/api/v2/contacts/change_status", "", map[string]any{"list_id": float64(10), "change_to": "unsubscribe", "emails": []any{"a@b.com"}}, `{"metadata":{},"payload":{"success":true}}`},
	}

	for _, tc := range cases {
		t.Run(tc.action, func(t *testing.T) {
			called := false
			executor := newOngageTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
				called = true
				if r.Method != tc.method || r.URL.Path != tc.path || r.URL.RawQuery != tc.query {
					t.Errorf("got %s %s?%s, want %s %s?%s", r.Method, r.URL.Path, r.URL.RawQuery, tc.method, tc.path, tc.query)
				}
				if r.Header.Get("x-api-key") != "ongage-secret" {
					t.Errorf("x-api-key = %q", r.Header.Get("x-api-key"))
				}
				if tc.body != nil {
					var got any
					if err := json.NewDecoder(r.Body).Decode(&got); err != nil {
						t.Fatalf("decode body: %v", err)
					}
					want, _ := json.Marshal(tc.body)
					have, _ := json.Marshal(got)
					if string(have) != string(want) {
						t.Errorf("body = %s, want %s", have, want)
					}
				}
				w.Header().Set("Content-Type", "application/json")
				_, _ = w.Write([]byte(tc.reply))
			})
			if _, err := executor.Execute(context.Background(), contract.ExecuteRequest{
				ActionID:    tc.action,
				Credentials: ongageTestCredentials,
				Input:       tc.input,
			}); err != nil {
				t.Fatalf("Execute: %v", err)
			}
			if !called {
				t.Fatal("upstream was not called")
			}
		})
	}
}

func TestOngageValidationAndErrors(t *testing.T) {
	t.Parallel()

	executor := newOngageTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{"metadata":{"error":true,"message":"ongage-secret denied"},"payload":{"code":401}}`))
	})

	for _, tc := range []struct {
		action string
		input  map[string]any
	}{
		{"ongage.get_list", nil},
		{"ongage.get_list", map[string]any{"listId": 0}},
		{"ongage.get_contact_by_email", map[string]any{"listId": 10}},
		{"ongage.get_contact_by_id", map[string]any{"listId": 10}},
		{"ongage.upsert_contacts", map[string]any{"listId": 10, "contacts": []any{"not-an-object"}}},
		{"ongage.change_contact_status", map[string]any{"listId": 10, "changeTo": "unknown", "emails": []any{"a@b.com"}}},
		{"ongage.list_lists", map[string]any{"type": "unknown"}},
		{"ongage.list_lists", map[string]any{"order": "sideways"}},
		{"ongage.unknown", nil},
	} {
		_, err := executor.Execute(context.Background(), contract.ExecuteRequest{
			ActionID:    tc.action,
			Credentials: ongageTestCredentials,
			Input:       tc.input,
		})
		if tc.action == "ongage.unknown" {
			providertest.RequireRuntimeStatus(t, err, contract.ErrActionNotFound.Code, http.StatusNotFound)
			continue
		}
		providertest.RequireRuntimeStatus(t, err, contract.ErrInvalidInput.Code, http.StatusUnprocessableEntity)
	}

	_, err := executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID:    "ongage.list_lists",
		Credentials: `{}`,
	})
	providertest.RequireRuntimeStatus(t, err, contract.ErrCredentialInvalid.Code, http.StatusUnprocessableEntity)

	_, err = executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID:    "ongage.list_lists",
		Credentials: ongageTestCredentials,
	})
	if err == nil || strings.Contains(err.Error(), "ongage-secret") {
		t.Fatalf("expected redacted upstream error, got %v", err)
	}
	providertest.AssertRuntimeCode(t, err, "provider_error")
}
