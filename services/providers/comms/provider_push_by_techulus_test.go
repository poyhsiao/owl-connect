package comms

import (
	"context"
	"encoding/json"
	"net/http"
	"strings"
	"testing"

	"app/services/contract"
	"app/services/providers/providertest"
)

const pushByTechulusTestCredentials = `{"apiKey":"techulus-secret"}`

func newPushByTechulusTestExecutor(t *testing.T, handler http.HandlerFunc) *pushByTechulusExecutor {
	t.Helper()
	server := providertest.NewProviderTestServer(t, handler)
	executor := NewPushByTechulusExecutor()
	executor.client, executor.baseURL = server.Client(), server.URL
	return executor
}

func TestPushByTechulusActions(t *testing.T) {
	t.Parallel()

	cases := []struct {
		action string
		input  map[string]any
		path   string
	}{
		{"push_by_techulus.send_notification", map[string]any{"title": "Hi", "body": "Hello", "timeSensitive": true}, "/notify"},
		{"push_by_techulus.send_group_notification", map[string]any{"groupId": "g/1", "title": "Hi", "body": "Hello", "sound": "ping"}, "/notify/group/g%2F1"},
	}
	for _, tc := range cases {
		t.Run(tc.action, func(t *testing.T) {
			called := false
			executor := newPushByTechulusTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
				called = true
				if r.Method != http.MethodPost || r.URL.EscapedPath() != tc.path || r.Header.Get("x-api-key") != "techulus-secret" {
					t.Errorf("%s %s x-api-key=%q", r.Method, r.URL.EscapedPath(), r.Header.Get("x-api-key"))
				}
				var body map[string]any
				if err := json.NewDecoder(r.Body).Decode(&body); err != nil || body["title"] != "Hi" || body["body"] != "Hello" {
					t.Errorf("body = %v err = %v", body, err)
				}
				w.Header().Set("Content-Type", "application/json")
				_, _ = w.Write([]byte(`{"success":true,"message":"sent"}`))
			})
			out, err := executor.Execute(context.Background(), contract.ExecuteRequest{
				ActionID: tc.action, Input: tc.input, Credentials: pushByTechulusTestCredentials,
			})
			if err != nil || !called {
				t.Fatalf("Execute: out=%v err=%v called=%v", out, err, called)
			}
			result, ok := out.(map[string]any)
			if !ok || result["success"] != true {
				t.Fatalf("output = %v", out)
			}
		})
	}
}

func TestPushByTechulusValidationAndErrors(t *testing.T) {
	t.Parallel()

	executor := newPushByTechulusTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusUnauthorized)
		_, _ = w.Write([]byte(`{"message":"techulus-secret rejected"}`))
	})
	for _, tc := range []struct {
		action string
		input  map[string]any
	}{
		{"push_by_techulus.send_notification", map[string]any{"body": "Hello"}},
		{"push_by_techulus.send_notification", map[string]any{"title": "Hi"}},
		{"push_by_techulus.send_group_notification", map[string]any{"title": "Hi", "body": "Hello"}},
	} {
		_, err := executor.Execute(context.Background(), contract.ExecuteRequest{
			ActionID: tc.action, Input: tc.input, Credentials: pushByTechulusTestCredentials,
		})
		providertest.AssertRuntimeCode(t, err, contract.ErrInvalidInput.Code)
	}
	_, err := executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID: "push_by_techulus.send_notification",
		Input:    map[string]any{"title": "Hi", "body": "Hello"}, Credentials: `bad`,
	})
	providertest.AssertRuntimeCode(t, err, contract.ErrCredentialInvalid.Code)
	_, err = executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID: "push_by_techulus.send_notification",
		Input:    map[string]any{"title": "Hi", "body": "Hello"}, Credentials: pushByTechulusTestCredentials,
	})
	providertest.AssertRuntimeCode(t, err, "provider_error")
	if !strings.Contains(err.Error(), "[REDACTED]") || strings.Contains(err.Error(), "techulus-secret") {
		t.Fatalf("secret leaked: %v", err)
	}
	_, err = executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID: "push_by_techulus.unknown", Credentials: pushByTechulusTestCredentials,
	})
	providertest.AssertRuntimeCode(t, err, contract.ErrActionNotFound.Code)
	limited := newPushByTechulusTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusTooManyRequests)
		_, _ = w.Write([]byte(`{"message":"slow down"}`))
	})
	_, err = limited.Execute(context.Background(), contract.ExecuteRequest{
		ActionID: "push_by_techulus.send_notification",
		Input:    map[string]any{"title": "Hi", "body": "Hello"}, Credentials: pushByTechulusTestCredentials,
	})
	providertest.RequireRuntimeStatus(t, err, "rate_limited", http.StatusTooManyRequests)
}
