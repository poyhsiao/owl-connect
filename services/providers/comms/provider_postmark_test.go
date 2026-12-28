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

const postmarkTestCredentials = `{"apiKey":"postmark-secret"}`

func newPostmarkTestExecutor(t *testing.T, handler http.HandlerFunc) *postmarkExecutor {
	t.Helper()
	server := providertest.NewProviderTestServer(t, handler)
	executor := NewPostmarkExecutor()
	executor.client, executor.baseURL = server.Client(), server.URL
	return executor
}

func TestPostmarkActions(t *testing.T) {
	t.Parallel()

	cases := []struct {
		action string
		input  map[string]any
		method string
		path   string
		query  string
	}{
		{"postmark.get_server", map[string]any{}, http.MethodGet, "/server", ""},
		{"postmark.send_email", map[string]any{"From": "a@example.com", "To": "b@example.com", "Subject": "Hi"}, http.MethodPost, "/email", ""},
		{"postmark.send_email_with_template", map[string]any{"From": "a@example.com", "To": "b@example.com", "TemplateModel": map[string]any{}}, http.MethodPost, "/email/withTemplate", ""},
		{"postmark.send_batch_with_templates", map[string]any{"Messages": []any{map[string]any{"From": "a@example.com"}}}, http.MethodPost, "/email/batchWithTemplates", ""},
		{"postmark.search_outbound_messages", map[string]any{"count": float64(5), "metadata": map[string]any{"order": "42"}}, http.MethodGet, "/messages/outbound", "count=5&metadata_order=42"},
		{"postmark.get_outbound_message_details", map[string]any{"messageId": "m1"}, http.MethodGet, "/messages/outbound/m1/details", ""},
		{"postmark.get_bounces", map[string]any{"count": float64(3), "inactive": true}, http.MethodGet, "/bounces", "count=3&inactive=true"},
		{"postmark.list_templates", map[string]any{"count": float64(10)}, http.MethodGet, "/templates", "count=10"},
		{"postmark.get_template", map[string]any{"templateIdOrAlias": "tpl1"}, http.MethodGet, "/templates/tpl1", ""},
		{"postmark.create_template", map[string]any{"Name": "Welcome"}, http.MethodPost, "/templates", ""},
		{"postmark.edit_template", map[string]any{"templateIdOrAlias": "tpl1", "Name": "Welcome 2"}, http.MethodPut, "/templates/tpl1", ""},
		{"postmark.validate_template", map[string]any{"TestRenderModel": map[string]any{}}, http.MethodPost, "/templates/validate", ""},
	}

	for _, tc := range cases {
		t.Run(tc.action, func(t *testing.T) {
			var method, path, query, token string
			var body map[string]any
			executor := newPostmarkTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
				method, path, query, token = r.Method, r.URL.Path, r.URL.RawQuery, r.Header.Get("x-postmark-server-token")
				if r.Method == http.MethodPost || r.Method == http.MethodPut {
					_ = json.NewDecoder(r.Body).Decode(&body)
				}
				_, _ = io.WriteString(w, `{"TotalCount":1}`)
			})
			out, err := executor.Execute(context.Background(), contract.ExecuteRequest{
				ActionID: tc.action, Input: tc.input, Credentials: postmarkTestCredentials,
			})
			if err != nil {
				t.Fatalf("execute: %v", err)
			}
			if method != tc.method || path != tc.path || query != tc.query || token != "postmark-secret" || out == nil {
				t.Fatalf("%s %s?%s token=%q out=%#v", method, path, query, token, out)
			}
			if tc.action == "postmark.edit_template" {
				if _, leaked := body["templateIdOrAlias"]; leaked {
					t.Fatalf("templateIdOrAlias leaked into body: %#v", body)
				}
			}
		})
	}
}

func TestPostmarkValidationAndErrors(t *testing.T) {
	t.Parallel()
	executor := newPostmarkTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusInternalServerError)
		_, _ = io.WriteString(w, `{"Message":"postmark-secret rejected","ErrorCode":10}`)
	})

	for _, tc := range []struct {
		action string
		input  map[string]any
	}{
		{"postmark.send_email", map[string]any{"From": "a@example.com"}},
		{"postmark.create_template", map[string]any{}},
		{"postmark.edit_template", map[string]any{}},
		{"postmark.get_outbound_message_details", map[string]any{}},
		{"postmark.get_template", map[string]any{}},
	} {
		_, err := executor.Execute(context.Background(), contract.ExecuteRequest{
			ActionID: tc.action, Input: tc.input, Credentials: postmarkTestCredentials,
		})
		providertest.AssertRuntimeCode(t, err, contract.ErrInvalidInput.Code)
	}
	_, err := executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID: "postmark.unknown", Credentials: postmarkTestCredentials,
	})
	providertest.AssertRuntimeCode(t, err, contract.ErrActionNotFound.Code)

	for _, credentials := range []string{"", "bad", `{}`, `{"apiKey":" "}`} {
		_, err = executor.Execute(context.Background(), contract.ExecuteRequest{
			ActionID: "postmark.get_server", Credentials: credentials,
		})
		providertest.AssertRuntimeCode(t, err, contract.ErrCredentialInvalid.Code)
	}
	_, err = executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID: "postmark.get_server", Credentials: postmarkTestCredentials,
	})
	providertest.AssertRuntimeCode(t, err, "provider_error")
	if strings.Contains(err.Error(), "postmark-secret") {
		t.Fatalf("secret leaked: %v", err)
	}

	limited := newPostmarkTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusTooManyRequests)
		_, _ = io.WriteString(w, `{"Message":"slow down"}`)
	})
	_, err = limited.Execute(context.Background(), contract.ExecuteRequest{
		ActionID: "postmark.get_server", Credentials: postmarkTestCredentials,
	})
	providertest.RequireRuntimeStatus(t, err, "rate_limited", http.StatusTooManyRequests)
}
