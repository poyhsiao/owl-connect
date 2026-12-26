package comms

import (
	"context"
	"net/http"
	"strings"
	"testing"

	"app/services/contract"
	"app/services/providers/providertest"
)

const vestaboardTestCredentials = `{"apiKey":"vestaboard-secret"}`

func newVestaboardTestExecutor(t *testing.T, handler http.HandlerFunc) *vestaboardExecutor {
	t.Helper()
	server := providertest.NewProviderTestServer(t, handler)
	executor := NewVestaboardExecutor()
	executor.client, executor.baseURL = server.Client(), server.URL
	return executor
}

func TestVestaboardActions(t *testing.T) {
	t.Parallel()

	cases := []struct {
		action, method, path, response, wantKey string
		input                                   map[string]any
	}{
		{action: "vestaboard.get_current_message", method: http.MethodGet, path: "/", wantKey: "currentMessage",
			response: `{"currentMessage":{"id":"m1","layout":"[[0,1,2],[3,4,5]]"}}`},
		{action: "vestaboard.send_message", method: http.MethodPost, path: "/", wantKey: "status",
			response: `{"status":"sent","id":"m2","created":1700000000}`, input: map[string]any{"text": "hello"}},
		{action: "vestaboard.get_transition", method: http.MethodGet, path: "/transition", wantKey: "transition",
			response: `{"transition":"wave","transitionSpeed":"gentle"}`},
		{action: "vestaboard.set_transition", method: http.MethodPut, path: "/transition", wantKey: "transitionSpeed",
			response: `{"transition":"drift","transitionSpeed":"fast"}`,
			input:    map[string]any{"transition": "drift", "transitionSpeed": "fast"}},
	}

	for _, tc := range cases {
		t.Run(tc.action, func(t *testing.T) {
			t.Parallel()
			executor := newVestaboardTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
				if r.Method != tc.method || r.URL.Path != tc.path {
					t.Errorf("request = %s %s, want %s %s", r.Method, r.URL.Path, tc.method, tc.path)
				}
				if got := r.Header.Get("x-vestaboard-token"); got != "vestaboard-secret" {
					t.Errorf("x-vestaboard-token = %q", got)
				}
				_, _ = w.Write([]byte(tc.response))
			})
			out, err := executor.Execute(context.Background(), contract.ExecuteRequest{
				ActionID: tc.action, Credentials: vestaboardTestCredentials, Input: tc.input,
			})
			if err != nil {
				t.Fatalf("Execute: %v", err)
			}
			result, ok := out.(map[string]any)
			if !ok {
				t.Fatalf("output = %T, want object", out)
			}
			if _, ok := result[tc.wantKey]; !ok {
				t.Fatalf("missing %q in %#v", tc.wantKey, result)
			}
			if tc.action == "vestaboard.get_current_message" {
				message := result["currentMessage"].(map[string]any)
				if message["rows"] != 2 || message["columns"] != 3 {
					t.Fatalf("message = %#v", message)
				}
			}
		})
	}
}

func TestVestaboardValidationAndErrors(t *testing.T) {
	t.Parallel()

	executor := newVestaboardTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusBadRequest)
		_, _ = w.Write([]byte(`{"message":"invalid vestaboard-secret"}`))
	})

	_, err := executor.Execute(context.Background(), contract.ExecuteRequest{ActionID: "vestaboard.get_transition", Credentials: `bad`})
	providertest.AssertRuntimeCode(t, err, contract.ErrCredentialInvalid.Code)

	_, err = executor.Execute(context.Background(), contract.ExecuteRequest{ActionID: "vestaboard.send_message", Credentials: vestaboardTestCredentials})
	providertest.AssertRuntimeCode(t, err, contract.ErrInvalidInput.Code)

	_, err = executor.Execute(context.Background(), contract.ExecuteRequest{ActionID: "vestaboard.set_transition", Credentials: vestaboardTestCredentials,
		Input: map[string]any{"transition": "unknown", "transitionSpeed": "fast"}})
	providertest.AssertRuntimeCode(t, err, contract.ErrInvalidInput.Code)

	_, err = executor.Execute(context.Background(), contract.ExecuteRequest{ActionID: "vestaboard.unknown", Credentials: vestaboardTestCredentials})
	providertest.AssertRuntimeCode(t, err, contract.ErrActionNotFound.Code)

	_, err = executor.Execute(context.Background(), contract.ExecuteRequest{ActionID: "vestaboard.get_transition", Credentials: vestaboardTestCredentials})
	providertest.RequireRuntimeStatus(t, err, "provider_error", http.StatusBadRequest)
	if strings.Contains(err.Error(), "vestaboard-secret") || !strings.Contains(err.Error(), "[REDACTED]") {
		t.Fatalf("secret leaked: %v", err)
	}

	limited := newVestaboardTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusTooManyRequests)
		_, _ = w.Write([]byte(`{"message":"slow down"}`))
	})
	_, err = limited.Execute(context.Background(), contract.ExecuteRequest{ActionID: "vestaboard.get_transition", Credentials: vestaboardTestCredentials})
	providertest.RequireRuntimeStatus(t, err, "rate_limited", http.StatusTooManyRequests)
}
