package comms

import (
	"context"
	"encoding/base64"
	"io"
	"net/http"
	"strings"
	"testing"

	"app/services/contract"
	"app/services/providers/providertest"
)

func crispTestExecutor(t *testing.T, handler http.HandlerFunc) *crispExecutor {
	t.Helper()

	server := providertest.NewProviderTestServer(t, handler)
	executor := NewCrispExecutor()
	executor.client, executor.baseURL = server.Client(), server.URL

	return executor
}

func crispExecute(executor *crispExecutor, action string, input map[string]any, credentials string) (any, error) {
	return executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID:    action,
		Input:       input,
		Credentials: credentials,
	})
}

func TestCrispExecutorWebsiteAndAuth(t *testing.T) {
	t.Parallel()
	var method, path, authorization, tier string
	executor := crispTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		method, path = r.Method, r.URL.Path
		authorization, tier = r.Header.Get("Authorization"), r.Header.Get("X-Crisp-Tier")
		_, _ = io.WriteString(w, `{"reason":"ok","data":{"website_id":"wid","name":"Site","domain":"example.com","verified":true}}`)
	})

	out, err := crispExecute(executor, "crisp.get_website", nil, `{"apiKey":"secret","tokenIdentifier":"tid","websiteId":"wid"}`)
	if err != nil {
		t.Fatalf("execute: %v", err)
	}
	wantAuth := "Basic " + base64.StdEncoding.EncodeToString([]byte("tid:secret"))
	if method != http.MethodGet || path != "/website/wid" || authorization != wantAuth || tier != "website" {
		t.Fatalf("request = %s %s auth=%q tier=%q", method, path, authorization, tier)
	}
	website := out.(map[string]any)["website"].(map[string]any)
	if website["name"] != "Site" || website["websiteId"] != "wid" || website["logo"] != nil {
		t.Fatalf("output = %#v", out)
	}
}

func TestCrispExecutorConversationsAndMessages(t *testing.T) {
	t.Parallel()
	var requests []string
	var messageBody string
	executor := crispTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		raw, _ := io.ReadAll(r.Body)
		messageBody = string(raw)
		requests = append(requests, r.Method+" "+r.URL.RequestURI())
		switch {
		case strings.HasSuffix(r.URL.Path, "/message"):
			_, _ = io.WriteString(w, `{"reason":"dispatched","data":{"fingerprint":12.5}}`)
		case strings.HasSuffix(r.URL.Path, "/messages"):
			_, _ = io.WriteString(w, `{"data":[{"session_id":"s1","content":"hello","type":"text"}]}`)
		case strings.Contains(r.URL.Path, "/conversation/"):
			_, _ = io.WriteString(w, `{"data":{"session_id":"s1","state":"open","unread":{"operator":1}}}`)
		default:
			_, _ = io.WriteString(w, `{"data":[{"session_id":"s1","meta":{"nickname":"Ada"}}]}`)
		}
	})

	credentials := `{"apiKey":"secret","tokenIdentifier":"tid","websiteId":"wid","tokenTier":"plugin"}`
	if _, err := crispExecute(executor, "crisp.list_conversations", map[string]any{
		"pageNumber": float64(2), "perPage": float64(10), "filterUnread": true,
	}, credentials); err != nil {
		t.Fatalf("list_conversations: %v", err)
	}
	if _, err := crispExecute(executor, "crisp.get_conversation", map[string]any{"sessionId": "s1"}, credentials); err != nil {
		t.Fatalf("get_conversation: %v", err)
	}
	if _, err := crispExecute(executor, "crisp.list_conversation_messages", map[string]any{
		"sessionId": "s1", "timestampBefore": float64(1000),
	}, credentials); err != nil {
		t.Fatalf("list_conversation_messages: %v", err)
	}
	out, err := crispExecute(executor, "crisp.send_text_message", map[string]any{
		"sessionId": "s1", "content": "hi", "origin": "email",
	}, credentials)
	if err != nil {
		t.Fatalf("send_text_message: %v", err)
	}
	want := []string{
		"GET /website/wid/conversations/2?filter_unread=1&per_page=10",
		"GET /website/wid/conversation/s1",
		"GET /website/wid/conversation/s1/messages?timestamp_before=1000",
		"POST /website/wid/conversation/s1/message",
	}
	for i, expected := range want {
		if requests[i] != expected {
			t.Fatalf("request[%d] = %q, want %q", i, requests[i], expected)
		}
	}
	if messageBody != `{"content":"hi","from":"operator","origin":"email","type":"text"}` {
		t.Fatalf("message body = %s", messageBody)
	}
	if out.(map[string]any)["reason"] != "dispatched" || out.(map[string]any)["fingerprint"] != 12.5 {
		t.Fatalf("output = %#v", out)
	}
}

