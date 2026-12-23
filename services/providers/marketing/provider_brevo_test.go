package marketing

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"testing"

	"app/services/contract"
	"app/services/providers/providertest"
)

func newBrevoTestExecutor(t *testing.T, handler http.HandlerFunc) (*brevoExecutor, string) {
	t.Helper()

	server := providertest.NewProviderTestServer(t, handler)
	executor := NewBrevoExecutor()
	executor.baseURL = server.URL

	return executor, `{"apiKey":"test-key"}`
}

func TestBrevoActions(t *testing.T) {
	t.Parallel()

	var gotKey, lastMethod, lastPath, lastQuery, lastBody string
	executor, credentials := newBrevoTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		gotKey, lastMethod, lastPath, lastQuery = r.Header.Get("api-key"), r.Method, r.URL.Path, r.URL.RawQuery
		raw, _ := io.ReadAll(r.Body)
		lastBody = string(raw)
		switch {
		case r.Method == http.MethodGet && r.URL.Path == "/v3/account":
			_, _ = io.WriteString(w, `{"organization_id":42,"email":"a@example.com"}`)
		case r.Method == http.MethodGet && r.URL.Path == "/v3/contacts":
			_, _ = io.WriteString(w, `{"count":1,"contacts":[{"id":1,"email":"a@example.com"}]}`)
		case r.Method == http.MethodPost && r.URL.Path == "/v3/contacts":
			_, _ = io.WriteString(w, `{"id":9}`)
		case r.Method == http.MethodDelete && r.URL.Path == "/v3/contacts/a@example.com":
			w.WriteHeader(http.StatusNoContent)
		case r.Method == http.MethodPut && r.URL.Path == "/v3/contacts/lists/5":
			w.WriteHeader(http.StatusNoContent)
		case r.Method == http.MethodPost && r.URL.Path == "/v3/contacts/lists/5/contacts/add":
			_, _ = io.WriteString(w, `{"contacts":{"success":[1],"failure":[],"total":1}}`)
		default:
			w.WriteHeader(http.StatusNotFound)
		}
	})
	ctx := context.Background()

	out, err := executor.Execute(ctx, contract.ExecuteRequest{ActionID: "brevo.get_account", Input: map[string]any{}, Credentials: credentials})
	if err != nil {
		t.Fatalf("get_account: %v", err)
	}
	if gotKey != "test-key" || lastPath != "/v3/account" {
		t.Fatalf("account request = key %q, path %q", gotKey, lastPath)
	}
	if out.(map[string]any)["email"] != "a@example.com" {
		t.Fatalf("account = %#v", out)
	}

	out, err = executor.Execute(ctx, contract.ExecuteRequest{
		ActionID:    "brevo.list_contacts",
		Input:       map[string]any{"limit": float64(10), "offset": float64(5), "sort": "desc"},
		Credentials: credentials,
	})
	if err != nil {
		t.Fatalf("list_contacts: %v", err)
	}
	if lastMethod != http.MethodGet || lastQuery != "limit=10&offset=5&sort=desc" {
		t.Fatalf("list request = %s %q", lastMethod, lastQuery)
	}
	if out.(map[string]any)["count"] != float64(1) {
		t.Fatalf("contacts = %#v", out)
	}

	out, err = executor.Execute(ctx, contract.ExecuteRequest{
		ActionID:    "brevo.create_contact",
		Input:       map[string]any{"email": "a@example.com", "listIds": []any{float64(1)}, "emailBlacklisted": true},
		Credentials: credentials,
	})
	if err != nil {
		t.Fatalf("create_contact: %v", err)
	}
	var body map[string]any
	if err := json.Unmarshal([]byte(lastBody), &body); err != nil || body["email"] != "a@example.com" || body["emailBlacklisted"] != true {
		t.Fatalf("create body = %q", lastBody)
	}
	if out.(map[string]any)["id"] != float64(9) {
		t.Fatalf("created = %#v", out)
	}

	if _, err := executor.Execute(ctx, contract.ExecuteRequest{
		ActionID:    "brevo.delete_contact",
		Input:       map[string]any{"identifier": "a@example.com"},
		Credentials: credentials,
	}); err != nil {
		t.Fatalf("delete_contact: %v", err)
	}

	if _, err := executor.Execute(ctx, contract.ExecuteRequest{
		ActionID:    "brevo.update_contact_list",
		Input:       map[string]any{"listId": float64(5), "name": "Renamed"},
		Credentials: credentials,
	}); err != nil {
		t.Fatalf("update_contact_list: %v", err)
	}

	out, err = executor.Execute(ctx, contract.ExecuteRequest{
		ActionID:    "brevo.add_contacts_to_list",
		Input:       map[string]any{"listId": float64(5), "emails": []any{"a@example.com"}},
		Credentials: credentials,
	})
	if err != nil {
		t.Fatalf("add_contacts_to_list: %v", err)
	}
	if err := json.Unmarshal([]byte(lastBody), &body); err != nil || len(body["emails"].([]any)) != 1 {
		t.Fatalf("add body = %q", lastBody)
	}
	if out.(map[string]any)["contacts"] == nil {
		t.Fatalf("add result = %#v", out)
	}
}

