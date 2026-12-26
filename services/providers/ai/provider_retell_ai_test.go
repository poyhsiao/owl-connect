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

const retellAITestCredentials = `{"apiKey":"retell-secret"}`

func newRetellAITestExecutor(t *testing.T, handler http.HandlerFunc) *retellAIExecutor {
	t.Helper()

	server := providertest.NewProviderTestServer(t, handler)
	executor := NewRetellAIExecutor()
	executor.client, executor.baseURL = server.Client(), server.URL
	return executor
}

func TestRetellAIActions(t *testing.T) {
	t.Parallel()

	cases := []struct {
		action     string
		input      map[string]any
		wantMethod string
		wantPath   string
		wantQuery  map[string]string
		wantBody   map[string]any
	}{
		{action: "retell_ai.list_voices", wantPath: "/list-voices"},
		{action: "retell_ai.get_voice", input: map[string]any{"voiceId": "v1"}, wantPath: "/get-voice/v1"},
		{action: "retell_ai.list_voice_agents", input: map[string]any{"limit": float64(10)}, wantMethod: http.MethodPost, wantPath: "/v2/list-agents", wantQuery: map[string]string{"limit": "10"}, wantBody: map[string]any{"filter_criteria": map[string]any{"channel": map[string]any{"type": "string", "op": "eq", "value": "voice"}}}},
		{action: "retell_ai.get_voice_agent", input: map[string]any{"agentId": "a1", "version": float64(2)}, wantPath: "/get-agent/a1", wantQuery: map[string]string{"version": "2"}},
		{action: "retell_ai.list_phone_numbers", input: map[string]any{"limit": float64(5)}, wantPath: "/v2/list-phone-numbers", wantQuery: map[string]string{"limit": "5"}},
		{action: "retell_ai.get_phone_number", input: map[string]any{"phoneNumber": "+15551234567"}, wantPath: "/get-phone-number/%2B15551234567"},
		{action: "retell_ai.list_calls", input: map[string]any{"limit": float64(20), "agentIds": []any{"a1"}, "callStatuses": []any{"ended"}}, wantMethod: http.MethodPost, wantPath: "/v3/list-calls", wantBody: map[string]any{"limit": float64(20)}},
		{action: "retell_ai.get_call", input: map[string]any{"callId": "c1"}, wantPath: "/v2/get-call/c1"},
	}

	for _, tc := range cases {
		t.Run(tc.action, func(t *testing.T) {
			t.Parallel()
			method := tc.wantMethod
			if method == "" {
				method = http.MethodGet
			}
			executor := newRetellAITestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
				if r.Method != method || r.URL.EscapedPath() != tc.wantPath {
					t.Errorf("request = %s %s, want %s %s", r.Method, r.URL.EscapedPath(), method, tc.wantPath)
				}
				if got := r.Header.Get("Authorization"); got != "Bearer retell-secret" {
					t.Errorf("authorization = %q", got)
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
						if body[key] != nil && jsonString(body[key]) != jsonString(want) {
							t.Errorf("body[%s] = %v, want %v", key, body[key], want)
						}
					}
				}
				if tc.action == "retell_ai.list_voices" {
					_, _ = w.Write([]byte(`[{"voice_id":"v1","voice_name":"Ada","provider":"elevenlabs","gender":"female"}]`))
					return
				}
				if strings.Contains(tc.action, "list_") {
					_, _ = w.Write([]byte(`{"items":[],"has_more":false,"pagination_key":null,"total":0}`))
					return
				}
				_, _ = w.Write([]byte(`{"voice_id":"v1","voice_name":"Ada","provider":"elevenlabs","gender":"female","agent_id":"a1","phone_number":"+15551234567","call_id":"c1"}`))
			})
			out, err := executor.Execute(context.Background(), contract.ExecuteRequest{
				ActionID: tc.action, Credentials: retellAITestCredentials, Input: tc.input,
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

func jsonString(value any) string {
	raw, _ := json.Marshal(value)
	return string(raw)
}

func TestRetellAIValidationAndErrors(t *testing.T) {
	t.Parallel()

	executor := newRetellAITestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusUnauthorized)
		_, _ = w.Write([]byte(`{"message":"retell-secret rejected"}`))
	})

	_, err := executor.Execute(context.Background(), contract.ExecuteRequest{ActionID: "retell_ai.list_voices", Credentials: "bad"})
	providertest.AssertRuntimeCode(t, err, contract.ErrCredentialInvalid.Code)

	_, err = executor.Execute(context.Background(), contract.ExecuteRequest{ActionID: "retell_ai.get_call", Credentials: retellAITestCredentials})
	providertest.AssertRuntimeCode(t, err, contract.ErrInvalidInput.Code)

	_, err = executor.Execute(context.Background(), contract.ExecuteRequest{ActionID: "retell_ai.list_voices", Credentials: retellAITestCredentials})
	providertest.AssertRuntimeCode(t, err, contract.ErrInvalidInput.Code)
	if !strings.Contains(err.Error(), "[REDACTED]") || strings.Contains(err.Error(), "retell-secret") {
		t.Fatalf("secret leaked: %v", err)
	}

	_, err = executor.Execute(context.Background(), contract.ExecuteRequest{ActionID: "retell_ai.unknown", Credentials: retellAITestCredentials})
	providertest.AssertRuntimeCode(t, err, contract.ErrActionNotFound.Code)
}