func TestCrispExecutorInputValidation(t *testing.T) {
	t.Parallel()
	executor := crispTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		t.Errorf("unexpected upstream call")
	})
	credentials := `{"apiKey":"secret","tokenIdentifier":"tid","websiteId":"wid"}`

	cases := []struct {
		action string
		input  map[string]any
	}{
		{"crisp.get_conversation", map[string]any{}},
		{"crisp.list_conversation_messages", map[string]any{}},
		{"crisp.send_text_message", map[string]any{"sessionId": "s1"}},
		{"crisp.send_text_message", map[string]any{"sessionId": "s1", "content": "hi", "origin": "sms"}},
		{"crisp.list_conversations", map[string]any{"pageNumber": float64(0)}},
		{"crisp.unknown", nil},
	}
	for _, c := range cases {
		_, err := crispExecute(executor, c.action, c.input, credentials)
		code := "invalid_input"
		if c.action == "crisp.unknown" {
			code = "action_not_found"
		}
		providertest.AssertRuntimeCode(t, err, code)
	}
}

func TestCrispExecutorCredentialValidation(t *testing.T) {
	t.Parallel()
	executor := crispTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		t.Errorf("unexpected upstream call")
	})
	for _, credentials := range []string{
		"", "not-json", "{}", `{"apiKey":"secret","websiteId":"wid"}`,
		`{"apiKey":"secret","tokenIdentifier":"tid"}`,
		`{"apiKey":"secret","tokenIdentifier":"tid","websiteId":"wid","tokenTier":"other"}`,
		`{"apiKey":"secret","tokenIdentifier":"tid","websiteId":"../evil"}`,
	} {
		_, err := crispExecute(executor, "crisp.get_website", nil, credentials)
		providertest.RequireRuntimeStatus(t, err, "connection_credential_invalid", http.StatusUnprocessableEntity)
	}
}

func TestCrispExecutorUpstreamErrorsAndRedaction(t *testing.T) {
	t.Parallel()
	tests := []struct {
		name   string
		status int
		body   string
		code   string
	}{
		{"rate limited", http.StatusTooManyRequests, `{"reason":"slow down"}`, "rate_limited"},
		{"unauthorized", http.StatusUnauthorized, `{"reason":"bad secret"}`, "provider_error"},
		{"error flag", http.StatusOK, `{"error":true,"reason":"failed"}`, "provider_error"},
		{"invalid JSON", http.StatusOK, `not json`, "provider_error"},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			t.Parallel()
			executor := crispTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
				w.WriteHeader(test.status)
				_, _ = io.WriteString(w, test.body)
			})
			_, err := crispExecute(executor, "crisp.get_website", nil, `{"apiKey":"secret","tokenIdentifier":"tid","websiteId":"wid"}`)
			providertest.AssertRuntimeCode(t, err, test.code)
		})
	}

	executor := crispTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusBadRequest)
		_, _ = io.WriteString(w, `{"reason":"rejected secret"}`)
	})
	_, err := crispExecute(executor, "crisp.get_website", nil, `{"apiKey":"secret","tokenIdentifier":"tid","websiteId":"wid"}`)
	if !strings.Contains(err.Error(), "[REDACTED]") || strings.Contains(err.Error(), "secret") {
		t.Fatalf("error = %v, want redacted secret", err)
	}
}
