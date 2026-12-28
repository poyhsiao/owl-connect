package productivity

import (
	"context"
	"net/http"
	"strings"
	"testing"

	"app/services/contract"
	"app/services/providers/providertest"
)

const twenty_crmTestCredentials = `{"apiKey":"test-secret"}`

func newTwentyCrmTestExecutor(t *testing.T, handler http.HandlerFunc) *TwentyCrmExecutor {
	t.Helper()
	server := providertest.NewProviderTestServer(t, handler)
	executor := NewTwentyCrmExecutor()
	executor.client, executor.baseURL = server.Client(), server.URL
	return executor
}

func TestTwentyCrmActions(t *testing.T) {
	t.Parallel()
	cases := []struct {
		action string
		input  map[string]any
	}{
		{action: "twenty_crm.list_metadata_objects", input: map[string]any{"data": map[string]any{"name": "Ada"}, "id": "rec-1", "objectNamePlural": "companies"}},
		{action: "twenty_crm.list_records", input: map[string]any{"data": map[string]any{"name": "Ada"}, "id": "rec-1", "objectNamePlural": "companies"}},
		{action: "twenty_crm.create_record", input: map[string]any{"data": map[string]any{"name": "Ada"}, "id": "rec-1", "objectNamePlural": "companies"}},
		{action: "twenty_crm.delete_record", input: map[string]any{"data": map[string]any{"name": "Ada"}, "id": "rec-1", "objectNamePlural": "companies"}},
	}
	for _, tc := range cases {
		t.Run(tc.action, func(t *testing.T) {
			executor := newTwentyCrmTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
				if r.Header.Get("authorization") != "Bearer test-secret" {
					t.Errorf("missing auth header")
				}
				w.Header().Set("content-type", "application/json")
				_, _ = w.Write([]byte(`{"ok":true}`))
			})
			result, err := executor.Execute(context.Background(), contract.ExecuteRequest{
				ActionID: tc.action, Credentials: twenty_crmTestCredentials, Input: tc.input,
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

func TestTwentyCrmValidationAndErrors(t *testing.T) {
	t.Parallel()
	executor := newTwentyCrmTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("content-type", "application/json")
		_, _ = w.Write([]byte(`{"ok":true}`))
	})

	_, err := executor.Execute(context.Background(), contract.ExecuteRequest{ActionID: "twenty_crm.list_metadata_objects", Credentials: "bad"})
	providertest.AssertRuntimeCode(t, err, contract.ErrCredentialInvalid.Code)

	_, err = executor.Execute(context.Background(), contract.ExecuteRequest{ActionID: "twenty_crm.list_records", Credentials: twenty_crmTestCredentials})
	providertest.AssertRuntimeCode(t, err, contract.ErrInvalidInput.Code)

	_, err = executor.Execute(context.Background(), contract.ExecuteRequest{ActionID: "twenty_crm" + ".unknown", Credentials: twenty_crmTestCredentials})
	providertest.AssertRuntimeCode(t, err, contract.ErrActionNotFound.Code)

	limited := newTwentyCrmTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("content-type", "application/json")
		w.WriteHeader(http.StatusTooManyRequests)
		_, _ = w.Write([]byte(`{"message":"test-secret rate limited"}`))
	})
	_, err = limited.Execute(context.Background(), contract.ExecuteRequest{ActionID: "twenty_crm.list_metadata_objects", Credentials: twenty_crmTestCredentials, Input: map[string]any{"data": map[string]any{"name": "Ada"}, "id": "rec-1", "objectNamePlural": "companies"}})
	if err == nil || strings.Contains(err.Error(), "test-secret") {
		t.Fatalf("error = %v", err)
	}
	providertest.RequireRuntimeStatus(t, err, "rate_limited", http.StatusTooManyRequests)

	upstream := newTwentyCrmTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("content-type", "application/json")
		w.WriteHeader(http.StatusBadGateway)
		_, _ = w.Write([]byte(`{"message":"upstream failed"}`))
	})
	_, err = upstream.Execute(context.Background(), contract.ExecuteRequest{ActionID: "twenty_crm.list_metadata_objects", Credentials: twenty_crmTestCredentials, Input: map[string]any{"data": map[string]any{"name": "Ada"}, "id": "rec-1", "objectNamePlural": "companies"}})
	providertest.RequireRuntimeStatus(t, err, "provider_error", http.StatusBadGateway)
}
