package comms

import (
	"context"
	"net/http"
	"strings"
	"testing"

	"app/services/contract"
	"app/services/providers/providertest"
)

const intercomTestCredentials = `{"accessToken":"test-secret","tokenType":"Bearer"}`

func newIntercomTestExecutor(t *testing.T, handler http.HandlerFunc) *IntercomExecutor {
	t.Helper()
	server := providertest.NewProviderTestServer(t, handler)
	executor := NewIntercomExecutor()
	executor.client, executor.baseURL = server.Client(), server.URL
	return executor
}

func TestIntercomActions(t *testing.T) {
	t.Parallel()
	cases := []struct {
		action string
		input  map[string]any
	}{
		{action: "intercom.get_admin", input: map[string]any{"adminId": "sample", "articleId": "sample", "contactId": "sample", "externalId": "sample", "jobId": "sample", "ticketId": "sample"}},
		{action: "intercom.get_article", input: map[string]any{"adminId": "sample", "articleId": "sample", "contactId": "sample", "externalId": "sample", "jobId": "sample", "ticketId": "sample"}},
		{action: "intercom.close_conversation", input: map[string]any{"adminId": "sample", "articleId": "sample", "contactId": "sample", "conversationId": "sample", "externalId": "sample", "jobId": "sample", "ticketId": "sample"}},
		{action: "intercom.create_contact", input: map[string]any{"adminId": "sample", "articleId": "sample", "contactId": "sample", "externalId": "sample", "jobId": "sample", "ticketId": "sample"}},
	}
	for _, tc := range cases {
		t.Run(tc.action, func(t *testing.T) {
			executor := newIntercomTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
				if r.Header.Get("authorization") != "Bearer test-secret" {
					t.Errorf("missing auth header: %q", r.Header.Get("authorization"))
				}
				w.Header().Set("content-type", "application/json")
				_, _ = w.Write([]byte(`{"ok":true}`))
			})
			result, err := executor.Execute(context.Background(), contract.ExecuteRequest{
				ActionID: tc.action, Credentials: intercomTestCredentials, Input: tc.input,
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

func TestIntercomValidationAndErrors(t *testing.T) {
	t.Parallel()
	executor := newIntercomTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("content-type", "application/json")
		_, _ = w.Write([]byte(`{"ok":true}`))
	})

	_, err := executor.Execute(context.Background(), contract.ExecuteRequest{ActionID: "intercom.get_admin", Credentials: "bad"})
	providertest.AssertRuntimeCode(t, err, contract.ErrCredentialInvalid.Code)

	_, err = executor.Execute(context.Background(), contract.ExecuteRequest{ActionID: "intercom.close_conversation", Credentials: intercomTestCredentials})
	providertest.AssertRuntimeCode(t, err, contract.ErrInvalidInput.Code)

	_, err = executor.Execute(context.Background(), contract.ExecuteRequest{ActionID: "intercom" + ".unknown", Credentials: intercomTestCredentials})
	providertest.AssertRuntimeCode(t, err, contract.ErrActionNotFound.Code)

	limited := newIntercomTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("content-type", "application/json")
		w.WriteHeader(http.StatusTooManyRequests)
		_, _ = w.Write([]byte(`{"message":"test-secret rate limited"}`))
	})
	_, err = limited.Execute(context.Background(), contract.ExecuteRequest{ActionID: "intercom.get_admin", Credentials: intercomTestCredentials, Input: map[string]any{"adminId": "sample", "articleId": "sample", "contactId": "sample", "externalId": "sample", "jobId": "sample", "ticketId": "sample"}})
	if err == nil || strings.Contains(err.Error(), "test-secret") {
		t.Fatalf("error = %v", err)
	}
	providertest.RequireRuntimeStatus(t, err, "rate_limited", http.StatusTooManyRequests)

	upstream := newIntercomTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("content-type", "application/json")
		w.WriteHeader(http.StatusBadGateway)
		_, _ = w.Write([]byte(`{"message":"upstream failed"}`))
	})
	_, err = upstream.Execute(context.Background(), contract.ExecuteRequest{ActionID: "intercom.get_admin", Credentials: intercomTestCredentials, Input: map[string]any{"adminId": "sample", "articleId": "sample", "contactId": "sample", "externalId": "sample", "jobId": "sample", "ticketId": "sample"}})
	providertest.RequireRuntimeStatus(t, err, "provider_error", http.StatusBadGateway)
}
