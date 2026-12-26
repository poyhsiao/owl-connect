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

const mailerliteCredentials = `{"apiKey":"lite-secret"}`

func newMailerliteTestExecutor(t *testing.T, handler http.HandlerFunc) *mailerliteExecutor {
	t.Helper()
	server := providertest.NewProviderTestServer(t, handler)
	executor := NewMailerliteExecutor()
	executor.client, executor.baseURL = server.Client(), server.URL

	return executor
}

func TestMailerliteActions(t *testing.T) {
	t.Parallel()

	var authorization string
	var calls []string
	var bodies = map[string]map[string]any{}
	executor := newMailerliteTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		authorization = r.Header.Get("Authorization")
		calls = append(calls, r.Method+" "+r.URL.RequestURI())
		if r.Body != nil {
			body := map[string]any{}
			_ = json.NewDecoder(r.Body).Decode(&body)
			bodies[r.Method+" "+r.URL.Path] = body
		}
		_, _ = io.WriteString(w, `{"data":[]}`)
	})
	cases := []struct {
		action string
		input  map[string]any
	}{
		{"mailerlite.list_subscribers", map[string]any{"status": "active", "include_groups": true}},
		{"mailerlite.get_subscriber", map[string]any{"subscriber_id_or_email": "a@b.com"}},
		{"mailerlite.upsert_subscriber", map[string]any{"email": "a@b.com", "resubscribe": true}},
		{"mailerlite.update_subscriber", map[string]any{"subscriber_id": "s1", "status": "active"}},
		{"mailerlite.delete_subscriber", map[string]any{"subscriber_id": "s1"}},
		{"mailerlite.list_groups", map[string]any{"limit": 20}},
		{"mailerlite.create_group", map[string]any{"name": "VIP"}},
		{"mailerlite.update_group", map[string]any{"group_id": "g1", "name": "VIP2"}},
		{"mailerlite.delete_group", map[string]any{"group_id": "g1"}},
		{"mailerlite.list_group_subscribers", map[string]any{"group_id": "g1"}},
		{"mailerlite.add_subscriber_to_group", map[string]any{"subscriber_id": "s1", "group_id": "g1"}},
		{"mailerlite.remove_subscriber_from_group", map[string]any{"subscriber_id": "s1", "group_id": "g1"}},
		{"mailerlite.list_fields", map[string]any{"keyword": "name"}},
	}
	for _, tc := range cases {
		out, err := executor.Execute(context.Background(), contract.ExecuteRequest{
			ActionID: tc.action, Input: tc.input, Credentials: mailerliteCredentials,
		})
		if err != nil {
			t.Fatalf("%s: %v", tc.action, err)
		}
		if out == nil {
			t.Fatalf("%s: nil output", tc.action)
		}
	}
	if authorization != "Bearer lite-secret" {
		t.Fatalf("authorization = %q", authorization)
	}
	if !strings.Contains(calls[0], "filter%5Bstatus%5D=active") || !strings.Contains(calls[0], "include=groups") {
		t.Fatalf("list_subscribers query = %q", calls[0])
	}
	if bodies["POST /subscribers"]["resubscribe"] != true || bodies["POST /subscribers"]["email"] != "a@b.com" {
		t.Fatalf("upsert body = %#v", bodies["POST /subscribers"])
	}
	if calls[10] != "POST /subscribers/s1/groups/g1" || calls[11] != "DELETE /subscribers/s1/groups/g1" {
		t.Fatalf("group membership calls = %#v", calls[10:12])
	}
}

func TestMailerliteValidationAndCredentialErrors(t *testing.T) {
	t.Parallel()

	executor := newMailerliteTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		t.Errorf("unexpected request %s %s", r.Method, r.URL.Path)
	})
	for _, request := range []contract.ExecuteRequest{
		{ActionID: "mailerlite.get_subscriber"},
		{ActionID: "mailerlite.create_group"},
		{ActionID: "mailerlite.update_group", Input: map[string]any{"group_id": "g1"}},
		{ActionID: "mailerlite.add_subscriber_to_group", Input: map[string]any{"subscriber_id": "s1"}},
		{ActionID: "mailerlite.list_subscribers", Input: map[string]any{"include_groups": "yes"}},
	} {
		request.Credentials = mailerliteCredentials
		_, err := executor.Execute(context.Background(), request)
		providertest.RequireRuntimeStatus(t, err, "invalid_input", http.StatusUnprocessableEntity)
	}
	_, err := executor.Execute(context.Background(), contract.ExecuteRequest{ActionID: "mailerlite.unknown", Credentials: mailerliteCredentials})
	providertest.RequireRuntimeStatus(t, err, "action_not_found", http.StatusNotFound)
	_, err = executor.Execute(context.Background(), contract.ExecuteRequest{ActionID: "mailerlite.list_groups"})
	providertest.AssertRuntimeCode(t, err, "connection_credential_invalid")
}

func TestMailerliteUpstreamErrorsAndRedaction(t *testing.T) {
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
		{"unauthorized", http.StatusUnauthorized, `{"message":"Bearer lite-secret rejected"}`, "provider_error", http.StatusBadGateway},
		{"server", http.StatusInternalServerError, ``, "provider_error", http.StatusBadGateway},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			executor := newMailerliteTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
				w.WriteHeader(tc.status)
				_, _ = io.WriteString(w, tc.body)
			})
			_, err := executor.Execute(context.Background(), contract.ExecuteRequest{
				ActionID: "mailerlite.list_groups", Credentials: mailerliteCredentials,
			})
			providertest.RequireRuntimeStatus(t, err, tc.code, tc.want)
			if strings.Contains(err.Error(), "lite-secret") {
				t.Fatalf("credential leaked in error: %v", err)
			}
		})
	}
}
