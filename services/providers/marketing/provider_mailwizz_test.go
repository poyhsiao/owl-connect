package marketing

import (
	"context"
	"io"
	"net/http"
	"net/url"
	"strings"
	"testing"

	"app/services/contract"
	"app/services/providers/providertest"
)

const mailwizzCredentials = `{"apiKey":"wizz-secret","baseUrl":"https://wizz.example.com/api"}`

func newMailwizzTestExecutor(t *testing.T, handler http.HandlerFunc) *mailwizzExecutor {
	t.Helper()
	server := providertest.NewProviderTestServer(t, handler)
	executor := NewMailwizzExecutor()
	executor.client, executor.baseURL, executor.AllowPrivateNetwork = server.Client(), server.URL, true

	return executor
}

func TestMailwizzActions(t *testing.T) {
	t.Parallel()

	var apiKey string
	var calls []string
	var formValues url.Values
	executor := newMailwizzTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		apiKey = r.Header.Get("x-api-key")
		calls = append(calls, r.Method+" "+r.URL.RequestURI())
		if r.Method == http.MethodPost {
			_ = r.ParseForm()
			formValues = r.PostForm
		}
		_, _ = io.WriteString(w, `{"status":"success"}`)
	})
	cases := []struct {
		action string
		input  map[string]any
	}{
		{"mailwizz.list_lists", map[string]any{"page": 1, "perPage": 20}},
		{"mailwizz.get_list", map[string]any{"listUid": "l1"}},
		{"mailwizz.list_subscribers", map[string]any{"listUid": "l1"}},
		{"mailwizz.get_subscriber", map[string]any{"listUid": "l1", "subscriberUid": "s1"}},
		{"mailwizz.create_or_update_subscriber", map[string]any{
			"listUid": "l1", "email": "a@b.com", "fields": map[string]any{"FNAME": "Ada"},
		}},
		{"mailwizz.unsubscribe_subscriber", map[string]any{"listUid": "l1", "subscriberUid": "s1"}},
	}
	for _, tc := range cases {
		if _, err := executor.Execute(context.Background(), contract.ExecuteRequest{
			ActionID: tc.action, Input: tc.input, Credentials: mailwizzCredentials,
		}); err != nil {
			t.Fatalf("%s: %v", tc.action, err)
		}
	}
	if apiKey != "wizz-secret" {
		t.Fatalf("api key = %q", apiKey)
	}
	if calls[0] != "GET /lists?page=1&per_page=20" {
		t.Fatalf("list call = %q", calls[0])
	}
	if formValues.Get("EMAIL") != "a@b.com" || formValues.Get("FNAME") != "Ada" {
		t.Fatalf("form = %#v", formValues)
	}
	if calls[5] != "PUT /lists/l1/subscribers/s1/unsubscribe" {
		t.Fatalf("unsubscribe call = %q", calls[5])
	}
}

func TestMailwizzValidationAndCredentialErrors(t *testing.T) {
	t.Parallel()

	executor := newMailwizzTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		t.Errorf("unexpected request %s %s", r.Method, r.URL.Path)
	})
	for _, request := range []contract.ExecuteRequest{
		{ActionID: "mailwizz.get_list"},
		{ActionID: "mailwizz.get_subscriber", Input: map[string]any{"listUid": "l1"}},
		{ActionID: "mailwizz.create_or_update_subscriber", Input: map[string]any{"listUid": "l1"}},
	} {
		request.Credentials = mailwizzCredentials
		_, err := executor.Execute(context.Background(), request)
		providertest.RequireRuntimeStatus(t, err, "invalid_input", http.StatusUnprocessableEntity)
	}
	_, err := executor.Execute(context.Background(), contract.ExecuteRequest{ActionID: "mailwizz.unknown", Credentials: mailwizzCredentials})
	providertest.RequireRuntimeStatus(t, err, "action_not_found", http.StatusNotFound)
	for _, credentials := range []string{`{}`, `{"apiKey":"wizz-secret"}`} {
		_, err = executor.Execute(context.Background(), contract.ExecuteRequest{ActionID: "mailwizz.list_lists", Credentials: credentials})
		providertest.AssertRuntimeCode(t, err, "connection_credential_invalid")
	}
}

func TestMailwizzUpstreamErrorsAndRedaction(t *testing.T) {
	t.Parallel()

	for _, tc := range []struct {
		name   string
		status int
		body   string
		code   string
		want   int
	}{
		{"bad request", http.StatusBadRequest, `{"error":"invalid"}`, "invalid_input", http.StatusUnprocessableEntity},
		{"rate limited", http.StatusTooManyRequests, `{"message":"slow"}`, "rate_limited", http.StatusTooManyRequests},
		{"unauthorized", http.StatusUnauthorized, `{"message":"wizz-secret rejected"}`, "provider_error", http.StatusBadGateway},
		{"server", http.StatusInternalServerError, ``, "provider_error", http.StatusBadGateway},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			executor := newMailwizzTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
				w.WriteHeader(tc.status)
				_, _ = io.WriteString(w, tc.body)
			})
			_, err := executor.Execute(context.Background(), contract.ExecuteRequest{
				ActionID: "mailwizz.list_lists", Credentials: mailwizzCredentials,
			})
			providertest.RequireRuntimeStatus(t, err, tc.code, tc.want)
			if strings.Contains(err.Error(), "wizz-secret") {
				t.Fatalf("credential leaked in error: %v", err)
			}
		})
	}
}
