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

const commpeakTestCredentials = `{"apiKey":"cpk_secret"}`

func newCommpeakTestExecutor(t *testing.T, handler http.HandlerFunc) *CommpeakExecutor {
	t.Helper()

	server := providertest.NewProviderTestServer(t, handler)
	executor := NewCommpeakExecutor()
	executor.client, executor.baseURL = server.Client(), server.URL

	return executor
}

func TestCommpeakActions(t *testing.T) {
	t.Parallel()

	type captured struct {
		method, uri, auth string
		body              map[string]any
	}
	var calls []captured
	executor := newCommpeakTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		var body map[string]any
		_ = json.NewDecoder(r.Body).Decode(&body)
		calls = append(calls, captured{r.Method, r.URL.RequestURI(), r.Header.Get("Authorization"), body})
		switch {
		case r.URL.Path == "/streams/7/token" || r.URL.Path == "/streams/9/token":
			_, _ = io.WriteString(w, `{"token":"stream_derived_token"}`)
		case r.URL.Path == "/streams/messages" || r.URL.Path == "/streams/incoming_messages":
			_, _ = io.WriteString(w, `{"items":[{"message_uuid":"m1"}],"totalItems":1}`)
		case r.Method == http.MethodPost:
			_, _ = io.WriteString(w, `{"status":true,"task_id":"task_1","messages":[{"internal_id":"i1"}]}`)
		case r.URL.Path == "/streams/7":
			_, _ = io.WriteString(w, `{"id":7,"name":"Main"}`)
		default:
			_, _ = io.WriteString(w, `[{"id":7,"name":"Main"}]`)
		}
	})

	cases := []struct {
		actionID string
		input    map[string]any
		method   string
		uri      string
		auth     string
	}{
		{"commpeak.list_streams", map[string]any{"page": float64(1), "itemsPerPage": float64(10)}, http.MethodGet, "/streams?_page=1&itemsPerPage=10", "cpk_secret"},
		{"commpeak.get_stream", map[string]any{"streamId": float64(7)}, http.MethodGet, "/streams/7", "cpk_secret"},
		{"commpeak.get_stream_token", map[string]any{"streamId": float64(7)}, http.MethodGet, "/streams/7/token", "cpk_secret"},
		{"commpeak.list_senders", nil, http.MethodGet, "/senders", "cpk_secret"},
		{"commpeak.list_domains", nil, http.MethodGet, "/domains", "cpk_secret"},
		{"commpeak.list_messages", map[string]any{"phone": "+123"}, http.MethodGet, "/streams/messages?phone=%2B123", "cpk_secret"},
		{"commpeak.list_incoming_messages", map[string]any{"streamId": float64(7)}, http.MethodGet, "/streams/incoming_messages?streamId=7", "cpk_secret"},
		{"commpeak.send_sms", map[string]any{"streamId": float64(9), "sender": "Brand", "messages": []any{map[string]any{"recipientPhone": "+123", "messageContent": "hi"}}}, http.MethodPost, "/streams/simple_send", "stream_derived_token"},
	}
	for _, tc := range cases {
		out, err := executor.Execute(context.Background(), contract.ExecuteRequest{
			ActionID: tc.actionID, Input: tc.input, Credentials: commpeakTestCredentials,
		})
		if err != nil {
			t.Fatalf("%s: %v", tc.actionID, err)
		}
		if out == nil {
			t.Fatalf("%s returned nil", tc.actionID)
		}
	}
	if len(calls) != 9 {
		t.Fatalf("calls = %d, want 9", len(calls))
	}
	for i, tc := range cases {
		offset := i
		if i == 7 {
			offset = 8 // send_sms first fetches /streams/9/token
		}
		if calls[offset].method != tc.method || calls[offset].uri != tc.uri || calls[offset].auth != tc.auth {
			t.Fatalf("call %d (%s) = %s %s auth %q", i, tc.actionID, calls[offset].method, calls[offset].uri, calls[offset].auth)
		}
	}
	if calls[8].body["sender"] != "Brand" {
		t.Fatalf("send_sms body = %#v", calls[8].body)
	}
}

func TestCommpeakErrorsAndRedaction(t *testing.T) {
	t.Parallel()

	executor := newCommpeakTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/streams":
			w.WriteHeader(http.StatusBadRequest)
			_, _ = io.WriteString(w, `{"message":"bad cpk_secret"}`)
		case "/streams/7/token":
			_, _ = io.WriteString(w, `{"token":"secret_stream_token"}`)
		case "/streams/simple_send":
			w.WriteHeader(http.StatusBadRequest)
			_, _ = io.WriteString(w, `{"message":"failed with secret_stream_token"}`)
		default:
			w.WriteHeader(http.StatusTooManyRequests)
			_, _ = io.WriteString(w, `{"message":"slow down"}`)
		}
	})

	for _, credentials := range []string{"", "not json", `{"apiKey":" "}`} {
		_, err := executor.Execute(context.Background(), contract.ExecuteRequest{
			ActionID: "commpeak.list_streams", Credentials: credentials,
		})
		providertest.RequireRuntimeStatus(t, err, "connection_credential_invalid", http.StatusUnprocessableEntity)
	}
	_, err := executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID: "commpeak.get_stream", Input: map[string]any{"streamId": float64(0)}, Credentials: commpeakTestCredentials,
	})
	providertest.AssertRuntimeCode(t, err, "invalid_input")
	_, err = executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID: "commpeak.send_sms", Input: map[string]any{"streamId": float64(9), "messages": []any{map[string]any{"recipientPhone": "+123"}}}, Credentials: commpeakTestCredentials,
	})
	providertest.AssertRuntimeCode(t, err, "invalid_input")

	_, err = executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID: "commpeak.list_streams", Credentials: commpeakTestCredentials,
	})
	providertest.RequireRuntimeStatus(t, err, "provider_error", http.StatusBadRequest)
	if strings.Contains(err.Error(), "cpk_secret") || !strings.Contains(err.Error(), "[REDACTED]") {
		t.Fatalf("secret leaked: %v", err)
	}
	_, err = executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID:    "commpeak.send_sms",
		Input:       map[string]any{"streamId": float64(7), "sender": "Brand", "messages": []any{map[string]any{"recipientPhone": "+123"}}},
		Credentials: commpeakTestCredentials,
	})
	providertest.RequireRuntimeStatus(t, err, "provider_error", http.StatusBadRequest)
	if strings.Contains(err.Error(), "secret_stream_token") {
		t.Fatalf("derived stream token leaked: %v", err)
	}
	_, err = executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID: "commpeak.list_domains", Credentials: commpeakTestCredentials,
	})
	providertest.RequireRuntimeStatus(t, err, "rate_limited", http.StatusTooManyRequests)
}
