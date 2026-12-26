package comms

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"strings"
	"testing"

	"app/services/contract"
	"app/services/providers/providertest"
)

const httpsmsTestCredentials = `{"apiKey":"sms-secret-key"}`

func newHttpsmsTestExecutor(t *testing.T, handler http.HandlerFunc) *httpsmsExecutor {
	t.Helper()

	server := providertest.NewProviderTestServer(t, handler)
	executor := NewHttpsmsExecutor()
	executor.client, executor.baseURL = server.Client(), server.URL

	return executor
}

func TestHttpsmsUserAndBilling(t *testing.T) {
	t.Parallel()

	var gotKey string
	executor := newHttpsmsTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		gotKey = r.Header.Get("x-api-key")
		switch r.URL.Path {
		case "/users/me":
			_, _ = io.WriteString(w, `{"status":"success","message":"ok","data":{"id":"u1","email":"a@example.com","api_key":"sms-secret-key"}}`)
		case "/billing/usage":
			_, _ = io.WriteString(w, `{"status":"success","data":{"sent_messages":12,"total_cost":3}}`)
		case "/billing/usage-history":
			if r.URL.Query().Get("limit") != "10" {
				t.Errorf("limit = %q", r.URL.Query().Get("limit"))
			}
			_, _ = io.WriteString(w, `{"status":"success","data":[{"id":"h1","sent_messages":4}]}`)
		default:
			t.Errorf("unexpected path %s", r.URL.Path)
		}
	})

	user, err := executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID: "httpsms.get_current_user", Input: map[string]any{}, Credentials: httpsmsTestCredentials,
	})
	if err != nil {
		t.Fatalf("get_current_user: %v", err)
	}
	data := user.(map[string]any)["user"].(map[string]any)
	if data["email"] != "a@example.com" {
		t.Fatalf("user = %#v", data)
	}
	if _, leaked := data["api_key"]; leaked {
		t.Fatalf("user data leaked api_key: %#v", data)
	}
	if gotKey != "sms-secret-key" || user.(map[string]any)["status"] != "success" {
		t.Fatalf("key=%q user=%#v", gotKey, user)
	}

	usage, err := executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID: "httpsms.get_billing_usage", Input: map[string]any{}, Credentials: httpsmsTestCredentials,
	})
	if err != nil || usage.(map[string]any)["usage"].(map[string]any)["sent_messages"] != float64(12) {
		t.Fatalf("get_billing_usage = %#v, %v", usage, err)
	}
	history, err := executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID: "httpsms.list_billing_usage_history", Input: map[string]any{"limit": float64(10)},
		Credentials: httpsmsTestCredentials,
	})
	if err != nil || len(history.(map[string]any)["usages"].([]any)) != 1 {
		t.Fatalf("list_billing_usage_history = %#v, %v", history, err)
	}
}

func TestHttpsmsMessagesPhonesAndThreads(t *testing.T) {
	t.Parallel()

	var gotMethod, gotPath string
	var gotBody map[string]any
	executor := newHttpsmsTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		gotMethod, gotPath = r.Method, r.URL.EscapedPath()
		raw, _ := io.ReadAll(r.Body)
		if len(raw) > 0 {
			_ = json.Unmarshal(raw, &gotBody)
		} else {
			gotBody = nil
		}
		switch {
		case r.URL.Path == "/phones":
			_, _ = io.WriteString(w, `{"status":"success","data":[{"id":"p1","phone_number":"+15550001111"}]}`)
		case r.URL.Path == "/messages/send":
			_, _ = io.WriteString(w, `{"status":"success","data":{"id":"m1","content":"hi"}}`)
		case r.URL.Path == "/messages" && r.Method == http.MethodGet:
			if r.URL.Query().Get("owner") != "+15550001111" || r.URL.Query().Get("contact") != "+15550002222" {
				t.Errorf("query = %s", r.URL.RawQuery)
			}
			_, _ = io.WriteString(w, `{"status":"success","data":[{"id":"m1","request_id":null}]}`)
		case r.URL.Path == "/message-threads":
			_, _ = io.WriteString(w, `{"status":"success","data":[{"id":"t1","is_archived":false}]}`)
		case strings.HasPrefix(r.URL.Path, "/messages/"):
			if r.Method == http.MethodDelete {
				_, _ = io.WriteString(w, ``)
			} else {
				_, _ = io.WriteString(w, `{"status":"success","data":{"id":"m1"}}`)
			}
		default:
			t.Errorf("unexpected request %s %s", r.Method, r.URL.Path)
		}
	})

	phones, err := executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID: "httpsms.list_phones", Input: map[string]any{"query": "pixel"}, Credentials: httpsmsTestCredentials,
	})
	if err != nil || phones.(map[string]any)["phones"].([]any)[0].(map[string]any)["phone_number"] != "+15550001111" {
		t.Fatalf("list_phones = %#v, %v", phones, err)
	}

	sent, err := executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID: "httpsms.send_message",
		Input: map[string]any{
			"from": "+15550001111", "to": "+15550002222", "content": "hi", "requestId": "req-1",
			"encrypted": false, "attachments": []any{"https://example.com/a.png"},
		},
		Credentials: httpsmsTestCredentials,
	})
	if err != nil || sent.(map[string]any)["message"].(map[string]any)["id"] != "m1" {
		t.Fatalf("send_message = %#v, %v", sent, err)
	}
	if gotBody["request_id"] != "req-1" || gotBody["from"] != "+15550001111" {
		t.Fatalf("send body = %#v", gotBody)
	}

	_, err = executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID:    "httpsms.list_messages",
		Input:       map[string]any{"owner": "+15550001111", "contact": "+15550002222"},
		Credentials: httpsmsTestCredentials,
	})
	if err != nil {
		t.Fatalf("list_messages: %v", err)
	}
	_, err = executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID: "httpsms.list_message_threads", Input: map[string]any{"owner": "+15550001111"},
		Credentials: httpsmsTestCredentials,
	})
	if err != nil {
		t.Fatalf("list_message_threads: %v", err)
	}
	_, err = executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID: "httpsms.get_message", Input: map[string]any{"messageId": "m/1"}, Credentials: httpsmsTestCredentials,
	})
	if err != nil || gotPath != "/messages/m%2F1" {
		t.Fatalf("get_message path = %q, err = %v", gotPath, err)
	}
	deleted, err := executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID: "httpsms.delete_message", Input: map[string]any{"messageId": "m1"}, Credentials: httpsmsTestCredentials,
	})
	if err != nil || gotMethod != http.MethodDelete || deleted.(map[string]any)["deleted"] != true {
		t.Fatalf("delete_message = %#v, %s, %v", deleted, gotMethod, err)
	}
}

