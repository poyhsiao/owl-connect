package ai

import (
	"context"
	"io"
	"net"
	"net/http"
	"net/url"
	"strings"
	"testing"

	"app/services/contract"
	"app/services/providers/providertest"
)

const blandAITestCredentials = `{"apiKey":"test-key"}`

func newBlandAITestExecutor(t *testing.T, handler http.HandlerFunc) *blandAIExecutor {
	t.Helper()

	server := providertest.NewProviderTestServer(t, handler)
	executor := NewBlandAIExecutor()
	executor.client, executor.baseURL = server.Client(), server.URL

	return executor
}

func TestBlandAIActions(t *testing.T) {
	t.Parallel()

	var gotAuthorization string
	var gotQuery url.Values
	var gotPath string
	executor := newBlandAITestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		gotAuthorization, gotQuery, gotPath = r.Header.Get("authorization"), r.URL.Query(), r.URL.Path
		switch r.URL.Path {
		case "/v1/me":
			_, _ = io.WriteString(w, `{"status":"active","billing":{"current_balance":12.5,"refill_to":20},"total_calls":3}`)
		case "/v1/calls":
			_, _ = io.WriteString(w, `{"total_count":1,"count":1,"calls":[{"call_id":"c1","created_at":"2024-01-01","call_length":2.5,"completed":true,"status":"done","summary":"hello"}]}`)
		case "/v1/calls/c1":
			_, _ = io.WriteString(w, `{"call_id":"c1","transcripts":[{"id":"t1","text":"hi","user":"user"}],"concatenated_transcript":"hi"}`)
		case "/v1/voices":
			_, _ = io.WriteString(w, `{"voices":[{"id":"v1","name":"Ava","public":true,"tags":["calm"],"ratings":4}]}`)
		case "/v1/voices/v1":
			_, _ = io.WriteString(w, `{"voice":{"id":"v1","name":"Ava","average_rating":4.5}}`)
		default:
			w.WriteHeader(http.StatusNotFound)
			_, _ = io.WriteString(w, `{"message":"missing"}`)
		}
	})

	out, err := executor.Execute(context.Background(), contract.ExecuteRequest{ActionID: "bland_ai.get_account", Credentials: blandAITestCredentials})
	if err != nil {
		t.Fatalf("get_account: %v", err)
	}
	if gotAuthorization != "test-key" || gotPath != "/v1/me" {
		t.Fatalf("auth = %q, path = %q", gotAuthorization, gotPath)
	}
	account := out.(map[string]any)
	if account["status"] != "active" || account["currentBalance"] != 12.5 || account["totalCalls"] != 3 {
		t.Fatalf("account = %#v", account)
	}

	out, err = executor.Execute(context.Background(), contract.ExecuteRequest{ActionID: "bland_ai.list_calls", Credentials: blandAITestCredentials, Input: map[string]any{
		"fromNumber": "+1555", "limit": float64(10), "ascending": true, "durationGt": 1.5, "completed": false,
	}})
	if err != nil {
		t.Fatalf("list_calls: %v", err)
	}
	for name, want := range map[string]string{"from_number": "+1555", "limit": "10", "ascending": "true", "duration_gt": "1.5", "completed": "false"} {
		if got := gotQuery.Get(name); got != want {
			t.Errorf("query %s = %q, want %q", name, got, want)
		}
	}
	call := out.(map[string]any)["calls"].([]any)[0].(map[string]any)
	if call["callId"] != "c1" || call["completed"] != true || call["callLength"] != 2.5 {
		t.Fatalf("call = %#v", call)
	}

	out, err = executor.Execute(context.Background(), contract.ExecuteRequest{ActionID: "bland_ai.get_call", Credentials: blandAITestCredentials, Input: map[string]any{"callId": "c1"}})
	if err != nil {
		t.Fatalf("get_call: %v", err)
	}
	details := out.(map[string]any)
	if details["concatenatedTranscript"] != "hi" || len(details["transcripts"].([]any)) != 1 {
		t.Fatalf("details = %#v", details)
	}

	out, err = executor.Execute(context.Background(), contract.ExecuteRequest{ActionID: "bland_ai.list_voices", Credentials: blandAITestCredentials})
	if err != nil {
		t.Fatalf("list_voices: %v", err)
	}
	voice := out.(map[string]any)["voices"].([]any)[0].(map[string]any)
	if voice["id"] != "v1" || voice["isPublic"] != true || voice["ratings"] != 4 || len(voice["tags"].([]string)) != 1 {
		t.Fatalf("voice = %#v", voice)
	}

	out, err = executor.Execute(context.Background(), contract.ExecuteRequest{ActionID: "bland_ai.get_voice", Credentials: blandAITestCredentials, Input: map[string]any{"voiceId": "v1"}})
	if err != nil {
		t.Fatalf("get_voice: %v", err)
	}
	if out.(map[string]any)["voice"].(map[string]any)["averageRating"] != 4.5 {
		t.Fatalf("voice = %#v", out)
	}
}

