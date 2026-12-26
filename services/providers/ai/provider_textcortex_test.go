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

const textcortexTestCredentials = `{"apiKey":"textcortex-secret"}`

func newTextcortexTestExecutor(t *testing.T, handler http.HandlerFunc) *textcortexExecutor {
	t.Helper()

	server := providertest.NewProviderTestServer(t, handler)
	executor := NewTextcortexExecutor()
	executor.client, executor.baseURL = server.Client(), server.URL
	return executor
}

func TestTextcortexActions(t *testing.T) {
	t.Parallel()

	cases := []struct {
		action     string
		input      map[string]any
		wantMethod string
		wantPath   string
		wantBody   map[string]any
		response   string
		wantKey    string
	}{
		{action: "textcortex.list_models", wantPath: "/models", response: `{"object":"list","data":[{"id":"m1","object":"model","created":1,"owned_by":"textcortex"}]}`, wantKey: "models"},
		{action: "textcortex.retrieve_model", input: map[string]any{"modelId": "m1"}, wantPath: "/models/m1", response: `{"id":"m1","object":"model","created":1,"owned_by":"textcortex"}`, wantKey: "model"},
		{action: "textcortex.create_chat_completion", input: map[string]any{"model": "m1", "messages": []any{map[string]any{"role": "user", "content": "hi"}}, "topP": float64(0.5)}, wantMethod: http.MethodPost, wantPath: "/chat/completions", wantBody: map[string]any{"model": "m1", "top_p": float64(0.5)}, response: `{"id":"c1","object":"chat.completion","created":1,"model":"m1","choices":[]}`, wantKey: "choices"},
	}

	for _, tc := range cases {
		t.Run(tc.action, func(t *testing.T) {
			t.Parallel()
			method := tc.wantMethod
			if method == "" {
				method = http.MethodGet
			}
			executor := newTextcortexTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
				if r.Method != method || r.URL.Path != tc.wantPath {
					t.Errorf("request = %s %s, want %s %s", r.Method, r.URL.Path, method, tc.wantPath)
				}
				if got := r.Header.Get("Authorization"); got != "Bearer textcortex-secret" {
					t.Errorf("authorization = %q", got)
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
				_, _ = w.Write([]byte(tc.response))
			})
			out, err := executor.Execute(context.Background(), contract.ExecuteRequest{
				ActionID: tc.action, Credentials: textcortexTestCredentials, Input: tc.input,
			})
			if err != nil {
				t.Fatalf("Execute: %v", err)
			}
			object, ok := out.(map[string]any)
			if !ok {
				t.Fatalf("output = %T, want object", out)
			}
			if _, ok := object[tc.wantKey]; !ok {
				t.Fatalf("output missing %q: %v", tc.wantKey, object)
			}
		})
	}
}

func TestTextcortexValidationAndErrors(t *testing.T) {
	t.Parallel()

	executor := newTextcortexTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusUnauthorized)
		_, _ = w.Write([]byte(`{"error":{"message":"textcortex-secret rejected"}}`))
	})

	_, err := executor.Execute(context.Background(), contract.ExecuteRequest{ActionID: "textcortex.list_models", Credentials: "bad"})
	providertest.AssertRuntimeCode(t, err, contract.ErrCredentialInvalid.Code)

	_, err = executor.Execute(context.Background(), contract.ExecuteRequest{ActionID: "textcortex.retrieve_model", Credentials: textcortexTestCredentials})
	providertest.AssertRuntimeCode(t, err, contract.ErrInvalidInput.Code)

	_, err = executor.Execute(context.Background(), contract.ExecuteRequest{ActionID: "textcortex.create_chat_completion", Credentials: textcortexTestCredentials, Input: map[string]any{"model": "m1", "messages": []any{}, "stream": true}})
	providertest.AssertRuntimeCode(t, err, contract.ErrInvalidInput.Code)

	_, err = executor.Execute(context.Background(), contract.ExecuteRequest{ActionID: "textcortex.list_models", Credentials: textcortexTestCredentials})
	providertest.AssertRuntimeCode(t, err, contract.ErrProviderRequest.Code)
	if !strings.Contains(err.Error(), "[REDACTED]") || strings.Contains(err.Error(), "textcortex-secret") {
		t.Fatalf("secret leaked: %v", err)
	}

	_, err = executor.Execute(context.Background(), contract.ExecuteRequest{ActionID: "textcortex.unknown", Credentials: textcortexTestCredentials})
	providertest.AssertRuntimeCode(t, err, contract.ErrActionNotFound.Code)
}
