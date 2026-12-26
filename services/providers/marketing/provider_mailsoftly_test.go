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

const mailsoftlyCredentials = `{"apiKey":"softly-secret"}`

func newMailsoftlyTestExecutor(t *testing.T, handler http.HandlerFunc) *mailsoftlyExecutor {
	t.Helper()
	server := providertest.NewProviderTestServer(t, handler)
	executor := NewMailsoftlyExecutor()
	executor.client, executor.baseURL = server.Client(), server.URL

	return executor
}

func TestMailsoftlyActions(t *testing.T) {
	t.Parallel()

	var authorization string
	var bodies = map[string]map[string]any{}
	executor := newMailsoftlyTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		authorization = r.Header.Get("Authorization")
		if r.Method == http.MethodPost {
			body := map[string]any{}
			_ = json.NewDecoder(r.Body).Decode(&body)
			bodies[r.URL.Path] = body
		}
		_, _ = io.WriteString(w, `{"status":"success","id":1}`)
	})
	cases := []struct {
		action string
		input  map[string]any
	}{
		{"mailsoftly.get_contacts", nil},
		{"mailsoftly.get_contact", map[string]any{"contact_id": 3, "type": "id"}},
		{"mailsoftly.create_contact", map[string]any{"email": "  a@b.com  "}},
		{"mailsoftly.update_contact", map[string]any{"contact_id": 3, "first_name": "Ada"}},
		{"mailsoftly.search_contacts", map[string]any{"email": "a@b.com"}},
		{"mailsoftly.get_contact_lists", nil},
		{"mailsoftly.get_contact_list", map[string]any{"contact_list_id": 4}},
		{"mailsoftly.get_contact_list_contacts", map[string]any{"contact_list_id": 4}},
		{"mailsoftly.create_contact_list", map[string]any{"name": "News"}},
		{"mailsoftly.add_contact_to_contact_list", map[string]any{"contact_list_id": 4, "contact_id": 3}},
		{"mailsoftly.add_contacts_to_contact_list", map[string]any{"contact_list_id": 4, "contacts": []any{map[string]any{"email": " a@b.com "}}}},
	}
	for _, tc := range cases {
		out, err := executor.Execute(context.Background(), contract.ExecuteRequest{
			ActionID: tc.action, Input: tc.input, Credentials: mailsoftlyCredentials,
		})
		if err != nil {
			t.Fatalf("%s: %v", tc.action, err)
		}
		if out.(map[string]any)["status"] != "success" {
			t.Fatalf("%s output = %#v", tc.action, out)
		}
	}
	if authorization != "softly-secret" {
		t.Fatalf("authorization = %q", authorization)
	}
	if bodies["/create_contact"]["email"] != "a@b.com" {
		t.Fatalf("create_contact body = %#v", bodies["/create_contact"])
	}
}

func TestMailsoftlyValidationAndCredentialErrors(t *testing.T) {
	t.Parallel()

	executor := newMailsoftlyTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		t.Errorf("unexpected request %s %s", r.Method, r.URL.Path)
	})
	_, err := executor.Execute(context.Background(), contract.ExecuteRequest{ActionID: "mailsoftly.unknown", Credentials: mailsoftlyCredentials})
	providertest.RequireRuntimeStatus(t, err, "action_not_found", http.StatusNotFound)
	_, err = executor.Execute(context.Background(), contract.ExecuteRequest{ActionID: "mailsoftly.get_contacts"})
	providertest.AssertRuntimeCode(t, err, "connection_credential_invalid")
}

func TestMailsoftlyUpstreamErrorsAndRedaction(t *testing.T) {
	t.Parallel()

	for _, tc := range []struct {
		name   string
		status int
		body   string
		code   string
		want   int
	}{
		{"bad request", http.StatusBadRequest, `{"message":"invalid"}`, "invalid_input", http.StatusUnprocessableEntity},
		{"rate limited", http.StatusTooManyRequests, `{"message":"slow"}`, "rate_limited", http.StatusTooManyRequests},
		{"unauthorized", http.StatusUnauthorized, `{"message":"softly-secret invalid"}`, "provider_error", http.StatusBadGateway},
		{"server", http.StatusInternalServerError, ``, "provider_error", http.StatusBadGateway},
		{"status error body", http.StatusOK, `{"status":"error","message":"softly-secret denied"}`, "provider_error", http.StatusBadGateway},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			executor := newMailsoftlyTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
				w.WriteHeader(tc.status)
				_, _ = io.WriteString(w, tc.body)
			})
			_, err := executor.Execute(context.Background(), contract.ExecuteRequest{
				ActionID: "mailsoftly.get_contacts", Credentials: mailsoftlyCredentials,
			})
			providertest.RequireRuntimeStatus(t, err, tc.code, tc.want)
			if strings.Contains(err.Error(), "softly-secret") {
				t.Fatalf("credential leaked in error: %v", err)
			}
		})
	}
}
