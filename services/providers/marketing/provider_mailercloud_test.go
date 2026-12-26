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

const mailercloudCredentials = `{"apiKey":"cloud-secret"}`

func newMailercloudTestExecutor(t *testing.T, handler http.HandlerFunc) *mailercloudExecutor {
	t.Helper()
	server := providertest.NewProviderTestServer(t, handler)
	executor := NewMailercloudExecutor()
	executor.client, executor.baseURL = server.Client(), server.URL

	return executor
}

func TestMailercloudActions(t *testing.T) {
	t.Parallel()

	var authorization string
	var bodies = map[string]map[string]any{}
	executor := newMailercloudTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		authorization = r.Header.Get("Authorization")
		if r.Body != nil {
			body := map[string]any{}
			_ = json.NewDecoder(r.Body).Decode(&body)
			bodies[r.Method+" "+r.URL.Path] = body
		}
		_, _ = io.WriteString(w, `{"success":true}`)
	})
	cases := []struct {
		action string
		input  map[string]any
	}{
		{"mailercloud.create_contact", map[string]any{"email": "a@b.com", "list_id": 2}},
		{"mailercloud.create_list", map[string]any{"name": "News", "list_type": "regular"}},
		{"mailercloud.list_contact_properties", map[string]any{"page": 1, "limit": 10}},
		{"mailercloud.create_contact_property", map[string]any{"name": "Age", "type": "number"}},
		{"mailercloud.update_contact_property", map[string]any{"property_id": "p1", "name": "Years"}},
		{"mailercloud.delete_contact_property", map[string]any{"property_id": "p1"}},
	}
	for _, tc := range cases {
		if _, err := executor.Execute(context.Background(), contract.ExecuteRequest{
			ActionID: tc.action, Input: tc.input, Credentials: mailercloudCredentials,
		}); err != nil {
			t.Fatalf("%s: %v", tc.action, err)
		}
	}
	if authorization != "cloud-secret" {
		t.Fatalf("authorization = %q", authorization)
	}
	if bodies["POST /contacts"]["email"] != "a@b.com" || bodies["POST /contacts"]["list_id"] != float64(2) {
		t.Fatalf("create_contact body = %#v", bodies["POST /contacts"])
	}
	if bodies["PATCH /contact/property/p1"]["name"] != "Years" {
		t.Fatalf("update body = %#v", bodies["PATCH /contact/property/p1"])
	}
}

func TestMailercloudValidationAndCredentialErrors(t *testing.T) {
	t.Parallel()

	executor := newMailercloudTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		t.Errorf("unexpected request %s %s", r.Method, r.URL.Path)
	})
	for _, request := range []contract.ExecuteRequest{
		{ActionID: "mailercloud.update_contact_property"},
		{ActionID: "mailercloud.delete_contact_property"},
	} {
		request.Credentials = mailercloudCredentials
		_, err := executor.Execute(context.Background(), request)
		providertest.RequireRuntimeStatus(t, err, "invalid_input", http.StatusUnprocessableEntity)
	}
	_, err := executor.Execute(context.Background(), contract.ExecuteRequest{ActionID: "mailercloud.unknown", Credentials: mailercloudCredentials})
	providertest.RequireRuntimeStatus(t, err, "action_not_found", http.StatusNotFound)
	_, err = executor.Execute(context.Background(), contract.ExecuteRequest{ActionID: "mailercloud.create_list"})
	providertest.AssertRuntimeCode(t, err, "connection_credential_invalid")
}

func TestMailercloudUpstreamErrorsAndRedaction(t *testing.T) {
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
		{"unauthorized", http.StatusUnauthorized, `{"message":"cloud-secret rejected"}`, "provider_error", http.StatusBadGateway},
		{"server", http.StatusInternalServerError, ``, "provider_error", http.StatusBadGateway},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			executor := newMailercloudTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
				w.WriteHeader(tc.status)
				_, _ = io.WriteString(w, tc.body)
			})
			_, err := executor.Execute(context.Background(), contract.ExecuteRequest{
				ActionID: "mailercloud.create_list", Input: map[string]any{"name": "News"}, Credentials: mailercloudCredentials,
			})
			providertest.RequireRuntimeStatus(t, err, tc.code, tc.want)
			if strings.Contains(err.Error(), "cloud-secret") {
				t.Fatalf("credential leaked in error: %v", err)
			}
		})
	}
}
