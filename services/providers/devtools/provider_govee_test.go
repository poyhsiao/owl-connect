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

func newGoveeTestExecutor(t *testing.T, handler http.HandlerFunc) (*goveeExecutor, string) {
	t.Helper()
	server := providertest.NewProviderTestServer(t, handler)
	executor := NewGoveeExecutor()
	executor.client = server.Client()
	executor.baseURL = server.URL
	return executor, `{"apiKey":"test-key"}`
}

func TestGoveeActions(t *testing.T) {
	t.Parallel()
	var gotKey, gotBody, gotPath string
	executor, credentials := newGoveeTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		gotKey, gotPath = r.Header.Get("Govee-API-Key"), r.URL.Path
		raw, _ := io.ReadAll(r.Body)
		gotBody = string(raw)
		_, _ = w.Write([]byte(`{"code":200,"payload":{"capabilities":[]}}`))
	})
	out, err := executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID: "govee.get_device_state", Input: map[string]any{"sku": "H6160", "device": "01:02"}, Credentials: credentials,
	})
	if err != nil {
		t.Fatalf("get_device_state: %v", err)
	}
	if gotKey != "test-key" || gotPath != "/router/api/v1/device/state" {
		t.Fatalf("key=%q path=%q", gotKey, gotPath)
	}
	if !strings.Contains(gotBody, `"sku":"H6160"`) || !strings.Contains(gotBody, `"device":"01:02"`) || !strings.Contains(gotBody, `"requestId"`) {
		t.Fatalf("body = %s", gotBody)
	}
	if out.(map[string]any)["payload"] == nil {
		t.Fatalf("out = %#v", out)
	}
}

func TestGoveeValidationCredentialAndUpstreamError(t *testing.T) {
	t.Parallel()
	executor, credentials := newGoveeTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusUnauthorized)
		_, _ = w.Write([]byte(`{"message":"bad key test-key"}`))
	})
	_, err := executor.Execute(context.Background(), contract.ExecuteRequest{ActionID: "govee.get_device_state", Input: map[string]any{"sku": "H6160", "device": "01:02"}, Credentials: credentials})
	providertest.RequireRuntimeStatus(t, err, "provider_error", http.StatusBadGateway)
	if !strings.Contains(err.Error(), "[REDACTED]") || strings.Contains(err.Error(), "test-key") {
		t.Fatalf("message = %q", err.Error())
	}
	_, err = executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID: "govee.get_device_state", Input: map[string]any{"sku": "H6160"}, Credentials: credentials,
	})
	providertest.AssertRuntimeCode(t, err, "invalid_input")

	for _, creds := range []string{"", "not json", "{\"apiKey\":\" \"}"} {
		_, err := executor.Execute(context.Background(), contract.ExecuteRequest{ActionID: "govee.get_device_state", Credentials: creds})
		providertest.AssertRuntimeCode(t, err, "connection_credential_invalid")
	}
	_, err = executor.Execute(context.Background(), contract.ExecuteRequest{ActionID: "govee.nope"})
	providertest.AssertRuntimeCode(t, err, "action_not_found")
}
