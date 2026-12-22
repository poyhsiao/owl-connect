package services

import (
	"context"
	"io"
	"net/http"
	"net/http/httptest"
	"testing"
)

func TestTwilioActions(t *testing.T) {
	t.Parallel()
	status := http.StatusOK
	var lastQuery string
	var lastForm map[string][]string
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		lastQuery = r.URL.RawQuery
		if user, pass, ok := r.BasicAuth(); !ok || user != "AC1" || pass != "token" {
			t.Errorf("basic auth = %q, %q, %v", user, pass, ok)
		}
		if err := r.ParseForm(); err != nil {
			t.Errorf("parse form: %v", err)
		}
		lastForm = r.PostForm
		if status != http.StatusOK {
			w.WriteHeader(status)
			_, _ = io.WriteString(w, `{"message":"denied","code":20003}`)
			return
		}
		switch {
		case r.URL.Path == "/2010-04-01/Accounts/AC1.json":
			_, _ = io.WriteString(w, `{"sid":"AC1","friendly_name":"Acme","status":"active","type":"Full"}`)
		case r.URL.Path == "/2010-04-01/Accounts/AC1/Messages.json" && r.Method == http.MethodPost:
			_, _ = io.WriteString(w, `{"sid":"SM2","account_sid":"AC1","status":"queued","to":"+1","from":"+2","body":"hi"}`)
		case r.URL.Path == "/2010-04-01/Accounts/AC1/Messages.json":
			_, _ = io.WriteString(w, `{"messages":[{"sid":"SM1","status":"delivered"}],"next_page_uri":"/next"}`)
		case r.URL.Path == "/2010-04-01/Accounts/AC1/Calls.json" && r.Method == http.MethodPost:
			_, _ = io.WriteString(w, `{"sid":"CA2","status":"queued","duration":"0"}`)
		case r.URL.Path == "/2010-04-01/Accounts/AC1/Calls.json":
			_, _ = io.WriteString(w, `{"calls":[{"sid":"CA1","duration":"5"}],"page":0,"page_size":50,"next_page_uri":null,"previous_page_uri":null}`)
		case r.URL.Path == "/2010-04-01/Accounts/AC1/Usage/Records.json":
			_, _ = io.WriteString(w, `{"usage_records":[{"category":"sms","count":"2"}],"page":0,"page_size":5,"next_page_uri":"/next"}`)
		default:
			w.WriteHeader(http.StatusNotFound)
		}
	}))
	t.Cleanup(server.Close)
	executor := &twilioExecutor{client: server.Client(), apiURL: server.URL + "/2010-04-01"}
	credentials := `{"accountSid":"AC1","authToken":"token"}`
	ctx := context.Background()

	out, err := executor.Execute(ctx, ExecuteRequest{ActionID: "twilio.get_account", Input: map[string]any{}, Credentials: credentials})
	if err != nil {
		t.Fatalf("get account: %v", err)
	}
	if out.(map[string]any)["friendlyName"] != "Acme" || out.(map[string]any)["accountSid"] != "AC1" {
		t.Fatalf("out = %#v", out)
	}

	out, err = executor.Execute(ctx, ExecuteRequest{
		ActionID:    "twilio.list_messages",
		Input:       map[string]any{"to": "+1", "pageSize": float64(5)},
		Credentials: credentials,
	})
	if err != nil {
		t.Fatalf("list messages: %v", err)
	}
	if lastQuery != "PageSize=5&To=%2B1" {
		t.Fatalf("query = %q", lastQuery)
	}
	if messages := out.(map[string]any)["messages"].([]any); messages[0].(map[string]any)["messageSid"] != "SM1" {
		t.Fatalf("messages = %#v", messages)
	}

	if _, err := executor.Execute(ctx, ExecuteRequest{
		ActionID:    "twilio.send_message",
		Input:       map[string]any{"to": "+1", "from": "+2", "body": "hi"},
		Credentials: credentials,
	}); err != nil {
		t.Fatalf("send message: %v", err)
	}
	if lastForm["To"][0] != "+1" || lastForm["From"][0] != "+2" || lastForm["Body"][0] != "hi" {
		t.Fatalf("form = %v", lastForm)
	}

	_, err = executor.Execute(ctx, ExecuteRequest{
		ActionID:    "twilio.create_call",
		Input:       map[string]any{"to": "+1", "from": "+2"},
		Credentials: credentials,
	})
	assertRuntimeCode(t, err, "invalid_input")
	_, err = executor.Execute(ctx, ExecuteRequest{
		ActionID:    "twilio.create_call",
		Input:       map[string]any{"to": "+1", "from": "+2", "url": "https://example.com", "twiml": "<Response/>"},
		Credentials: credentials,
	})
	assertRuntimeCode(t, err, "invalid_input")
	if _, err := executor.Execute(ctx, ExecuteRequest{
		ActionID:    "twilio.create_call",
		Input:       map[string]any{"to": "+1", "from": "+2", "twiml": "<Response/>", "statusCallbackEvent": []any{"completed", "failed"}},
		Credentials: credentials,
	}); err != nil {
		t.Fatalf("create call: %v", err)
	}
	if len(lastForm["StatusCallbackEvent"]) != 2 {
		t.Fatalf("form = %v", lastForm)
	}

	if _, err := executor.Execute(ctx, ExecuteRequest{
		ActionID:    "twilio.list_calls",
		Input:       map[string]any{"startTime": "2026-01-01", "endTime": "2026-02-01"},
		Credentials: credentials,
	}); err != nil {
		t.Fatalf("list calls: %v", err)
	}
	if lastQuery != "StartTime%3C=2026-02-01&StartTime%3E=2026-01-01" {
		t.Fatalf("query = %q", lastQuery)
	}

	status = http.StatusTooManyRequests
	_, err = executor.Execute(ctx, ExecuteRequest{ActionID: "twilio.get_account", Input: map[string]any{}, Credentials: credentials})
	assertRuntimeCode(t, err, "rate_limited")
}

func TestTwilioIdentity(t *testing.T) {
	t.Parallel()
	status := http.StatusOK
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if status != http.StatusOK {
			w.WriteHeader(status)
			_, _ = io.WriteString(w, `{"message":"denied"}`)
			return
		}
		_, _ = io.WriteString(w, `{"sid":"AC1"}`)
	}))
	t.Cleanup(server.Close)
	executor := &twilioExecutor{client: server.Client(), apiURL: server.URL}
	credentials := `{"accountSid":"AC1","authToken":"token"}`

	identity, err := executor.QueryIdentity(context.Background(), credentials)
	if err != nil || identity != "AC1" {
		t.Fatalf("identity = %q, %v", identity, err)
	}
	status = http.StatusUnauthorized
	_, err = executor.QueryIdentity(context.Background(), credentials)
	assertRuntimeCode(t, err, "connection_credential_invalid")
}
