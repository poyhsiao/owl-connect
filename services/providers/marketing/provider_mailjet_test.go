package marketing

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

const mailjetCredentials = `{"apiKey":"mj-key","apiSecret":"mj-secret"}`

func newMailjetTestExecutor(t *testing.T, handler http.HandlerFunc) *mailjetExecutor {
	t.Helper()
	server := providertest.NewProviderTestServer(t, handler)
	executor := NewMailjetExecutor()
	executor.client, executor.baseURL = server.Client(), server.URL

	return executor
}

func TestMailjetActions(t *testing.T) {
	t.Parallel()

	var authorization string
	var bodies = map[string]map[string]any{}
	executor := newMailjetTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		authorization = r.Header.Get("Authorization")
		if r.Body != nil {
			body := map[string]any{}
			_ = json.NewDecoder(r.Body).Decode(&body)
			bodies[r.Method+" "+r.URL.Path] = body
		}
		_, _ = io.WriteString(w, `{"Count":1,"Total":1,"Data":[{"ID":7,"Email":"a@b.com","Name":"Ada"}]}`)
	})
	cases := []struct {
		action string
		input  map[string]any
	}{
		{"mailjet.list_contacts", map[string]any{"limit": 5, "contactsList": 2}},
		{"mailjet.get_contact", map[string]any{"contactId": 7}},
		{"mailjet.create_contact", map[string]any{"email": "a@b.com", "name": "Ada"}},
		{"mailjet.update_contact", map[string]any{"contactId": 7, "name": "Grace"}},
	}
	for _, tc := range cases {
		out, err := executor.Execute(context.Background(), contract.ExecuteRequest{
			ActionID: tc.action, Input: tc.input, Credentials: mailjetCredentials,
		})
		if err != nil {
			t.Fatalf("%s: %v", tc.action, err)
		}
		if out == nil {
			t.Fatalf("%s: nil output", tc.action)
		}
	}
	wantAuthorization := "Basic " + base64.StdEncoding.EncodeToString([]byte("mj-key:mj-secret"))
	if authorization != wantAuthorization {
		t.Fatalf("authorization = %q", authorization)
	}
	if bodies["POST /contact"]["Email"] != "a@b.com" || bodies["POST /contact"]["Name"] != "Ada" {
		t.Fatalf("create body = %#v", bodies["POST /contact"])
	}
	if bodies["PUT /contact/7"]["Name"] != "Grace" {
		t.Fatalf("update body = %#v", bodies["PUT /contact/7"])
	}
}

func TestMailjetValidationAndCredentialErrors(t *testing.T) {
	t.Parallel()

	executor := newMailjetTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		t.Errorf("unexpected request %s %s", r.Method, r.URL.Path)
	})
	for _, request := range []contract.ExecuteRequest{
		{ActionID: "mailjet.get_contact"},
		{ActionID: "mailjet.update_contact", Input: map[string]any{"contactId": "abc"}},
	} {
		request.Credentials = mailjetCredentials
		_, err := executor.Execute(context.Background(), request)
		providertest.RequireRuntimeStatus(t, err, "invalid_input", http.StatusUnprocessableEntity)
	}
	_, err := executor.Execute(context.Background(), contract.ExecuteRequest{ActionID: "mailjet.unknown", Credentials: mailjetCredentials})
	providertest.RequireRuntimeStatus(t, err, "action_not_found", http.StatusNotFound)
	for _, credentials := range []string{`{"apiKey":"mj-key"}`, `{"apiKey":"mj-key","apiSecret":""}`} {
		_, err = executor.Execute(context.Background(), contract.ExecuteRequest{ActionID: "mailjet.list_contacts", Credentials: credentials})
		providertest.AssertRuntimeCode(t, err, "connection_credential_invalid")
	}
}

func TestMailjetUpstreamErrorsAndRedaction(t *testing.T) {
	t.Parallel()

	for _, tc := range []struct {
		name   string
		status int
		body   string
		code   string
		want   int
	}{
		{"bad request", http.StatusBadRequest, `{"ErrorMessage":"invalid"}`, "invalid_input", http.StatusUnprocessableEntity},
		{"rate limited", http.StatusTooManyRequests, `{"ErrorMessage":"slow"}`, "rate_limited", http.StatusTooManyRequests},
		{"unauthorized", http.StatusUnauthorized, `{"ErrorMessage":"mj-secret rejected"}`, "provider_error", http.StatusBadGateway},
		{"server", http.StatusInternalServerError, ``, "provider_error", http.StatusBadGateway},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			executor := newMailjetTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
				w.WriteHeader(tc.status)
				_, _ = io.WriteString(w, tc.body)
			})
			_, err := executor.Execute(context.Background(), contract.ExecuteRequest{
				ActionID: "mailjet.list_contacts", Credentials: mailjetCredentials,
			})
			providertest.RequireRuntimeStatus(t, err, tc.code, tc.want)
			if strings.Contains(err.Error(), "mj-secret") || strings.Contains(err.Error(), "mj-key") {
				t.Fatalf("credential leaked in error: %v", err)
			}
		})
	}
}
