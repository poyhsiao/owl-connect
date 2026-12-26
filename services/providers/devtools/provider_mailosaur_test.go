package devtools

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"io"
	"net/http"
	"strings"
	"testing"

	"app/services/contract"
	"app/services/providers/providertest"
)

const mailosaurCredentials = `{"apiKey":"saur-secret"}`

func newMailosaurTestExecutor(t *testing.T, handler http.HandlerFunc) *mailosaurExecutor {
	t.Helper()
	server := providertest.NewProviderTestServer(t, handler)
	executor := NewMailosaurExecutor()
	executor.client, executor.baseURL = server.Client(), server.URL

	return executor
}

func TestMailosaurActions(t *testing.T) {
	t.Parallel()

	var authorization string
	var calls []string
	var bodies = map[string]map[string]any{}
	executor := newMailosaurTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		authorization = r.Header.Get("Authorization")
		calls = append(calls, r.Method+" "+r.URL.RequestURI())
		if r.Body != nil {
			body := map[string]any{}
			_ = json.NewDecoder(r.Body).Decode(&body)
			bodies[r.Method+" "+r.URL.Path] = body
		}
		if r.Method == http.MethodDelete {
			_, _ = io.WriteString(w, `{}`)
			return
		}
		if r.URL.Path == "/api/messages/search" {
			_, _ = io.WriteString(w, `{"items":[{"id":"m1"}]}`)
			return
		}
		if r.URL.Path == "/api/servers/s1" || r.URL.Path == "/api/messages/m1" ||
			r.Method == http.MethodPost || r.Method == http.MethodPut ||
			r.URL.Path == "/api/usage/limits" {
			_, _ = io.WriteString(w, `{"id":"s1","name":"Inbox"}`)
			return
		}
		_, _ = io.WriteString(w, `[{"id":"s1","name":"Inbox"}]`)
	})
	cases := []struct {
		action string
		input  map[string]any
	}{
		{"mailosaur.list_servers", nil},
		{"mailosaur.get_server", map[string]any{"id": "s1"}},
		{"mailosaur.create_server", map[string]any{"name": "New"}},
		{"mailosaur.update_server", map[string]any{"id": "s1", "name": "Renamed"}},
		{"mailosaur.delete_server", map[string]any{"id": "s1"}},
		{"mailosaur.list_messages", map[string]any{"server": "s1", "page": 1}},
		{"mailosaur.search_messages", map[string]any{"server": "s1", "subject": "Hi"}},
		{"mailosaur.get_message", map[string]any{"id": "m1"}},
		{"mailosaur.delete_message", map[string]any{"id": "m1"}},
		{"mailosaur.delete_all_messages", map[string]any{"server": "s1"}},
		{"mailosaur.get_usage_limits", nil},
		{"mailosaur.list_usage_transactions", nil},
	}
	for _, tc := range cases {
		out, err := executor.Execute(context.Background(), contract.ExecuteRequest{
			ActionID: tc.action, Input: tc.input, Credentials: mailosaurCredentials,
		})
		if err != nil {
			t.Fatalf("%s: %v", tc.action, err)
		}
		if out == nil {
			t.Fatalf("%s: nil output", tc.action)
		}
	}
	wantAuthorization := "Basic " + base64.StdEncoding.EncodeToString([]byte("api:saur-secret"))
	if authorization != wantAuthorization {
		t.Fatalf("authorization = %q", authorization)
	}
	if bodies["POST /api/servers"]["name"] != "New" || bodies["PUT /api/servers/s1"]["name"] != "Renamed" {
		t.Fatalf("server bodies = %#v", bodies)
	}
	if calls[5] != "GET /api/messages?page=1&server=s1" {
		t.Fatalf("list messages call = %q", calls[5])
	}
}

func TestMailosaurValidationAndCredentialErrors(t *testing.T) {
	t.Parallel()

	executor := newMailosaurTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		t.Errorf("unexpected request %s %s", r.Method, r.URL.Path)
	})
	for _, request := range []contract.ExecuteRequest{
		{ActionID: "mailosaur.get_server"},
		{ActionID: "mailosaur.create_server"},
		{ActionID: "mailosaur.list_messages"},
		{ActionID: "mailosaur.delete_all_messages"},
	} {
		request.Credentials = mailosaurCredentials
		_, err := executor.Execute(context.Background(), request)
		providertest.RequireRuntimeStatus(t, err, "invalid_input", http.StatusUnprocessableEntity)
	}
	_, err := executor.Execute(context.Background(), contract.ExecuteRequest{ActionID: "mailosaur.unknown", Credentials: mailosaurCredentials})
	providertest.RequireRuntimeStatus(t, err, "action_not_found", http.StatusNotFound)
	_, err = executor.Execute(context.Background(), contract.ExecuteRequest{ActionID: "mailosaur.list_servers"})
	providertest.AssertRuntimeCode(t, err, "connection_credential_invalid")
}

func TestMailosaurUpstreamErrorsAndRedaction(t *testing.T) {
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
		{"unauthorized", http.StatusUnauthorized, `{"message":"api:saur-secret rejected"}`, "provider_error", http.StatusBadGateway},
		{"server", http.StatusInternalServerError, ``, "provider_error", http.StatusBadGateway},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			executor := newMailosaurTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
				w.WriteHeader(tc.status)
				_, _ = io.WriteString(w, tc.body)
			})
			_, err := executor.Execute(context.Background(), contract.ExecuteRequest{
				ActionID: "mailosaur.list_servers", Credentials: mailosaurCredentials,
			})
			providertest.RequireRuntimeStatus(t, err, tc.code, tc.want)
			if strings.Contains(err.Error(), "saur-secret") {
				t.Fatalf("credential leaked in error: %v", err)
			}
		})
	}
}