func TestBrevoInvalidInput(t *testing.T) {
	t.Parallel()

	executor, credentials := newBrevoTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		t.Errorf("unexpected request %s", r.URL.Path)
	})

	for _, test := range []struct {
		name   string
		action string
		input  map[string]any
	}{
		{"missing identifier", "brevo.get_contact", map[string]any{}},
		{"missing email", "brevo.create_contact", map[string]any{}},
		{"missing list id", "brevo.update_contact_list", map[string]any{}},
		{"missing selector", "brevo.add_contacts_to_list", map[string]any{"listId": float64(5)}},
		{"missing folder id", "brevo.create_contact_list", map[string]any{"name": "List"}},
	} {
		t.Run(test.name, func(t *testing.T) {
			t.Parallel()
			_, err := executor.Execute(context.Background(), contract.ExecuteRequest{
				ActionID: test.action, Input: test.input, Credentials: credentials,
			})
			providertest.RequireRuntimeStatus(t, err, "invalid_input", http.StatusUnprocessableEntity)
		})
	}
}

func TestBrevoUpstreamErrors(t *testing.T) {
	t.Parallel()

	for _, test := range []struct {
		name   string
		status int
		code   string
		want   int
	}{
		{"rate limited", http.StatusTooManyRequests, "rate_limited", http.StatusTooManyRequests},
		{"unauthorized", http.StatusUnauthorized, "provider_error", http.StatusBadGateway},
		{"bad request", http.StatusBadRequest, "provider_error", http.StatusBadRequest},
		{"not found", http.StatusNotFound, "provider_error", http.StatusBadRequest},
		{"server error", http.StatusInternalServerError, "provider_error", http.StatusBadGateway},
	} {
		t.Run(test.name, func(t *testing.T) {
			t.Parallel()
			executor, credentials := newBrevoTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
				w.WriteHeader(test.status)
				_, _ = io.WriteString(w, `{"message":"denied"}`)
			})
			_, err := executor.Execute(context.Background(), contract.ExecuteRequest{
				ActionID: "brevo.get_account", Input: map[string]any{}, Credentials: credentials,
			})
			providertest.RequireRuntimeStatus(t, err, test.code, test.want)
		})
	}
}

func TestBrevoCredentialErrors(t *testing.T) {
	t.Parallel()

	executor, _ := newBrevoTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		t.Errorf("unexpected request %s", r.URL.Path)
	})

	for _, credentials := range []string{"", "not json", `{"apiKey":" "}`} {
		_, err := executor.Execute(context.Background(), contract.ExecuteRequest{
			ActionID: "brevo.get_account", Input: map[string]any{}, Credentials: credentials,
		})
		providertest.RequireRuntimeStatus(t, err, "connection_credential_invalid", http.StatusUnprocessableEntity)
	}
}
