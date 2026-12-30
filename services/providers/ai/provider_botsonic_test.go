package ai

import (
	"context"
	"encoding/json"
	"io"
	"net"
	"net/http"
	"net/url"
	"strings"
	"testing"

	"app/services/contract"
	"app/services/providers/providertest"
)

const botsonicTestCredentials = `{"apiKey":"test-key"}`

func newBotsonicTestExecutor(t *testing.T, handler http.HandlerFunc) *botsonicExecutor {
	t.Helper()

	server := providertest.NewProviderTestServer(t, handler)
	executor := NewBotsonicExecutor()
	executor.client, executor.baseURL = server.Client(), server.URL

	return executor
}

func TestBotsonicActions(t *testing.T) {
	t.Parallel()

	var gotKey string
	var gotQuery url.Values
	var gotPath string
	var gotBody map[string]any
	executor := newBotsonicTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		gotKey, gotQuery, gotPath = r.Header.Get(botsonicAuthHeader), r.URL.Query(), r.URL.Path
		switch r.URL.Path {
		case "/v1/business/botsonic":
			_ = json.NewDecoder(r.Body).Decode(&gotBody)
			_, _ = io.WriteString(w, `{"answer":"hello","message_id":"m1","follow_up_questions":["more?"]}`)
		case "/v1/business/bot-faq/all":
			_, _ = io.WriteString(w, `{"items":[{"id":"f1","question":"q","answer":"a"}],"total":1,"page":1,"size":10,"pages":1}`)
		case "/v1/business/bot-data/conversations/all":
			_, _ = io.WriteString(w, `{"items":[{"chat_id":"c1","num_messages":2}],"total":1}`)
		case "/v1/business/bot-data/conversations/c1":
			_, _ = io.WriteString(w, `{"chat_id":"c1","num_messages":2}`)
		default:
			w.WriteHeader(http.StatusNotFound)
			_, _ = io.WriteString(w, `{"message":"missing"}`)
		}
	})

	out, err := executor.Execute(context.Background(), contract.ExecuteRequest{ActionID: "botsonic.generate_response", Credentials: botsonicTestCredentials, Input: map[string]any{
		"input_text": "hi", "chat_id": "c1", "response_type": "markdown", "chat_history": []any{map[string]any{"message": "hello", "sent": true}},
	}})
	if err != nil {
		t.Fatalf("generate_response: %v", err)
	}
	if gotKey != "test-key" || gotPath != "/v1/business/botsonic" {
		t.Fatalf("key = %q, path = %q", gotKey, gotPath)
	}
	if gotBody["input_text"] != "hi" || gotBody["response_type"] != "markdown" || len(gotBody["chat_history"].([]any)) != 1 {
		t.Fatalf("body = %#v", gotBody)
	}
	if out.(map[string]any)["answer"] != "hello" {
		t.Fatalf("out = %#v", out)
	}

	if _, err := executor.Execute(context.Background(), contract.ExecuteRequest{ActionID: "botsonic.list_faqs", Credentials: botsonicTestCredentials, Input: map[string]any{"search_query": "q", "page": float64(2), "size": float64(10)}}); err != nil {
		t.Fatalf("list_faqs: %v", err)
	}
	if gotQuery.Get("search_query") != "q" || gotQuery.Get("page") != "2" || gotQuery.Get("size") != "10" {
		t.Fatalf("query = %v", gotQuery)
	}

	if _, err := executor.Execute(context.Background(), contract.ExecuteRequest{ActionID: "botsonic.list_conversations", Credentials: botsonicTestCredentials, Input: map[string]any{"sort_by": "recent", "updated_after": "2024-01-01T00:00:00Z"}}); err != nil {
		t.Fatalf("list_conversations: %v", err)
	}
	if gotQuery.Get("sort_by") != "recent" || gotQuery.Get("updated_after") != "2024-01-01T00:00:00Z" {
		t.Fatalf("query = %v", gotQuery)
	}

	out, err = executor.Execute(context.Background(), contract.ExecuteRequest{ActionID: "botsonic.get_conversation", Credentials: botsonicTestCredentials, Input: map[string]any{"chat_id": "c1"}})
	if err != nil {
		t.Fatalf("get_conversation: %v", err)
	}
	if gotPath != "/v1/business/bot-data/conversations/c1" || out.(map[string]any)["chat_id"] != "c1" {
		t.Fatalf("path = %q, out = %#v", gotPath, out)
	}
}

