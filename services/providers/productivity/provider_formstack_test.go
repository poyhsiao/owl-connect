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

func formstackTestExecutor(t *testing.T, handler http.HandlerFunc) *formstackExecutor {
	t.Helper()

	server := providertest.NewProviderTestServer(t, handler)
	executor := NewFormstackExecutor()
	executor.client, executor.baseURL = server.Client(), server.URL

	return executor
}

func formstackExecute(executor *formstackExecutor, action string, input map[string]any, credentials string) (any, error) {
	return executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID:    action,
		Input:       input,
		Credentials: credentials,
	})
}

func TestFormstackListFormsAndFields(t *testing.T) {
	t.Parallel()
	var path, authorization string
	var query map[string][]string
	executor := formstackTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		path, authorization, query = r.URL.Path, r.Header.Get("Authorization"), r.URL.Query()
		if strings.HasSuffix(path, "/fields") {
			_, _ = io.WriteString(w, `{"fields":[{"id":1}]}`)
			return
		}
		_, _ = io.WriteString(w, `{"page":{"page":1},"forms":[{"id":10,"name":"Contact"}]}`)
	})

	out, err := formstackExecute(executor, "formstack.list_forms", map[string]any{"pageNumber": float64(1), "pageSize": float64(10)}, `{"apiKey":"secret"}`)
	if err != nil {
		t.Fatalf("execute: %v", err)
	}
	if path != "/forms" || authorization != "Bearer secret" || query["pageSize"][0] != "10" {
		t.Fatalf("request = %s %q query=%#v", path, authorization, query)
	}
	if out.(map[string]any)["forms"].([]any)[0].(map[string]any)["name"] != "Contact" {
		t.Fatalf("output = %#v", out)
	}
	out, err = formstackExecute(executor, "formstack.list_form_fields", map[string]any{"formId": float64(10)}, `{"apiKey":"secret"}`)
	if err != nil || path != "/forms/10/fields" || len(out.(map[string]any)["fields"].([]any)) != 1 {
		t.Fatalf("fields: path=%s out=%#v err=%v", path, out, err)
	}
}

func TestFormstackSubmissions(t *testing.T) {
	t.Parallel()
	var method, path string
	var body []byte
	var header string
	executor := formstackTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		method, path = r.Method, r.URL.Path
		body, _ = io.ReadAll(r.Body)
		header = r.Header.Get("X-FS-Encryption-Password")
		_, _ = io.WriteString(w, `{"id":22,"data":{"name":"Ada"}}`)
	})

	out, err := formstackExecute(executor, "formstack.create_submission", map[string]any{
		"formId": float64(10), "fields": map[string]any{"1": "Ada"},
	}, `{"apiKey":"secret"}`)
	if err != nil {
		t.Fatalf("create: %v", err)
	}
	if method != http.MethodPost || path != "/forms/10/submissions" || !strings.Contains(string(body), `"fields"`) {
		t.Fatalf("create request = %s %s body=%s", method, path, body)
	}
	if out.(map[string]any)["submission"].(map[string]any)["id"] != float64(22) {
		t.Fatalf("create output = %#v", out)
	}
	out, err = formstackExecute(executor, "formstack.delete_submission", map[string]any{"submissionId": float64(22)}, `{"apiKey":"secret"}`)
	if err != nil || method != http.MethodDelete || path != "/submissions/22" || out.(map[string]any)["deleted"] != true {
		t.Fatalf("delete: method=%s path=%s out=%#v err=%v", method, path, out, err)
	}
	_, err = formstackExecute(executor, "formstack.get_submission", map[string]any{
		"submissionId": float64(22), "encryptionPassword": "enc-pass",
	}, `{"apiKey":"secret"}`)
	if err != nil || header != "enc-pass" {
		t.Fatalf("get_submission: header=%q err=%v", header, err)
	}
}

func TestFormstackValidationAndErrors(t *testing.T) {
	t.Parallel()
	executor := formstackTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		t.Errorf("unexpected upstream call")
	})
	for _, test := range []struct {
		action string
		input  map[string]any
	}{
		{"formstack.get_form", nil},
		{"formstack.get_form", map[string]any{"formId": float64(0)}},
		{"formstack.create_submission", nil},
		{"formstack.update_submission", nil},
		{"formstack.delete_submission", nil},
	} {
		_, err := formstackExecute(executor, test.action, test.input, `{"apiKey":"secret"}`)
		providertest.AssertRuntimeCode(t, err, "invalid_input")
	}
	_, err := formstackExecute(executor, "formstack.unknown", nil, `{"apiKey":"secret"}`)
	providertest.AssertRuntimeCode(t, err, "action_not_found")
	_, err = formstackExecute(executor, "formstack.list_forms", nil, `{}`)
	providertest.RequireRuntimeStatus(t, err, "connection_credential_invalid", http.StatusUnprocessableEntity)

	for _, test := range []struct {
		status int
		body   string
		code   string
	}{
		{http.StatusTooManyRequests, `{"error":"slow down"}`, "rate_limited"},
		{http.StatusUnauthorized, `{"error":"bad secret"}`, "provider_error"},
		{http.StatusBadRequest, `{"error":"invalid form"}`, "invalid_input"},
		{http.StatusOK, `not json`, "provider_error"},
	} {
		executor := formstackTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
			w.WriteHeader(test.status)
			_, _ = io.WriteString(w, test.body)
		})
		_, err := formstackExecute(executor, "formstack.list_forms", nil, `{"apiKey":"secret"}`)
		providertest.AssertRuntimeCode(t, err, test.code)
		if err != nil && strings.Contains(err.Error(), "secret") {
			t.Fatalf("secret leaked: %v", err)
		}
	}
}
