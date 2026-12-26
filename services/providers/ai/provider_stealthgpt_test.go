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

const stealthgptTestCredentials = `{"apiKey":"stealth-secret"}`

func newStealthgptTestExecutor(t *testing.T, handler http.HandlerFunc) *stealthgptExecutor {
	t.Helper()
	server := providertest.NewProviderTestServer(t, handler)
	executor := NewStealthgptExecutor()
	executor.client, executor.baseURL = server.Client(), server.URL
	return executor
}

func TestStealthgptActions(t *testing.T) {
	t.Parallel()

	cases := []struct {
		action     string
		input      map[string]any
		wantMethod string
		wantPath   string
		wantBody   map[string]any
	}{
		{action: "stealthgpt.generate_text", input: map[string]any{"prompt": "Write a poem", "model": "super", "tone": "College"}, wantMethod: http.MethodPost, wantPath: "/api/stealthify", wantBody: map[string]any{"prompt": "Write a poem", "rephrase": false, "model": "super", "tone": "College"}},
		{action: "stealthgpt.humanize_text", input: map[string]any{"text": "Draft text", "qualityMode": "quality"}, wantMethod: http.MethodPost, wantPath: "/api/stealthify", wantBody: map[string]any{"prompt": "Draft text", "rephrase": true, "qualityMode": "quality"}},
		{action: "stealthgpt.detect_ai_text", input: map[string]any{"text": "Analyze this"}, wantMethod: http.MethodPost, wantPath: "/api/stealthify/detect", wantBody: map[string]any{"text": "Analyze this"}},
		{action: "stealthgpt.get_balance", wantMethod: http.MethodGet, wantPath: "/api/stealthify/balance"},
	}

	for _, tc := range cases {
		t.Run(tc.action, func(t *testing.T) {
			t.Parallel()
			executor := newStealthgptTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
				if r.Method != tc.wantMethod || r.URL.Path != tc.wantPath {
					t.Errorf("request = %s %s, want %s %s", r.Method, r.URL.Path, tc.wantMethod, tc.wantPath)
				}
				if got := r.Header.Get("api-token"); got != "stealth-secret" {
					t.Errorf("api-token = %q", got)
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
					if key := "text"; tc.action == "stealthgpt.humanize_text" {
						if _, ok := body[key]; ok {
							t.Errorf("body must omit %s", key)
						}
					}
				}
				_, _ = w.Write([]byte(`{"result":"ok","credits":100,"howLikelyToBeDetected":12}`))
			})
			out, err := executor.Execute(context.Background(), contract.ExecuteRequest{
				ActionID: tc.action, Credentials: stealthgptTestCredentials, Input: tc.input,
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

func TestStealthgptValidationAndErrors(t *testing.T) {
	t.Parallel()

	executor := newStealthgptTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusUnauthorized)
		_, _ = w.Write([]byte(`{"message":"stealth-secret rejected"}`))
	})

	_, err := executor.Execute(context.Background(), contract.ExecuteRequest{ActionID: "stealthgpt.get_balance", Credentials: `bad`})
	providertest.AssertRuntimeCode(t, err, contract.ErrCredentialInvalid.Code)

	_, err = executor.Execute(context.Background(), contract.ExecuteRequest{ActionID: "stealthgpt.generate_text", Credentials: stealthgptTestCredentials})
	providertest.AssertRuntimeCode(t, err, contract.ErrInvalidInput.Code)

	_, err = executor.Execute(context.Background(), contract.ExecuteRequest{ActionID: "stealthgpt.detect_ai_text", Credentials: stealthgptTestCredentials})
	providertest.AssertRuntimeCode(t, err, contract.ErrInvalidInput.Code)

	_, err = executor.Execute(context.Background(), contract.ExecuteRequest{ActionID: "stealthgpt.get_balance", Credentials: stealthgptTestCredentials})
	if !strings.Contains(err.Error(), "[REDACTED]") || strings.Contains(err.Error(), "stealth-secret") {
		t.Fatalf("secret leaked: %v", err)
	}

	_, err = executor.Execute(context.Background(), contract.ExecuteRequest{ActionID: "stealthgpt.unknown", Credentials: stealthgptTestCredentials})
	providertest.AssertRuntimeCode(t, err, contract.ErrActionNotFound.Code)

	limited := newStealthgptTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusTooManyRequests)
		_, _ = w.Write([]byte(`{"message":"slow down"}`))
	})
	_, err = limited.Execute(context.Background(), contract.ExecuteRequest{ActionID: "stealthgpt.get_balance", Credentials: stealthgptTestCredentials})
	providertest.RequireRuntimeStatus(t, err, "rate_limited", http.StatusTooManyRequests)
}