func TestBotsonicConversationPathEncoding(t *testing.T) {
	t.Parallel()

	var gotRawPath string
	executor := newBotsonicTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		gotRawPath = r.URL.EscapedPath()
		_, _ = io.WriteString(w, `{"chat_id":"c1#x?y"}`)
	})
	_, err := executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID: "botsonic.get_conversation", Credentials: botsonicTestCredentials, Input: map[string]any{"chat_id": "c1#x?y"},
	})
	if err != nil {
		t.Fatalf("get_conversation: %v", err)
	}
	if gotRawPath != "/v1/business/bot-data/conversations/c1%23x%3Fy" {
		t.Fatalf("path = %q", gotRawPath)
	}
}

func TestBotsonicCredentialErrors(t *testing.T) {
	t.Parallel()

	executor := NewBotsonicExecutor()
	for _, credentials := range []string{"", "nope", `{}`} {
		_, err := executor.Execute(context.Background(), contract.ExecuteRequest{ActionID: "botsonic.get_conversation", Input: map[string]any{"chat_id": "c1"}, Credentials: credentials})
		providertest.RequireRuntimeStatus(t, err, "connection_credential_invalid", http.StatusUnprocessableEntity)
	}
}

func TestBotsonicInputErrors(t *testing.T) {
	t.Parallel()

	executor := newBotsonicTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		t.Errorf("unexpected request %s", r.URL.Path)
	})
	_, err := executor.Execute(context.Background(), contract.ExecuteRequest{ActionID: "botsonic.get_conversation", Credentials: botsonicTestCredentials})
	providertest.RequireRuntimeStatus(t, err, "invalid_input", http.StatusUnprocessableEntity)
}

func TestBotsonicUpstreamErrors(t *testing.T) {
	t.Parallel()

	for _, test := range []struct {
		name       string
		status     int
		body       string
		code       string
		wantStatus int
	}{
		{"server", http.StatusInternalServerError, `{"message":"boom test-key"}`, "provider_error", http.StatusBadGateway},
		{"rate limit", http.StatusTooManyRequests, `{"message":"slow"}`, "rate_limited", http.StatusTooManyRequests},
		{"validation", http.StatusUnprocessableEntity, `{"detail":[{"msg":"bad field"}]}`, "provider_error", http.StatusBadRequest},
	} {
		t.Run(test.name, func(t *testing.T) {
			t.Parallel()
			executor := newBotsonicTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
				w.WriteHeader(test.status)
				_, _ = io.WriteString(w, test.body)
			})
			_, err := executor.Execute(context.Background(), contract.ExecuteRequest{ActionID: "botsonic.get_conversation", Input: map[string]any{"chat_id": "c1"}, Credentials: botsonicTestCredentials})
			providertest.RequireRuntimeStatus(t, err, test.code, test.wantStatus)
		})
	}
}

func TestBotsonicProxy(t *testing.T) {
	t.Parallel()

	var gotKey, gotPath string
	server := providertest.NewProviderTestServer(t, func(w http.ResponseWriter, r *http.Request) {
		gotKey, gotPath = r.Header.Get(botsonicAuthHeader), r.URL.Path
		_, _ = io.WriteString(w, `{"ok":true}`)
	})
	proxy := NewBotsonicProxy()
	proxy.baseURL = strings.Replace(server.URL, "127.0.0.1", "localhost", 1)
	proxy.forward.Resolve = func(string) ([]net.IP, error) { return []net.IP{net.ParseIP("93.184.216.34")}, nil }

	if _, err := proxy.Proxy(providerTestContext(t), contract.ProxyRequest{Path: "/v1/business/bot-faq/all", Credentials: botsonicTestCredentials}); err != nil {
		t.Fatalf("proxy: %v", err)
	}
	if gotKey != "test-key" || gotPath != "/v1/business/bot-faq/all" {
		t.Fatalf("key = %q, path = %q", gotKey, gotPath)
	}
}