func TestHttpsmsInputValidation(t *testing.T) {
	t.Parallel()

	executor := newHttpsmsTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		t.Errorf("unexpected request %s", r.URL.Path)
	})
	for _, test := range []struct {
		name   string
		action string
		input  map[string]any
	}{
		{"missing from", "httpsms.send_message", map[string]any{"to": "+1", "content": "hi"}},
		{"limit too high", "httpsms.list_phones", map[string]any{"limit": float64(21)}},
		{"negative skip", "httpsms.list_billing_usage_history", map[string]any{"skip": float64(-1)}},
		{"missing owner", "httpsms.list_message_threads", map[string]any{}},
		{"missing contact", "httpsms.list_messages", map[string]any{"owner": "+1"}},
		{"missing messageId", "httpsms.get_message", map[string]any{}},
		{"missing messageId delete", "httpsms.delete_message", map[string]any{}},
	} {
		t.Run(test.name, func(t *testing.T) {
			t.Parallel()
			_, err := executor.Execute(context.Background(), contract.ExecuteRequest{
				ActionID: test.action, Input: test.input, Credentials: httpsmsTestCredentials,
			})
			providertest.RequireRuntimeStatus(t, err, "invalid_input", http.StatusUnprocessableEntity)
		})
	}
}

func TestHttpsmsCredentialAndUpstreamErrors(t *testing.T) {
	t.Parallel()

	executor := newHttpsmsTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		t.Errorf("unexpected request %s", r.URL.Path)
	})
	for _, credentials := range []string{"", "not json", `{"apiKey":"  "}`} {
		_, err := executor.Execute(context.Background(), contract.ExecuteRequest{
			ActionID: "httpsms.get_current_user", Input: map[string]any{}, Credentials: credentials,
		})
		providertest.RequireRuntimeStatus(t, err, "connection_credential_invalid", http.StatusUnprocessableEntity)
	}

	for _, test := range []struct {
		name   string
		status int
		body   string
		code   string
		want   int
	}{
		{"rate limited", http.StatusTooManyRequests, `{"message":"sms-secret-key slow"}`, "rate_limited", 429},
		{"unauthorized", http.StatusUnauthorized, `{"message":"bad sms-secret-key"}`, "provider_error", 502},
		{"validation error", http.StatusUnprocessableEntity, `{"data":{"from":["invalid"]}}`, "provider_error", 400},
		{"server error", http.StatusInternalServerError, ``, "provider_error", 502},
	} {
		t.Run(test.name, func(t *testing.T) {
			t.Parallel()
			server := newHttpsmsTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
				w.WriteHeader(test.status)
				_, _ = io.WriteString(w, test.body)
			})
			_, err := server.Execute(context.Background(), contract.ExecuteRequest{
				ActionID: "httpsms.get_current_user", Input: map[string]any{}, Credentials: httpsmsTestCredentials,
			})
			providertest.RequireRuntimeStatus(t, err, test.code, test.want)
			var runtimeError *contract.RuntimeError
			if errors.As(err, &runtimeError) && strings.Contains(runtimeError.Message, "sms-secret-key") {
				t.Fatalf("error leaked key: %v", err)
			}
		})
	}
}

func TestHttpsmsUnknownAction(t *testing.T) {
	t.Parallel()

	_, err := NewHttpsmsExecutor().Execute(context.Background(), contract.ExecuteRequest{ActionID: "httpsms.nope"})
	providertest.RequireRuntimeStatus(t, err, "action_not_found", http.StatusNotFound)
}
