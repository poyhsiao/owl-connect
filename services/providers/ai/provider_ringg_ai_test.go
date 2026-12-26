package ai

import (
	"context"
	"encoding/json"
	"net/http"
	"strings"
	"testing"

	"app/services/contract"
	"app/services/providers/providertest"
)

const ringgAITestCredentials = `{"apiKey":"ringg-secret"}`

func newRinggAITestExecutor(t *testing.T, handler http.HandlerFunc) *ringgAIExecutor {
	t.Helper()

	server := providertest.NewProviderTestServer(t, handler)
	executor := NewRinggAIExecutor()
	executor.client, executor.baseURL = server.Client(), server.URL
	return executor
}

func TestRinggAIActions(t *testing.T) {
	t.Parallel()

	cases := []struct {
		action     string
		input      map[string]any
		wantMethod string
		wantPath   string
		wantQuery  map[string]string
		wantBody   map[string]any
	}{
		{action: "ringg_ai.get_workspace", wantPath: "/workspace"},
		{action: "ringg_ai.list_assistants", input: map[string]any{"limit": float64(10)}, wantPath: "/agent/all", wantQuery: map[string]string{"limit": "10"}},
		{action: "ringg_ai.get_assistant", input: map[string]any{"id": "a1"}, wantPath: "/agent/a1"},
		{action: "ringg_ai.list_voices", input: map[string]any{"language": "en"}, wantPath: "/agent/voices", wantQuery: map[string]string{"language": "en"}},
		{action: "ringg_ai.list_workspace_numbers", wantPath: "/workspace/numbers"},
		{action: "ringg_ai.initiate_call", input: map[string]any{"name": "Ada", "mobile_number": "+15551234567", "agent_id": "a1"}, wantMethod: http.MethodPost, wantPath: "/calling/outbound/individual", wantBody: map[string]any{"name": "Ada"}},
		{action: "ringg_ai.list_calls", input: map[string]any{"limit": float64(5)}, wantPath: "/calling/history", wantQuery: map[string]string{"limit": "5"}},
		{action: "ringg_ai.get_call", input: map[string]any{"id": "c1"}, wantPath: "/calling/call-details", wantQuery: map[string]string{"id": "c1"}},
	}

	for _, tc := range cases {
		t.Run(tc.action, func(t *testing.T) {
			t.Parallel()
			method := tc.wantMethod
			if method == "" {
				method = http.MethodGet
			}
			executor := newRinggAITestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
				if r.Method != method || r.URL.Path != tc.wantPath {
					t.Errorf("request = %s %s, want %s %s", r.Method, r.URL.Path, method, tc.wantPath)
				}
				if got := r.Header.Get("X-API-KEY"); got != "ringg-secret" {
					t.Errorf("X-API-KEY = %q", got)
				}
				for key, want := range tc.wantQuery {
					if got := r.URL.Query().Get(key); got != want {
						t.Errorf("query[%s] = %q, want %q", key, got, want)
					}
				}
				if tc.wantBody != nil {
					var body map[string]any
					if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
						t.Errorf("decode body: %v", err)
					}
					for key, want := range tc.wantBody {
						if body[key] != want {
							t.Errorf("body[%s] = %v, want %v", key, body[key], want)
						}
					}
				}
				_, _ = w.Write([]byte(`{"ok":true}`))
			})
			out, err := executor.Execute(context.Background(), contract.ExecuteRequest{
				ActionID: tc.action, Credentials: ringgAITestCredentials, Input: tc.input,
			})
			if err != nil {
				t.Fatalf("Execute: %v", err)
			}
			if _, ok := out.(map[string]any); !ok {
				t.Fatalf("output = %T, want object", out)
			}
		})
	}
}

func TestRinggAIValidationAndErrors(t *testing.T) {
	t.Parallel()

	executor := newRinggAITestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusUnauthorized)
		_, _ = w.Write([]byte(`{"message":"ringg-secret rejected"}`))
	})

	_, err := executor.Execute(context.Background(), contract.ExecuteRequest{ActionID: "ringg_ai.get_workspace", Credentials: "bad"})
	providertest.AssertRuntimeCode(t, err, contract.ErrCredentialInvalid.Code)

	_, err = executor.Execute(context.Background(), contract.ExecuteRequest{ActionID: "ringg_ai.get_assistant", Credentials: ringgAITestCredentials})
	providertest.AssertRuntimeCode(t, err, contract.ErrInvalidInput.Code)

	_, err = executor.Execute(context.Background(), contract.ExecuteRequest{ActionID: "ringg_ai.initiate_call", Credentials: ringgAITestCredentials})
	providertest.AssertRuntimeCode(t, err, contract.ErrInvalidInput.Code)

	_, err = executor.Execute(context.Background(), contract.ExecuteRequest{ActionID: "ringg_ai.get_workspace", Credentials: ringgAITestCredentials})
	providertest.AssertRuntimeCode(t, err, contract.ErrProviderRequest.Code)
	if !strings.Contains(err.Error(), "[REDACTED]") || strings.Contains(err.Error(), "ringg-secret") {
		t.Fatalf("secret leaked: %v", err)
	}

	_, err = executor.Execute(context.Background(), contract.ExecuteRequest{ActionID: "ringg_ai.unknown", Credentials: ringgAITestCredentials})
	providertest.AssertRuntimeCode(t, err, contract.ErrActionNotFound.Code)
}
