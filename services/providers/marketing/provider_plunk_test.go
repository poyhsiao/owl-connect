package marketing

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

const plunkTestCredentials = `{"apiKey":"plunk-secret"}`

func newPlunkTestExecutor(t *testing.T, handler http.HandlerFunc) *plunkExecutor {
	t.Helper()
	server := providertest.NewProviderTestServer(t, handler)
	executor := NewPlunkExecutor()
	executor.client, executor.baseURL = server.Client(), server.URL
	return executor
}

func TestPlunkActions(t *testing.T) {
	t.Parallel()

	cases := []struct {
		action string
		input  map[string]any
		method string
		path   string
		query  string
		body   map[string]any
	}{
		{
			"plunk.send_email",
			map[string]any{"to": "a@example.com", "subject": "Hi", "body": "Hello"},
			http.MethodPost, "/v1/send", "",
			map[string]any{"to": "a@example.com", "subject": "Hi", "body": "Hello"},
		},
		{
			"plunk.send_email",
			map[string]any{"to": []any{"a@example.com"}, "template": "welcome"},
			http.MethodPost, "/v1/send", "",
			map[string]any{"to": []any{"a@example.com"}, "template": "welcome"},
		},
		{
			"plunk.track_event",
			map[string]any{"email": "a@example.com", "event": "signup", "subscribed": true},
			http.MethodPost, "/v1/track", "",
			map[string]any{"email": "a@example.com", "event": "signup", "subscribed": true},
		},
		{
			"plunk.verify_email",
			map[string]any{"email": "a@example.com"},
			http.MethodPost, "/v1/verify", "",
			map[string]any{"email": "a@example.com"},
		},
		{
			"plunk.create_contact",
			map[string]any{"email": "a@example.com", "data": map[string]any{"name": "A"}},
			http.MethodPost, "/contacts", "",
			map[string]any{"email": "a@example.com", "data": map[string]any{"name": "A"}},
		},
		{
			"plunk.list_contacts",
			map[string]any{"limit": float64(5), "cursor": "c1", "search": "example"},
			http.MethodGet, "/contacts", "cursor=c1&limit=5&search=example",
			nil,
		},
		{
			"plunk.get_contact",
			map[string]any{"contactId": "cnt_1"},
			http.MethodGet, "/contacts/cnt_1", "",
			nil,
		},
		{
			"plunk.update_contact",
			map[string]any{"contactId": "cnt_1", "subscribed": false},
			http.MethodPatch, "/contacts/cnt_1", "",
			map[string]any{"subscribed": false},
		},
		{
			"plunk.delete_contact",
			map[string]any{"contactId": "cnt_1"},
			http.MethodDelete, "/contacts/cnt_1", "",
			nil,
		},
	}

	for _, tc := range cases {
		t.Run(tc.action, func(t *testing.T) {
			var method, path, query string
			var body map[string]any
			executor := newPlunkTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
				method, path, query = r.Method, r.URL.Path, r.URL.RawQuery
				if got := r.Header.Get("Authorization"); got != "Bearer plunk-secret" {
					t.Errorf("authorization = %q", got)
				}
				raw, _ := io.ReadAll(r.Body)
				if len(raw) > 0 {
					_ = json.Unmarshal(raw, &body)
				}
				if r.Method == http.MethodDelete {
					w.WriteHeader(http.StatusNoContent)
					return
				}
				_, _ = io.WriteString(w, `{"success":true,"data":{}}`)
			})
			out, err := executor.Execute(context.Background(), contract.ExecuteRequest{
				ActionID: tc.action, Input: tc.input, Credentials: plunkTestCredentials,
			})
			if err != nil {
				t.Fatalf("execute: %v", err)
			}
			if method != tc.method || path != tc.path || query != tc.query || out == nil {
				t.Fatalf("%s %s?%s out=%#v; want %s %s?%s", method, path, query, out, tc.method, tc.path, tc.query)
			}
			if tc.body != nil {
				want, _ := json.Marshal(tc.body)
				got, _ := json.Marshal(body)
				if string(want) != string(got) {
					t.Fatalf("body = %s, want %s", got, want)
				}
			}
		})
	}
}

func TestPlunkValidationAndErrors(t *testing.T) {
	t.Parallel()
	executor := newPlunkTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusInternalServerError)
		_, _ = io.WriteString(w, `{"error":{"message":"plunk-secret rejected"}}`)
	})

	for _, tc := range []struct {
		action string
		input  map[string]any
	}{
		{"plunk.send_email", map[string]any{}},
		{"plunk.send_email", map[string]any{"to": "a@example.com"}},
		{"plunk.track_event", map[string]any{"email": "a@example.com"}},
		{"plunk.create_contact", map[string]any{}},
		{"plunk.get_contact", map[string]any{}},
		{"plunk.delete_contact", map[string]any{}},
		{"plunk.list_contacts", map[string]any{"limit": float64(-1)}},
		{"plunk.unknown", map[string]any{}},
	} {
		_, err := executor.Execute(context.Background(), contract.ExecuteRequest{
			ActionID: tc.action, Input: tc.input, Credentials: plunkTestCredentials,
		})
		providertest.AssertRuntimeCode(t, err, contract.ErrInvalidInput.Code)
	}

	for _, credentials := range []string{"", "bad", `{}`, `{"apiKey":" "}`} {
		_, err := executor.Execute(context.Background(), contract.ExecuteRequest{
			ActionID: "plunk.list_contacts", Credentials: credentials,
		})
		providertest.AssertRuntimeCode(t, err, contract.ErrCredentialInvalid.Code)
	}

	_, err := executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID: "plunk.list_contacts", Credentials: plunkTestCredentials,
	})
	providertest.AssertRuntimeCode(t, err, "provider_error")
	if !strings.Contains(err.Error(), "[REDACTED]") || strings.Contains(err.Error(), "plunk-secret") {
		t.Fatalf("secret leaked: %v", err)
	}

	limited := newPlunkTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusTooManyRequests)
		_, _ = io.WriteString(w, `{"error":{"message":"slow down"}}`)
	})
	_, err = limited.Execute(context.Background(), contract.ExecuteRequest{
		ActionID: "plunk.list_contacts", Credentials: plunkTestCredentials,
	})
	providertest.RequireRuntimeStatus(t, err, "rate_limited", http.StatusTooManyRequests)
}
