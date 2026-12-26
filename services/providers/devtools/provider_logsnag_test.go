package devtools

import (
	"context"
	"io"
	"net/http"
	"strings"
	"testing"

	"app/services/contract"
	"app/services/providers/providertest"
)

func logsnagTestExecutor(t *testing.T, handler http.HandlerFunc) *logsnagExecutor {
	t.Helper()

	server := providertest.NewProviderTestServer(t, handler)
	executor := NewLogsnagExecutor()
	executor.client, executor.baseURL = server.Client(), server.URL

	return executor
}

func TestLogsnagExecutorActions(t *testing.T) {
	t.Parallel()
	tests := []struct {
		action string
		method string
		path   string
		input  map[string]any
	}{
		{"logsnag.publish_event", http.MethodPost, "/log", map[string]any{"project": "p", "channel": "c", "event": "e", "parser": "markdown"}},
		{"logsnag.identify_user", http.MethodPost, "/identify", map[string]any{"project": "p", "user_id": "u", "properties": map[string]any{"plan": "pro"}}},
		{"logsnag.publish_insight", http.MethodPost, "/insight", map[string]any{"project": "p", "title": "t", "value": 12}},
		{"logsnag.mutate_insight", http.MethodPatch, "/insight", map[string]any{"project": "p", "title": "t", "value": 13}},
	}
	for _, test := range tests {
		t.Run(test.action, func(t *testing.T) {
			t.Parallel()
			executor := logsnagTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
				if r.Method != test.method || r.URL.Path != test.path {
					t.Errorf("request = %s %s, want %s %s", r.Method, r.URL.Path, test.method, test.path)
				}
				if r.Header.Get("Authorization") != "Bearer secret" {
					t.Errorf("authorization = %q", r.Header.Get("Authorization"))
				}
				raw, _ := io.ReadAll(r.Body)
				for key, want := range test.input {
					if !strings.Contains(string(raw), `"`+key+`"`) {
						t.Errorf("body %q missing %s", raw, key)
					}
					if key == "project" && !strings.Contains(string(raw), `"p"`) {
						t.Errorf("body missing project value: %q", raw)
					}
					_ = want
				}
				_, _ = io.WriteString(w, `{"ok":true}`)
			})

			out, err := executor.Execute(context.Background(), contract.ExecuteRequest{
				ActionID: test.action, Input: test.input, Credentials: `{"apiKey":"secret"}`,
			})
			if err != nil {
				t.Fatalf("execute: %v", err)
			}
			result, ok := out.(map[string]any)
			if !ok || result["ok"] != true {
				t.Fatalf("output = %#v", out)
			}
		})
	}
}

func TestLogsnagExecutorInputValidation(t *testing.T) {
	t.Parallel()
	executor := logsnagTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		t.Errorf("unexpected upstream call")
	})
	for _, input := range []map[string]any{
		{},
		{"project": "p"},
		{"project": "p", "channel": "c", "event": "e", "parser": "invalid"},
	} {
		_, err := executor.Execute(context.Background(), contract.ExecuteRequest{
			ActionID: "logsnag.publish_event", Input: input, Credentials: `{"apiKey":"secret"}`,
		})
		providertest.AssertRuntimeCode(t, err, "invalid_input")
	}
	_, err := executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID: "logsnag.unknown", Credentials: `{"apiKey":"secret"}`,
	})
	providertest.AssertRuntimeCode(t, err, "action_not_found")
}

func TestLogsnagExecutorCredentialAndUpstreamErrors(t *testing.T) {
	t.Parallel()
	for _, credentials := range []string{"", "bad", `{}`, `{"apiKey":" "}`} {
		executor := logsnagTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
			t.Errorf("unexpected upstream call")
		})
		_, err := executor.Execute(context.Background(), contract.ExecuteRequest{
			ActionID:    "logsnag.publish_event",
			Input:       map[string]any{"project": "p", "channel": "c", "event": "e"},
			Credentials: credentials,
		})
		providertest.AssertRuntimeCode(t, err, "connection_credential_invalid")
	}

	executor := logsnagTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusTooManyRequests)
		_, _ = io.WriteString(w, `{"message":"rate limited with secret"}`)
	})
	_, err := executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID:    "logsnag.publish_event",
		Input:       map[string]any{"project": "p", "channel": "c", "event": "e"},
		Credentials: `{"apiKey":"secret"}`,
	})
	providertest.RequireRuntimeStatus(t, err, "rate_limited", http.StatusTooManyRequests)
	if strings.Contains(err.Error(), "secret") {
		t.Fatalf("credential leaked in error: %v", err)
	}
}
