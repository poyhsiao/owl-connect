package marketing

import (
	"context"
	"net/http"
	"net/url"
	"strings"
	"testing"

	"app/services/contract"
	"app/services/providers/providertest"
)

func formcarryTestExecutor(t *testing.T, handler http.HandlerFunc) *formcarryExecutor {
	t.Helper()
	server := providertest.NewProviderTestServer(t, handler)
	return &formcarryExecutor{client: server.Client(), baseURL: server.URL}
}

func formcarryExecute(e *formcarryExecutor, action string, input map[string]any) (any, error) {
	return e.Execute(context.Background(), contract.ExecuteRequest{
		ActionID:    action,
		Input:       input,
		Credentials: `{"apiKey":"fc-secret"}`,
	})
}

func TestFormcarryExecutorActions(t *testing.T) {
	t.Parallel()
	var method, path, key, contentType string
	var form, query url.Values
	e := formcarryTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		method, path, key, contentType = r.Method, r.URL.EscapedPath(), r.Header.Get("api_key"), r.Header.Get("content-type")
		query = r.URL.Query()
		if r.Method == http.MethodPut {
			_ = r.ParseForm()
			form = r.PostForm
		}
		_, _ = w.Write([]byte(`{"status":"ok"}`))
	})

	out, err := formcarryExecute(e, "formcarry.create_form", map[string]any{
		"name": "Sales", "email": "a@example.com", "retention": true, "returnParams": false,
	})
	if err != nil || method != http.MethodPut || path != "/api/form" || key != "fc-secret" {
		t.Fatalf("create_form: %v %s %s %s", err, method, path, key)
	}
	if !strings.HasPrefix(contentType, "application/x-www-form-urlencoded") || form.Get("name") != "Sales" || form.Get("retention") != "true" || form.Get("returnParams") != "false" {
		t.Fatalf("form = %#v content-type = %s", form, contentType)
	}
	if out.(map[string]any)["status"] != "ok" {
		t.Fatalf("out = %#v", out)
	}

	_, err = formcarryExecute(e, "formcarry.delete_form", map[string]any{"form_id": "f/1"})
	if err != nil || method != http.MethodDelete || path != "/api/form/f%2F1" {
		t.Fatalf("delete_form: %v %s %s", err, method, path)
	}

	_, err = formcarryExecute(e, "formcarry.list_submissions", map[string]any{"form_id": "f1", "limit": 10, "page": 2})
	if err != nil || method != http.MethodGet || path != "/api/form/f1/submissions" || query.Get("limit") != "10" || query.Get("page") != "2" {
		t.Fatalf("list_submissions: %v %s %s %#v", err, method, path, query)
	}
}

func TestFormcarryExecutorValidation(t *testing.T) {
	t.Parallel()
	e := formcarryTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		t.Errorf("unexpected upstream request: %s", r.URL)
	})
	_, err := formcarryExecute(e, "formcarry.unknown", nil)
	providertest.AssertRuntimeCode(t, err, "action_not_found")
	for _, tc := range []struct {
		action string
		input  map[string]any
	}{
		{"formcarry.create_form", map[string]any{"email": "a@example.com"}},
		{"formcarry.create_form", map[string]any{"name": "n"}},
		{"formcarry.delete_form", map[string]any{"form_id": ""}},
		{"formcarry.list_submissions", map[string]any{"form_id": "f", "limit": 51}},
		{"formcarry.list_submissions", map[string]any{"form_id": "f", "page": 0}},
	} {
		_, err = formcarryExecute(e, tc.action, tc.input)
		providertest.AssertRuntimeCode(t, err, "invalid_input")
	}
}

func TestFormcarryExecutorErrorsAndRedaction(t *testing.T) {
	t.Parallel()
	e := formcarryTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusUnauthorized)
		_, _ = w.Write([]byte(`{"message":"bad api_key fc-secret"}`))
	})
	_, err := formcarryExecute(e, "formcarry.list_submissions", map[string]any{"form_id": "f"})
	providertest.RequireRuntimeStatus(t, err, "provider_error", 502)
	if strings.Contains(err.Error(), "fc-secret") {
		t.Fatalf("secret leaked in error: %v", err)
	}

	e429 := formcarryTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusTooManyRequests)
		_, _ = w.Write([]byte(`{"message":"too many"}`))
	})
	_, err = formcarryExecute(e429, "formcarry.delete_form", map[string]any{"form_id": "f"})
	providertest.RequireRuntimeStatus(t, err, "rate_limited", 429)

	bad := formcarryTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		_, _ = w.Write([]byte(`["not-object"]`))
	})
	_, err = formcarryExecute(bad, "formcarry.delete_form", map[string]any{"form_id": "f"})
	providertest.AssertRuntimeCode(t, err, "provider_error")
}

func TestFormcarryExecutorCredentialErrors(t *testing.T) {
	t.Parallel()
	e := formcarryTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {})
	for _, credentials := range []string{"", "not-json", `{"apiKey":""}`} {
		_, err := e.Execute(context.Background(), contract.ExecuteRequest{
			ActionID: "formcarry.create_form", Credentials: credentials,
		})
		providertest.AssertRuntimeCode(t, err, "connection_credential_invalid")
	}
}
