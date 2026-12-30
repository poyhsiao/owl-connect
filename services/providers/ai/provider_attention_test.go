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
	laravel "go.laravel.com"
	"go.laravel.com/config"
	"go.laravel.com/laraveltest"
)

const attentionTestCredentials = `{"apiKey":"test-key"}`

func newAttentionTestExecutor(t *testing.T, handler http.HandlerFunc) *attentionExecutor {
	t.Helper()

	server := providertest.NewProviderTestServer(t, handler)
	executor := NewAttentionExecutor()
	executor.client, executor.baseURL = server.Client(), server.URL

	return executor
}

func TestAttentionListConversations(t *testing.T) {
	t.Parallel()

	var gotPath, gotAuth string
	var gotQuery url.Values
	executor := newAttentionTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		gotPath, gotAuth, gotQuery = r.URL.Path, r.Header.Get("Authorization"), r.URL.Query()
		_, _ = io.WriteString(w, `{"data":[{"id":"c1"}],"links":{"next":"/next"},"meta":{"total":1}}`)
	})

	out, err := executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID: "attention.list_conversations",
		Input: map[string]any{
			"ownerIds":     []any{"u1", "u2"},
			"page":         float64(2),
			"hideInternal": true,
		},
		Credentials: attentionTestCredentials,
	})
	if err != nil {
		t.Fatalf("list_conversations: %v", err)
	}
	if gotPath != "/conversations/list" || gotAuth != "Bearer test-key" {
		t.Fatalf("request = %s auth %q", gotPath, gotAuth)
	}
	for name, want := range map[string]string{
		"filter[owner.id]": "u1,u2", "page": "2", "filter[hide_internal]": "true",
	} {
		if got := gotQuery.Get(name); got != want {
			t.Errorf("query %s = %q, want %q", name, got, want)
		}
	}
	payload := out.(map[string]any)
	if conversations := payload["conversations"].([]any); len(conversations) != 1 {
		t.Fatalf("conversations = %#v", payload)
	}
	if payload["links"].(map[string]any)["next"] != "/next" || payload["meta"].(map[string]any)["total"] != float64(1) {
		t.Fatalf("payload = %#v", payload)
	}
}

func TestAttentionAskAttention(t *testing.T) {
	t.Parallel()

	var gotBody map[string]any
	var gotQuery url.Values
	executor := newAttentionTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		gotQuery = r.URL.Query()
		_ = json.NewDecoder(r.Body).Decode(&gotBody)
		_, _ = io.WriteString(w, `[{"conversation_id":"c1","output":"answer"}]`)
	})

	out, err := executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID: "attention.ask_attention",
		Input: map[string]any{
			"prompt":            "What happened?",
			"conversationIds":   []any{"c1"},
			"includeTimestamps": true,
		},
		Credentials: attentionTestCredentials,
	})
	if err != nil {
		t.Fatalf("ask_attention: %v", err)
	}
	if gotQuery.Get("include_timestamps") != "true" {
		t.Fatalf("query = %v", gotQuery)
	}
	ids := gotBody["conversations_ids"].([]any)
	if len(ids) != 1 || ids[0] != "c1" || gotBody["deal_id"] != "" || gotBody["prompt"] != "What happened?" {
		t.Fatalf("body = %#v", gotBody)
	}
	if answers := out.(map[string]any)["answers"].([]any); len(answers) != 1 {
		t.Fatalf("answers = %#v", out)
	}
}

func TestAttentionInputErrors(t *testing.T) {
	t.Parallel()

	executor := newAttentionTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		t.Errorf("unexpected request %s", r.URL.Path)
	})

	for _, test := range []struct {
		name     string
		actionID string
		input    map[string]any
	}{
		{"missing conversation id", "attention.get_conversation", map[string]any{}},
		{"missing prompt", "attention.ask_attention", map[string]any{"dealId": "d1"}},
	} {
		t.Run(test.name, func(t *testing.T) {
			t.Parallel()
			_, err := executor.Execute(context.Background(), contract.ExecuteRequest{
				ActionID: test.actionID, Input: test.input, Credentials: attentionTestCredentials,
			})
			providertest.AssertRuntimeCode(t, err, "invalid_input")
		})
	}
}

func TestAttentionUpstreamErrors(t *testing.T) {
	t.Parallel()

	executor := newAttentionTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusInternalServerError)
		_, _ = io.WriteString(w, `{"message":"boom"}`)
	})

	_, err := executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID: "attention.list_teams", Credentials: attentionTestCredentials,
	})
	providertest.RequireRuntimeStatus(t, err, "provider_error", http.StatusBadGateway)
	if got := err.Error(); got != "boom" {
		t.Fatalf("message = %q", got)
	}
}

func TestAttentionCredentialErrors(t *testing.T) {
	t.Parallel()

	executor := newAttentionTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		t.Errorf("unexpected request %s", r.URL.Path)
	})

	for _, credentials := range []string{"", "not json", `{"apiKey":" "}`} {
		_, err := executor.Execute(context.Background(), contract.ExecuteRequest{
			ActionID: "attention.list_teams", Credentials: credentials,
		})
		providertest.RequireRuntimeStatus(t, err, "connection_credential_invalid", http.StatusUnprocessableEntity)
	}
}

func TestAttentionProxySendsSingleBearerPrefix(t *testing.T) {
	t.Parallel()

	var authorization string
	server := providertest.NewProviderTestServer(t, func(w http.ResponseWriter, r *http.Request) {
		authorization = r.Header.Get("Authorization")
		_, _ = io.WriteString(w, `{"ok":true}`)
	})
	proxy := NewAttentionProxy()
	proxy.baseURL = strings.Replace(server.URL, "127.0.0.1", "localhost", 1)
	proxy.forward.Resolve = func(string) ([]net.IP, error) { return []net.IP{net.ParseIP("93.184.216.34")}, nil }
	cfg := config.FromEnv(config.NewEnv(map[string]string{"APP_KEY": "base64:AAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAA="}))
	ctx := laraveltest.New(t, laravel.Options{Config: cfg}).Context()

	if _, err := proxy.Proxy(ctx, contract.ProxyRequest{Path: "/v1/x", Credentials: attentionTestCredentials}); err != nil {
		t.Fatalf("proxy: %v", err)
	}
	if authorization != "Bearer test-key" {
		t.Fatalf("authorization = %q", authorization)
	}
}
