package productivity

import (
	"context"
	"io"
	"net/http"
	"strings"
	"testing"

	"app/services/contract"
	"app/services/providers/providertest"
)

const formsiteTestCredentials = `{"apiKey":"secret","apiBaseUrl":"https://fs8.formsite.com/api/v2","userDir":"myuser"}`

func formsiteTestExecutor(t *testing.T, handler http.HandlerFunc) *formsiteExecutor {
	t.Helper()

	server := providertest.NewProviderTestServer(t, handler)
	executor := NewFormsiteExecutor()
	executor.client, executor.baseURL = server.Client(), server.URL

	return executor
}

func formsiteExecute(executor *formsiteExecutor, action string, input map[string]any, credentials string) (any, error) {
	return executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID:    action,
		Input:       input,
		Credentials: credentials,
	})
}

func TestFormsiteListFormsAndGetForm(t *testing.T) {
	t.Parallel()
	var path, authorization string
	executor := formsiteTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		path, authorization = r.URL.EscapedPath(), r.Header.Get("Authorization")
		_, _ = io.WriteString(w, `{"forms":[{"id":1,"name":"Contact"}]}`)
	})

	out, err := formsiteExecute(executor, "formsite.list_forms", nil, formsiteTestCredentials)
	if err != nil {
		t.Fatalf("list_forms: %v", err)
	}
	if path != "/myuser/forms" || authorization != "bearer secret" {
		t.Fatalf("request = %s %q", path, authorization)
	}
	if len(out.(map[string]any)["forms"].([]any)) != 1 {
		t.Fatalf("output = %#v", out)
	}
	out, err = formsiteExecute(executor, "formsite.get_form", map[string]any{"form_dir": "f/1"}, formsiteTestCredentials)
	if err != nil || path != "/myuser/forms/f%2F1" || out.(map[string]any)["form"].(map[string]any)["name"] != "Contact" {
		t.Fatalf("get_form: path=%s out=%#v err=%v", path, out, err)
	}
}

func TestFormsiteWebhooks(t *testing.T) {
	t.Parallel()
	var method, contentType string
	var body []byte
	executor := formsiteTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		method = r.Method
		contentType, body = r.Header.Get("Content-Type"), nil
		body, _ = io.ReadAll(r.Body)
		if method == http.MethodGet {
			_, _ = io.WriteString(w, `{"webhooks":[{"event":"form_submitted","url":"https://example.com/hook"}]}`)
			return
		}
		if method == http.MethodPost {
			_, _ = io.WriteString(w, `{"webhook":{"event":"form_submitted","url":"https://example.com/hook"}}`)
			return
		}
		_, _ = io.WriteString(w, `{}`)
	})

	out, err := formsiteExecute(executor, "formsite.list_webhooks", map[string]any{"form_dir": "f1"}, formsiteTestCredentials)
	if err != nil || len(out.(map[string]any)["webhooks"].([]any)) != 1 {
		t.Fatalf("list_webhooks: out=%#v err=%v", out, err)
	}
	out, err = formsiteExecute(executor, "formsite.upsert_webhook", map[string]any{
		"form_dir": "f1", "event": "form_submitted", "url": "https://example.com/hook", "handshake_key": "hk",
	}, formsiteTestCredentials)
	if err != nil || out.(map[string]any)["webhook"].(map[string]any)["event"] != "form_submitted" {
		t.Fatalf("upsert_webhook: out=%#v err=%v", out, err)
	}
	if !strings.Contains(contentType, "application/x-www-form-urlencoded") ||
		!strings.Contains(string(body), "handshake_key=hk") {
		t.Fatalf("upsert body = %s content-type=%q", body, contentType)
	}
	out, err = formsiteExecute(executor, "formsite.delete_webhook", map[string]any{
		"form_dir": "f1", "url": "https://example.com/hook",
	}, formsiteTestCredentials)
	if err != nil || method != http.MethodDelete || out.(map[string]any)["deleted"] != true {
		t.Fatalf("delete_webhook: method=%s out=%#v err=%v", method, out, err)
	}
}

func TestFormsiteValidationAndErrors(t *testing.T) {
	t.Parallel()
	executor := formsiteTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		t.Errorf("unexpected upstream call")
	})
	for _, test := range []struct {
		action string
		input  map[string]any
	}{
		{"formsite.get_form", nil},
		{"formsite.get_form_items", nil},
		{"formsite.get_form_results", nil},
		{"formsite.upsert_webhook", map[string]any{"form_dir": "f1", "event": "form_submitted"}},
	} {
		_, err := formsiteExecute(executor, test.action, test.input, formsiteTestCredentials)
		providertest.AssertRuntimeCode(t, err, "invalid_input")
	}
	_, err := formsiteExecute(executor, "formsite.unknown", nil, formsiteTestCredentials)
	providertest.AssertRuntimeCode(t, err, "action_not_found")
	for _, credentials := range []string{`{}`, `{"apiKey":"secret"}`} {
		_, err := formsiteExecute(executor, "formsite.list_forms", nil, credentials)
		providertest.RequireRuntimeStatus(t, err, "connection_credential_invalid", http.StatusUnprocessableEntity)
	}

	for _, test := range []struct {
		status int
		body   string
		code   string
	}{
		{http.StatusTooManyRequests, `{"message":"slow down"}`, "rate_limited"},
		{http.StatusUnauthorized, `{"message":"bad secret"}`, "provider_error"},
		{http.StatusNotFound, `{"message":"missing form"}`, "invalid_input"},
		{http.StatusOK, `not json`, "provider_error"},
	} {
		executor := formsiteTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
			w.WriteHeader(test.status)
			_, _ = io.WriteString(w, test.body)
		})
		_, err := formsiteExecute(executor, "formsite.get_form", map[string]any{"form_dir": "f1"}, formsiteTestCredentials)
		providertest.AssertRuntimeCode(t, err, test.code)
		if err != nil && strings.Contains(err.Error(), "secret") {
			t.Fatalf("secret leaked: %v", err)
		}
	}
}
