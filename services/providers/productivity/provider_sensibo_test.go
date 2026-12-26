package productivity

import (
	"context"
	"encoding/json"
	"net/http"
	"strings"
	"testing"

	"app/services/contract"
	"app/services/providers/providertest"
)

const sensiboTestCredentials = `{"apiKey":"sensibo-secret"}`

func newSensiboTestExecutor(t *testing.T, handler http.HandlerFunc) *sensiboExecutor {
	t.Helper()
	server := providertest.NewProviderTestServer(t, handler)
	executor := NewSensiboExecutor()
	executor.client, executor.baseURL = server.Client(), server.URL
	return executor
}

func TestSensiboActions(t *testing.T) {
	t.Parallel()

	cases := []struct {
		action, method, path string
		input                map[string]any
		response             string
	}{
		{"sensibo.list_devices", http.MethodGet, "/users/me/pods", nil, `{"result":[{"id":"P1"}]}`},
		{"sensibo.get_device", http.MethodGet, "/pods/P1", map[string]any{"device_id": "P1"}, `{"result":{"id":"P1"}}`},
		{"sensibo.get_ac_states", http.MethodGet, "/pods/P1/acStates", map[string]any{"device_id": "P1", "limit": 5}, `{"result":[{"on":true}]}`},
		{"sensibo.set_ac_state", http.MethodPost, "/pods/P1/acStates", map[string]any{"device_id": "P1", "acState": map[string]any{"on": true}}, `{"result":{"status":"success"}}`},
	}
	for _, tc := range cases {
		t.Run(tc.action, func(t *testing.T) {
			t.Parallel()
			executor := newSensiboTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
				if r.Method != tc.method || r.URL.Path != tc.path {
					t.Errorf("request = %s %s, want %s %s", r.Method, r.URL.Path, tc.method, tc.path)
				}
				if got := r.URL.Query().Get("apiKey"); got != "sensibo-secret" {
					t.Errorf("apiKey = %q", got)
				}
				if tc.action == "sensibo.set_ac_state" {
					var body map[string]any
					if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
						t.Errorf("decode body: %v", err)
					}
					if body["acState"] == nil {
						t.Errorf("body = %#v", body)
					}
				}
				_, _ = w.Write([]byte(tc.response))
			})
			out, err := executor.Execute(context.Background(), contract.ExecuteRequest{
				ActionID: tc.action, Credentials: sensiboTestCredentials, Input: tc.input,
			})
			if err != nil {
				t.Fatalf("Execute: %v", err)
			}
			if _, ok := out.(map[string]any); !ok {
				t.Fatalf("output = %#v", out)
			}
		})
	}
}

func TestSensiboValidationAndErrors(t *testing.T) {
	t.Parallel()

	executor := newSensiboTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusUnauthorized)
		_, _ = w.Write([]byte(`{"message":"sensibo-secret rejected"}`))
	})

	_, err := executor.Execute(context.Background(), contract.ExecuteRequest{ActionID: "sensibo.list_devices", Credentials: `bad`})
	providertest.AssertRuntimeCode(t, err, contract.ErrCredentialInvalid.Code)

	_, err = executor.Execute(context.Background(), contract.ExecuteRequest{ActionID: "sensibo.get_device", Credentials: sensiboTestCredentials})
	providertest.AssertRuntimeCode(t, err, contract.ErrInvalidInput.Code)

	_, err = executor.Execute(context.Background(), contract.ExecuteRequest{ActionID: "sensibo.list_devices", Credentials: sensiboTestCredentials})
	if err == nil || strings.Contains(err.Error(), "sensibo-secret") || !strings.Contains(err.Error(), "[REDACTED]") {
		t.Fatalf("error = %v, want redacted upstream error", err)
	}

	_, err = executor.Execute(context.Background(), contract.ExecuteRequest{ActionID: "sensibo.unknown", Credentials: sensiboTestCredentials})
	providertest.AssertRuntimeCode(t, err, contract.ErrActionNotFound.Code)

	limited := newSensiboTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusTooManyRequests)
		_, _ = w.Write([]byte(`{"message":"slow down"}`))
	})
	_, err = limited.Execute(context.Background(), contract.ExecuteRequest{ActionID: "sensibo.list_devices", Credentials: sensiboTestCredentials})
	providertest.RequireRuntimeStatus(t, err, "rate_limited", http.StatusTooManyRequests)
}