func TestBlandAICredentialErrors(t *testing.T) {
	t.Parallel()

	executor := NewBlandAIExecutor()
	for _, credentials := range []string{"", "nope", `{}`} {
		_, err := executor.Execute(context.Background(), contract.ExecuteRequest{ActionID: "bland_ai.get_account", Credentials: credentials})
		providertest.RequireRuntimeStatus(t, err, "connection_credential_invalid", http.StatusUnprocessableEntity)
	}
}

func TestBlandAIInputErrors(t *testing.T) {
	t.Parallel()

	executor := newBlandAITestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		t.Errorf("unexpected request %s", r.URL.Path)
	})
	for _, test := range []struct {
		name  string
		input map[string]any
	}{
		{"missing call id", nil},
		{"limit not integer", map[string]any{"limit": 1.5}},
		{"duration not number", map[string]any{"durationGt": "fast"}},
	} {
		t.Run(test.name, func(t *testing.T) {
			t.Parallel()
			action := "bland_ai.list_calls"
			if test.name == "missing call id" {
				action = "bland_ai.get_call"
			}
			_, err := executor.Execute(context.Background(), contract.ExecuteRequest{ActionID: action, Credentials: blandAITestCredentials, Input: test.input})
			providertest.RequireRuntimeStatus(t, err, "invalid_input", http.StatusUnprocessableEntity)
		})
	}
}

func TestBlandAIUpstreamErrors(t *testing.T) {
	t.Parallel()

	for _, test := range []struct {
		name   string
		status int
		body   string
		code   string
	}{
		{"server", http.StatusInternalServerError, `{"message":"boom test-key"}`, "provider_error"},
		{"rate limit", http.StatusTooManyRequests, `{"error":"slow down"}`, "rate_limited"},
	} {
		t.Run(test.name, func(t *testing.T) {
			t.Parallel()
			executor := newBlandAITestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
				w.WriteHeader(test.status)
				_, _ = io.WriteString(w, test.body)
			})
			_, err := executor.Execute(context.Background(), contract.ExecuteRequest{ActionID: "bland_ai.get_account", Credentials: blandAITestCredentials})
			providertest.AssertRuntimeCode(t, err, test.code)
			if runtimeError, ok := err.(*contract.RuntimeError); !ok || strings.Contains(runtimeError.Message, "test-key") {
				t.Fatalf("error = %#v", err)
			}
		})
	}
}

func TestBlandAIProxy(t *testing.T) {
	t.Parallel()

	var gotAuthorization, gotPath string
	server := providertest.NewProviderTestServer(t, func(w http.ResponseWriter, r *http.Request) {
		gotAuthorization, gotPath = r.Header.Get("authorization"), r.URL.Path
		_, _ = io.WriteString(w, `{"ok":true}`)
	})
	proxy := NewBlandAIProxy()
	proxy.baseURL = strings.Replace(server.URL, "127.0.0.1", "localhost", 1)
	proxy.forward.Resolve = func(string) ([]net.IP, error) { return []net.IP{net.ParseIP("93.184.216.34")}, nil }

	if _, err := proxy.Proxy(providerTestContext(t), contract.ProxyRequest{Path: "/v1/me", Credentials: blandAITestCredentials}); err != nil {
		t.Fatalf("proxy: %v", err)
	}
	if gotAuthorization != "test-key" || gotPath != "/v1/me" {
		t.Fatalf("authorization = %q, path = %q", gotAuthorization, gotPath)
	}
}
