package productivity

import (
	"context"
	"net/http"
	"strings"
	"testing"

	"app/services/contract"
	"app/services/providers/providertest"
)

const waiverforeverTestCredentials = `{"apiKey":"test-secret"}`

func newWaiverforeverTestExecutor(t *testing.T, handler http.HandlerFunc) *WaiverforeverExecutor {
	t.Helper()
	server := providertest.NewProviderTestServer(t, handler)
	executor := NewWaiverforeverExecutor()
	executor.client, executor.baseURL = server.Client(), server.URL
	return executor
}

func TestWaiverforeverActions(t *testing.T) {
	t.Parallel()
	cases := []struct {
		action string
		input  map[string]any
	}{
		{action: "waiverforever.create_template_signing_link", input: map[string]any{"template_id": "sample"}},
		{action: "waiverforever.get_user_info", input: map[string]any{}},
		{action: "waiverforever.create_waiver_request", input: map[string]any{"name": "sample", "size": 1, "template_id": "sample"}},
		{action: "waiverforever.search_waivers", input: map[string]any{}},
	}
	for _, tc := range cases {
		t.Run(tc.action, func(t *testing.T) {
			executor := newWaiverforeverTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
				if r.Header.Get("X-API-Key") != "test-secret" {
					t.Errorf("missing auth header")
				}
				w.Header().Set("content-type", "application/json")
				_, _ = w.Write([]byte(`{"ok":true}`))
			})
			result, err := executor.Execute(context.Background(), contract.ExecuteRequest{
				ActionID: tc.action, Credentials: waiverforeverTestCredentials, Input: tc.input,
			})
			if err != nil {
				t.Fatalf("Execute(%s) failed: %v", tc.action, err)
			}
			record, ok := result.(map[string]any)
			if !ok || record["ok"] != true {
				t.Fatalf("Execute(%s) = %#v", tc.action, result)
			}
		})
	}
}

func TestWaiverforeverValidationAndErrors(t *testing.T) {
	t.Parallel()
	executor := newWaiverforeverTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("content-type", "application/json")
		_, _ = w.Write([]byte(`{"ok":true}`))
	})

	_, err := executor.Execute(context.Background(), contract.ExecuteRequest{ActionID: "waiverforever.create_template_signing_link", Credentials: "bad"})
	providertest.AssertRuntimeCode(t, err, contract.ErrCredentialInvalid.Code)

	_, err = executor.Execute(context.Background(), contract.ExecuteRequest{ActionID: "waiverforever.create_template_signing_link", Credentials: waiverforeverTestCredentials})
	providertest.AssertRuntimeCode(t, err, contract.ErrInvalidInput.Code)

	_, err = executor.Execute(context.Background(), contract.ExecuteRequest{ActionID: "waiverforever" + ".unknown", Credentials: waiverforeverTestCredentials})
	providertest.AssertRuntimeCode(t, err, contract.ErrActionNotFound.Code)

	limited := newWaiverforeverTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("content-type", "application/json")
		w.WriteHeader(http.StatusTooManyRequests)
		_, _ = w.Write([]byte(`{"message":"test-secret rate limited"}`))
	})
	_, err = limited.Execute(context.Background(), contract.ExecuteRequest{ActionID: "waiverforever.create_template_signing_link", Credentials: waiverforeverTestCredentials, Input: map[string]any{"template_id": "sample"}})
	if err == nil || strings.Contains(err.Error(), "test-secret") {
		t.Fatalf("error = %v", err)
	}
	providertest.RequireRuntimeStatus(t, err, "rate_limited", http.StatusTooManyRequests)

	upstream := newWaiverforeverTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("content-type", "application/json")
		w.WriteHeader(http.StatusBadGateway)
		_, _ = w.Write([]byte(`{"message":"upstream failed"}`))
	})
	_, err = upstream.Execute(context.Background(), contract.ExecuteRequest{ActionID: "waiverforever.create_template_signing_link", Credentials: waiverforeverTestCredentials, Input: map[string]any{"template_id": "sample"}})
	providertest.RequireRuntimeStatus(t, err, "provider_error", http.StatusBadGateway)
}
