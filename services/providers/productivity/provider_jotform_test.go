package productivity

import (
	"context"
	"net/http"
	"strings"
	"testing"

	"app/services/contract"
	"app/services/providers/providertest"
)

const jotformTestCredentials = `{"apiKey":"secret"}`

func newJotformTestExecutor(t *testing.T, handler http.HandlerFunc) *JotformExecutor {
	t.Helper()
	server := providertest.NewProviderTestServer(t, handler)
	return &JotformExecutor{Client: server.Client(), BaseURL: server.URL}
}

func TestJotformActions(t *testing.T) {
	t.Parallel()

	executor := newJotformTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		if got := r.Header.Get("APIKEY"); got != "secret" {
			t.Errorf("APIKEY = %q", got)
		}
		switch {
		case r.URL.Path == "/user":
			_, _ = w.Write([]byte(`{"responseCode":200,"content":{"username":"ada","email":"ada@example.test"}}`))
		case r.URL.Path == "/user/forms":
			_, _ = w.Write([]byte(`{"responseCode":200,"resultSet":1,"content":[{"id":"1","title":"Contact"}]}`))
		case r.URL.Path == "/form/1":
			_, _ = w.Write([]byte(`{"responseCode":200,"content":{"id":"1","title":"Contact"}}`))
		case r.URL.Path == "/form/1/questions":
			_, _ = w.Write([]byte(`{"responseCode":200,"content":{"1":{"type":"control_textbox"}}}`))
		case r.URL.Path == "/form/1/submissions" && r.Method == http.MethodGet:
			_, _ = w.Write([]byte(`{"responseCode":200,"content":[{"id":"s1","created_at":"2026-01-01"}]}`))
		case r.URL.Path == "/form/1/submissions" && r.Method == http.MethodPost:
			if err := r.ParseForm(); err != nil || r.Form.Get("submission[1]") != "Ada" {
				t.Errorf("form = %v, %v", r.Form, err)
			}
			_, _ = w.Write([]byte(`{"responseCode":200,"content":{"submissionID":"s2","URL":"https://example.test/s2"}}`))
		case r.URL.Path == "/submission/s1":
			_, _ = w.Write([]byte(`{"responseCode":200,"content":{"id":"s1"}}`))
		default:
			t.Errorf("request = %s %s", r.Method, r.URL.String())
			w.WriteHeader(http.StatusNotFound)
		}
	})

	cases := []struct {
		action string
		input  map[string]any
		key    string
	}{
		{"jotform.get_current_user", nil, "user"},
		{"jotform.list_forms", map[string]any{"limit": 10}, "forms"},
		{"jotform.get_form", map[string]any{"formId": "1"}, "form"},
		{"jotform.list_form_questions", map[string]any{"formId": "1"}, "questions"},
		{"jotform.list_form_submissions", map[string]any{"formId": "1"}, "submissions"},
		{"jotform.get_submission", map[string]any{"submissionId": "s1"}, "submission"},
	}
	for _, test := range cases {
		out, err := executor.Execute(context.Background(), contract.ExecuteRequest{
			ActionID: test.action, Credentials: jotformTestCredentials, Input: test.input,
		})
		if err != nil || out.(map[string]any)[test.key] == nil {
			t.Fatalf("%s = %#v, %v", test.action, out, err)
		}
	}
	out, err := executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID: "jotform.create_submission", Credentials: jotformTestCredentials,
		Input: map[string]any{"formId": "1", "answers": map[string]any{"1": "Ada"}},
	})
	if err != nil || out.(map[string]any)["submissionId"] != "s2" {
		t.Fatalf("create_submission = %#v, %v", out, err)
	}
}

func TestJotformValidationCredentialAndErrors(t *testing.T) {
	t.Parallel()

	executor := newJotformTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusForbidden)
		_, _ = w.Write([]byte(`{"responseCode":403,"message":"api secret denied"}`))
	})
	for _, req := range []contract.ExecuteRequest{
		{ActionID: "jotform.get_form", Credentials: jotformTestCredentials},
		{ActionID: "jotform.create_submission", Credentials: jotformTestCredentials, Input: map[string]any{"formId": "1"}},
		{ActionID: "jotform.list_forms", Credentials: jotformTestCredentials, Input: map[string]any{"limit": 0}},
	} {
		_, err := executor.Execute(context.Background(), req)
		providertest.AssertRuntimeCode(t, err, contract.ErrInvalidInput.Code)
	}
	for _, credentials := range []string{"", "not json", `{"apiKey":""}`} {
		_, err := executor.Execute(context.Background(), contract.ExecuteRequest{
			ActionID: "jotform.get_current_user", Credentials: credentials,
		})
		providertest.RequireRuntimeStatus(t, err, "connection_credential_invalid", http.StatusUnprocessableEntity)
	}
	_, err := executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID: "jotform.get_current_user", Credentials: jotformTestCredentials,
	})
	providertest.AssertRuntimeCode(t, err, contract.ErrProviderRequest.Code)
	if strings.Contains(err.Error(), "secret") {
		t.Fatalf("secret leaked: %v", err)
	}
	_, err = executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID: "jotform.unknown", Credentials: jotformTestCredentials,
	})
	providertest.RequireRuntimeStatus(t, err, contract.ErrActionNotFound.Code, http.StatusNotFound)
}
