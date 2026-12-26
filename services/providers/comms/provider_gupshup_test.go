package comms

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"net/url"
	"strings"
	"testing"

	"app/services/contract"
	"app/services/providers/providertest"
)

const gupshupTestCredentials = `{"apiKey":"gup_secret","appId":"app_1"}`

func newGupshupTestExecutor(t *testing.T, handler http.HandlerFunc) *gupshupExecutor {
	t.Helper()

	server := providertest.NewProviderTestServer(t, handler)
	executor := NewGupshupExecutor()
	executor.client, executor.baseURL = server.Client(), server.URL

	return executor
}

func TestGupshupMessagingAndTemplates(t *testing.T) {
	t.Parallel()

	var seen []string
	var form url.Values
	executor := newGupshupTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		seen = append(seen, r.Method+" "+r.URL.RequestURI())
		if r.Header.Get("apikey") != "gup_secret" {
			t.Errorf("apikey = %q", r.Header.Get("apikey"))
		}
		_ = r.ParseForm()
		form = r.Form
		_, _ = io.WriteString(w, `{"message":"sent"}`)
	})

	_, err := executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID: "gupshup.send_text_message", Credentials: gupshupTestCredentials,
		Input: map[string]any{"source": "12345", "destination": "886123456", "appName": "MyApp", "text": "hi"},
	})
	if err != nil {
		t.Fatalf("send_text_message: %v", err)
	}
	var message map[string]any
	if err := json.Unmarshal([]byte(form.Get("message")), &message); err != nil ||
		form.Get("channel") != "whatsapp" || form.Get("src.name") != "MyApp" ||
		message["type"] != "text" || message["text"] != "hi" {
		t.Fatalf("form = %#v", form)
	}
	_, err = executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID: "gupshup.send_template_message", Credentials: gupshupTestCredentials,
		Input: map[string]any{
			"source": "12345", "destination": "886123456", "appName": "MyApp",
			"templateId": "tpl_1", "parameters": []any{"Alice"},
		},
	})
	if err != nil {
		t.Fatalf("send_template_message: %v", err)
	}
	if form.Get("template") != `{"id":"tpl_1","params":["Alice"]}` {
		t.Fatalf("template = %q", form.Get("template"))
	}
	_, err = executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID: "gupshup.list_templates", Credentials: gupshupTestCredentials,
		Input: map[string]any{"pageNo": 1, "pageSize": 10},
	})
	if err != nil {
		t.Fatalf("list_templates: %v", err)
	}
	if len(seen) != 3 || seen[0] != "POST /wa/api/v1/msg" ||
		!strings.Contains(seen[2], "pageNo=1") || !strings.Contains(seen[2], "pageSize=10") {
		t.Fatalf("seen = %#v", seen)
	}
}

func TestGupshupValidationAndErrors(t *testing.T) {
	t.Parallel()

	executor := newGupshupTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusBadRequest)
		_, _ = io.WriteString(w, `{"message":{"message":"bad app gup_secret"}}`)
	})

	_, err := executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID: "gupshup.send_text_message", Credentials: gupshupTestCredentials,
	})
	providertest.AssertRuntimeCode(t, err, contract.ErrInvalidInput.Code)

	for _, credentials := range []string{"", "not-json", `{"apiKey":"x"}`, `{"apiKey":"x","appId":""}`} {
		_, err = executor.Execute(context.Background(), contract.ExecuteRequest{
			ActionID: "gupshup.list_templates", Credentials: credentials,
		})
		providertest.RequireRuntimeStatus(t, err, contract.ErrCredentialInvalid.Code, http.StatusUnprocessableEntity)
	}
	_, err = executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID: "gupshup.list_templates", Credentials: gupshupTestCredentials,
	})
	providertest.RequireRuntimeStatus(t, err, "provider_error", http.StatusBadRequest)
	var runtimeError *contract.RuntimeError
	if !errors.As(err, &runtimeError) || strings.Contains(runtimeError.Message, "gup_secret") ||
		!strings.Contains(runtimeError.Message, "[REDACTED]") {
		t.Fatalf("error leaked secret: %v", err)
	}
	_, err = executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID: "gupshup.unknown", Credentials: gupshupTestCredentials,
	})
	providertest.AssertRuntimeCode(t, err, contract.ErrActionNotFound.Code)
}
