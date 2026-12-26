package comms

import (
	"context"
	"net/http"
	"strings"
	"testing"

	"app/services/contract"
	"app/services/providers/providertest"
)

const pushbulletTestCredentials = `{"apiKey":"pushbullet-secret"}`

func newPushbulletTestExecutor(t *testing.T, handler http.HandlerFunc) *pushbulletExecutor {
	t.Helper()
	server := providertest.NewProviderTestServer(t, handler)
	executor := NewPushbulletExecutor()
	executor.client, executor.baseURL = server.Client(), server.URL
	return executor
}

func TestPushbulletActions(t *testing.T) {
	t.Parallel()

	cases := []struct {
		action string
		input  map[string]any
		method string
		path   string
		query  string
	}{
		{"pushbullet.get_current_user", map[string]any{}, http.MethodGet, "/users/me", ""},
		{"pushbullet.list_devices", map[string]any{}, http.MethodGet, "/devices", ""},
		{"pushbullet.create_device", map[string]any{"nickname": "laptop"}, http.MethodPost, "/devices", ""},
		{"pushbullet.update_device", map[string]any{"iden": "d/1", "nickname": "phone"}, http.MethodPost, "/devices/d%2F1", ""},
		{"pushbullet.delete_device", map[string]any{"iden": "d1"}, http.MethodDelete, "/devices/d1", ""},
		{"pushbullet.list_pushes", map[string]any{"active": true, "limit": 5, "cursor": "c1"}, http.MethodGet, "/pushes", "active=true&cursor=c1&limit=5"},
		{"pushbullet.create_push", map[string]any{"type": "note", "title": "Hi"}, http.MethodPost, "/pushes", ""},
		{"pushbullet.update_push", map[string]any{"iden": "p1", "dismissed": true}, http.MethodPost, "/pushes/p1", ""},
		{"pushbullet.delete_push", map[string]any{"iden": "p1"}, http.MethodDelete, "/pushes/p1", ""},
		{"pushbullet.delete_all_pushes", map[string]any{}, http.MethodDelete, "/pushes", ""},
		{"pushbullet.list_chats", map[string]any{}, http.MethodGet, "/chats", ""},
		{"pushbullet.create_chat", map[string]any{"email": "a@example.com"}, http.MethodPost, "/chats", ""},
		{"pushbullet.update_chat", map[string]any{"iden": "c1", "muted": true}, http.MethodPost, "/chats/c1", ""},
		{"pushbullet.delete_chat", map[string]any{"iden": "c1"}, http.MethodDelete, "/chats/c1", ""},
	}
	for _, tc := range cases {
		t.Run(tc.action, func(t *testing.T) {
			called := false
			executor := newPushbulletTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
				called = true
				if r.Method != tc.method || r.URL.EscapedPath() != tc.path || r.URL.RawQuery != tc.query || r.Header.Get("Access-Token") != "pushbullet-secret" {
					t.Errorf("%s %s?%s Access-Token=%q, want %s %s?%s", r.Method, r.URL.EscapedPath(), r.URL.RawQuery, r.Header.Get("Access-Token"), tc.method, tc.path, tc.query)
				}
				w.Header().Set("Content-Type", "application/json")
				_, _ = w.Write([]byte(`{"iden":"u1"}`))
			})
			out, err := executor.Execute(context.Background(), contract.ExecuteRequest{
				ActionID: tc.action, Input: tc.input, Credentials: pushbulletTestCredentials,
			})
			if err != nil || !called || out == nil {
				t.Fatalf("Execute: out=%v err=%v called=%v", out, err, called)
			}
		})
	}
}

func TestPushbulletValidationAndErrors(t *testing.T) {
	t.Parallel()

	executor := newPushbulletTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusUnauthorized)
		_, _ = w.Write([]byte(`{"error":{"message":"pushbullet-secret rejected"}}`))
	})
	for _, action := range []string{
		"pushbullet.update_device", "pushbullet.delete_device", "pushbullet.update_push",
		"pushbullet.delete_push", "pushbullet.update_chat", "pushbullet.delete_chat",
	} {
		_, err := executor.Execute(context.Background(), contract.ExecuteRequest{
			ActionID: action, Input: map[string]any{}, Credentials: pushbulletTestCredentials,
		})
		providertest.AssertRuntimeCode(t, err, contract.ErrInvalidInput.Code)
	}
	_, err := executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID: "pushbullet.list_devices", Credentials: `bad`,
	})
	providertest.AssertRuntimeCode(t, err, contract.ErrCredentialInvalid.Code)
	_, err = executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID: "pushbullet.list_devices", Credentials: pushbulletTestCredentials,
	})
	providertest.AssertRuntimeCode(t, err, "provider_error")
	if !strings.Contains(err.Error(), "[REDACTED]") || strings.Contains(err.Error(), "pushbullet-secret") {
		t.Fatalf("secret leaked: %v", err)
	}
	_, err = executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID: "pushbullet.unknown", Credentials: pushbulletTestCredentials,
	})
	providertest.AssertRuntimeCode(t, err, contract.ErrActionNotFound.Code)
	limited := newPushbulletTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusTooManyRequests)
		_, _ = w.Write([]byte(`{"error":{"message":"slow down"}}`))
	})
	_, err = limited.Execute(context.Background(), contract.ExecuteRequest{
		ActionID: "pushbullet.list_devices", Credentials: pushbulletTestCredentials,
	})
	providertest.RequireRuntimeStatus(t, err, "rate_limited", http.StatusTooManyRequests)
}
