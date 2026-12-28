package comms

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

const portedenTestCredentials = `{"apiKey":"porteden-secret"}`

func newPortedenTestExecutor(t *testing.T, handler http.HandlerFunc) *portedenExecutor {
	t.Helper()
	server := providertest.NewProviderTestServer(t, handler)
	executor := NewPortedenExecutor()
	executor.client, executor.baseURL = server.Client(), server.URL
	return executor
}

func TestPortedenActions(t *testing.T) {
	t.Parallel()

	cases := []struct {
		action string
		input  map[string]any
		method string
		path   string
		query  string
	}{
		{"porteden.search_emails", map[string]any{"q": "invoice", "unread": true, "limit": float64(10)}, http.MethodGet, "/api/access/email/messages", "limit=10&q=invoice&unread=true"},
		{"porteden.get_email", map[string]any{"emailId": "e1", "includeBody": true}, http.MethodGet, "/api/access/email/messages/e1", "includeBody=true"},
		{"porteden.get_thread", map[string]any{"threadId": "th1"}, http.MethodGet, "/api/access/email/threads/th1", ""},
		{"porteden.send_email", map[string]any{"to": "a@example.com", "subject": "Hi", "body": "Hello"}, http.MethodPost, "/api/access/email/messages/send", ""},
		{"porteden.reply_email", map[string]any{"emailId": "e1", "body": "Thanks"}, http.MethodPost, "/api/access/email/messages/e1/reply", ""},
		{"porteden.forward_email", map[string]any{"emailId": "e1", "to": "b@example.com"}, http.MethodPost, "/api/access/email/messages/e1/forward", ""},
		{"porteden.modify_email", map[string]any{"emailId": "e1", "markAsRead": true}, http.MethodPatch, "/api/access/email/messages/e1", ""},
		{"porteden.delete_email", map[string]any{"emailId": "e1"}, http.MethodDelete, "/api/access/email/messages/e1", ""},
	}

	for _, tc := range cases {
		t.Run(tc.action, func(t *testing.T) {
			var method, path, query, auth string
			var body map[string]any
			executor := newPortedenTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
				method, path, query, auth = r.Method, r.URL.Path, r.URL.RawQuery, r.Header.Get("Authorization")
				if r.Method == http.MethodPost || r.Method == http.MethodPatch {
					_ = json.NewDecoder(r.Body).Decode(&body)
				}
				if r.Method == http.MethodDelete {
					w.WriteHeader(http.StatusNoContent)
					return
				}
				_, _ = io.WriteString(w, `{"success":true,"id":"e1"}`)
			})
			out, err := executor.Execute(context.Background(), contract.ExecuteRequest{
				ActionID: tc.action, Input: tc.input, Credentials: portedenTestCredentials,
			})
			if err != nil {
				t.Fatalf("execute: %v", err)
			}
			if method != tc.method || path != tc.path || query != tc.query || auth != "Bearer porteden-secret" || out == nil {
				t.Fatalf("%s %s?%s auth=%q out=%#v", method, path, query, auth, out)
			}
			if tc.method == http.MethodPost {
				if _, leaked := body["emailId"]; leaked {
					t.Fatalf("emailId leaked into body: %#v", body)
				}
			}
		})
	}
}

func TestPortedenValidationAndErrors(t *testing.T) {
	t.Parallel()
	executor := newPortedenTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusInternalServerError)
		_, _ = io.WriteString(w, `{"success":false,"error":"porteden-secret rejected"}`)
	})

	for _, tc := range []struct {
		action string
		input  map[string]any
	}{
		{"porteden.get_email", map[string]any{}},
		{"porteden.get_thread", map[string]any{}},
		{"porteden.send_email", map[string]any{"to": "a@example.com"}},
		{"porteden.reply_email", map[string]any{"emailId": "e1"}},
		{"porteden.forward_email", map[string]any{"emailId": "e1"}},
		{"porteden.delete_email", map[string]any{}},
	} {
		_, err := executor.Execute(context.Background(), contract.ExecuteRequest{
			ActionID: tc.action, Input: tc.input, Credentials: portedenTestCredentials,
		})
		providertest.AssertRuntimeCode(t, err, contract.ErrInvalidInput.Code)
	}
	_, err := executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID: "porteden.unknown", Credentials: portedenTestCredentials,
	})
	providertest.AssertRuntimeCode(t, err, contract.ErrActionNotFound.Code)

	for _, credentials := range []string{"", "bad", `{}`, `{"apiKey":" "}`} {
		_, err = executor.Execute(context.Background(), contract.ExecuteRequest{
			ActionID: "porteden.search_emails", Credentials: credentials,
		})
		providertest.AssertRuntimeCode(t, err, contract.ErrCredentialInvalid.Code)
	}
	_, err = executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID: "porteden.search_emails", Credentials: portedenTestCredentials,
	})
	providertest.AssertRuntimeCode(t, err, "provider_error")
	if !strings.Contains(err.Error(), "[REDACTED]") || strings.Contains(err.Error(), "porteden-secret") {
		t.Fatalf("secret leaked: %v", err)
	}

	limited := newPortedenTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusTooManyRequests)
		_, _ = io.WriteString(w, `{"success":false,"error":"slow down"}`)
	})
	_, err = limited.Execute(context.Background(), contract.ExecuteRequest{
		ActionID: "porteden.search_emails", Credentials: portedenTestCredentials,
	})
	providertest.RequireRuntimeStatus(t, err, "rate_limited", http.StatusTooManyRequests)
}
