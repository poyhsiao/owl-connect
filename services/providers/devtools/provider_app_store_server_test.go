package devtools

import (
	"context"
	"net/http"
	"strings"
	"testing"

	"app/services/contract"
	"app/services/providers/providertest"
)

const appStoreServerCredentials = `{"issuerId":"ISSUER123","keyId":"KEY123","bundleId":"com.example.app","environment":"production","privateKey":"` + providertest.AppleTestPrivateKey + `"}`

func newAppStoreServerTestExecutor(t *testing.T, handler http.HandlerFunc) *appStoreServerExecutor {
	t.Helper()
	server := providertest.NewProviderTestServer(t, handler)
	executor := NewAppStoreServerExecutor()
	executor.client, executor.prodOrigin, executor.sandboxOrigin = server.Client(), server.URL, server.URL
	return executor
}

func TestAppStoreServerActions(t *testing.T) {
	t.Parallel()
	var seen []string
	executor := newAppStoreServerTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		if !strings.HasPrefix(r.Header.Get("authorization"), "Bearer ") {
			t.Errorf("authorization = %q", r.Header.Get("authorization"))
		}
		seen = append(seen, r.Method+" "+r.URL.Path+"?"+r.URL.RawQuery)
		_, _ = w.Write([]byte(`{"signedTransactionInfo":"jws-token"}`))
	})
	ctx := context.Background()
	for _, tc := range []struct {
		action string
		input  map[string]any
		want   string
	}{
		{"app_store_server.get_transaction_info", map[string]any{"transactionId": "t1"}, "GET /inApps/v1/transactions/t1"},
		{"app_store_server.get_app_transaction_info", map[string]any{"transactionId": "t1"}, "/inApps/v1/transactions/t1/appTransaction"},
		{"app_store_server.get_transaction_history", map[string]any{"transactionId": "t1", "revision": "r1"}, "revision=r1"},
		{"app_store_server.get_all_subscription_statuses", map[string]any{"transactionId": "t1"}, "/inApps/v1/subscriptions/t1"},
		{"app_store_server.finish_transaction", map[string]any{"transactionId": "t1"}, "POST /inApps/v1/transactions/t1/finish"},
		{"app_store_server.get_refund_history", map[string]any{"transactionId": "t1"}, "/inApps/v2/refund/lookup/t1"},
		{"app_store_server.request_test_notification", nil, "POST /inApps/v1/notifications/test"},
		{"app_store_server.get_notification_history", map[string]any{"startDate": "1", "endDate": "2"}, "/inApps/v2/notifications?"},
	} {
		out, err := executor.Execute(ctx, contract.ExecuteRequest{ActionID: tc.action, Credentials: appStoreServerCredentials, Input: tc.input})
		if err != nil {
			t.Fatalf("%s: %v", tc.action, err)
		}
		if out.(map[string]any)["signedTransactionInfo"] != "jws-token" {
			t.Fatalf("%s output = %#v", tc.action, out)
		}
		if !strings.Contains(seen[len(seen)-1], tc.want) {
			t.Fatalf("%s request = %q, want %q", tc.action, seen[len(seen)-1], tc.want)
		}
	}
}

func TestAppStoreServerErrors(t *testing.T) {
	t.Parallel()
	var seenJWT string
	executor := newAppStoreServerTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		seenJWT = strings.TrimPrefix(r.Header.Get("authorization"), "Bearer ")
		w.WriteHeader(http.StatusUnauthorized)
		_, _ = w.Write([]byte(`{"errorCode":4040001,"errorMessage":"` + seenJWT + `"}`))
	})
	ctx := context.Background()
	_, err := executor.Execute(ctx, contract.ExecuteRequest{ActionID: "app_store_server.get_transaction_info", Credentials: appStoreServerCredentials, Input: map[string]any{"transactionId": "t1"}})
	providertest.RequireRuntimeStatus(t, err, "provider_error", http.StatusBadGateway)
	if seenJWT == "" || strings.Contains(err.Error(), seenJWT) || !strings.Contains(err.Error(), "[REDACTED]") {
		t.Fatalf("secret leaked: %v", err)
	}
	for _, tc := range []struct {
		credentials string
		action      string
		input       map[string]any
		code        string
	}{
		{"", "app_store_server.get_transaction_info", map[string]any{"transactionId": "t1"}, contract.ErrCredentialInvalid.Code},
		{`{"issuerId":"I","keyId":"K","bundleId":"b","environment":"invalid","privateKey":"bad"}`, "app_store_server.get_transaction_info", map[string]any{"transactionId": "t1"}, contract.ErrCredentialInvalid.Code},
		{appStoreServerCredentials, "app_store_server.get_transaction_info", map[string]any{}, contract.ErrInvalidInput.Code},
		{appStoreServerCredentials, "app_store_server.unknown", nil, contract.ErrActionNotFound.Code},
	} {
		_, err := executor.Execute(ctx, contract.ExecuteRequest{ActionID: tc.action, Credentials: tc.credentials, Input: tc.input})
		providertest.AssertRuntimeCode(t, err, tc.code)
	}
}
