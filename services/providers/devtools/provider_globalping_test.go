package devtools

import (
	"context"
	"net/http"
	"strings"
	"testing"

	"app/services/contract"
	"app/services/providers/providertest"
	"io"
)

func newGlobalpingTestExecutor(t *testing.T, handler http.HandlerFunc) (*globalpingExecutor, string) {
	t.Helper()
	server := providertest.NewProviderTestServer(t, handler)
	executor := NewGlobalpingExecutor()
	executor.client = server.Client()
	executor.baseURL = server.URL
	return executor, `{"apiKey":"test-key"}`
}

func TestGlobalpingActions(t *testing.T) {
	t.Parallel()
	var gotBody, gotAuth string
	executor, credentials := newGlobalpingTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		gotAuth = r.Header.Get("Authorization")
		raw, _ := io.ReadAll(r.Body)
		gotBody = string(raw)
		if r.URL.Path != "/v1/measurements" || r.Method != http.MethodPost {
			t.Errorf("request = %s %s", r.Method, r.URL.Path)
		}
		_, _ = w.Write([]byte(`{"id":"abc","type":"ping","status":"created"}`))
	})
	out, err := executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID:    "globalping.create_measurement",
		Input:       map[string]any{"type": "ping", "target": "example.com", "measurement_options": map[string]any{"packets": float64(3)}},
		Credentials: credentials,
	})
	if err != nil {
		t.Fatalf("create_measurement: %v", err)
	}
	if gotAuth != "Bearer test-key" || gotBody != `{"measurement_options":{"packets":3},"target":"example.com","type":"ping"}` {
		t.Fatalf("auth=%q body=%s", gotAuth, gotBody)
	}
	if out.(map[string]any)["id"] != "abc" {
		t.Fatalf("out = %#v", out)
	}
}

func TestGlobalpingValidationCredentialAndUpstreamError(t *testing.T) {
	t.Parallel()
	executor, credentials := newGlobalpingTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusBadRequest)
		_, _ = w.Write([]byte(`{"message":"bad key test-key"}`))
	})
	_, err := executor.Execute(context.Background(), contract.ExecuteRequest{ActionID: "globalping.create_measurement", Input: map[string]any{"type": "ping", "target": "example.com"}, Credentials: credentials})
	providertest.RequireRuntimeStatus(t, err, "provider_error", http.StatusBadRequest)
	if !strings.Contains(err.Error(), "[REDACTED]") || strings.Contains(err.Error(), "test-key") {
		t.Fatalf("message = %q", err.Error())
	}
	_, err = executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID: "globalping.create_measurement", Input: map[string]any{"type": "invalid", "target": "example.com"}, Credentials: credentials,
	})
	providertest.AssertRuntimeCode(t, err, "invalid_input")
	_, err = executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID:    "globalping.create_measurement",
		Input:       map[string]any{"type": "ping", "target": "example.com", "measurement_options": map[string]any{"unexpected": true}},
		Credentials: credentials,
	})
	providertest.AssertRuntimeCode(t, err, "invalid_input")

	for _, creds := range []string{"", "not json", "{\"apiKey\":\" \"}"} {
		_, err := executor.Execute(context.Background(), contract.ExecuteRequest{ActionID: "globalping.create_measurement", Credentials: creds})
		providertest.AssertRuntimeCode(t, err, "connection_credential_invalid")
	}
	_, err = executor.Execute(context.Background(), contract.ExecuteRequest{ActionID: "globalping.nope"})
	providertest.AssertRuntimeCode(t, err, "action_not_found")
}
