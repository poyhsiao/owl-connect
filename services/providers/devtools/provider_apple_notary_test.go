package devtools

import (
	"context"
	"net/http"
	"strings"
	"testing"

	"app/services/contract"
	"app/services/providers/providertest"
)

const appleNotaryCredentials = `{"keyId":"KEY123","issuerId":"ISSUER123","privateKey":"` + providertest.AppleTestPrivateKey + `"}`

func newAppleNotaryTestExecutor(t *testing.T, handler http.HandlerFunc) *appleNotaryExecutor {
	t.Helper()
	server := providertest.NewProviderTestServer(t, handler)
	executor := NewAppleNotaryExecutor()
	executor.client, executor.origin = server.Client(), server.URL
	return executor
}

func TestAppleNotaryActions(t *testing.T) {
	t.Parallel()
	executor := newAppleNotaryTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		if !strings.HasPrefix(r.Header.Get("authorization"), "Bearer ") {
			t.Errorf("authorization = %q", r.Header.Get("authorization"))
		}
		switch {
		case r.Method == http.MethodPost && r.URL.Path == "/notary/v2/submissions":
			_, _ = w.Write([]byte(`{"data":{"id":"sub-1","type":"notarySubmissions","attributes":{"bucket":"uploads","object":"sub-1.zip","awsAccessKeyId":"AKIA","awsSecretAccessKey":"secret","awsSessionToken":"token"}}}`))
		case r.Method == http.MethodGet && r.URL.Path == "/notary/v2/submissions":
			_, _ = w.Write([]byte(`{"data":[{"id":"sub-1","attributes":{"name":"app.zip","status":"Accepted","createdDate":"2026-01-01"}}]}`))
		case r.Method == http.MethodGet && strings.HasSuffix(r.URL.Path, "/logs"):
			_, _ = w.Write([]byte(`{"data":{"id":"log-1","attributes":{"developerLogUrl":"https://example.test/log"}}}`))
		case r.Method == http.MethodGet:
			_, _ = w.Write([]byte(`{"data":{"id":"sub-1","attributes":{"name":"app.zip","status":"In Progress","createdDate":"2026-01-01"}}}`))
		default:
			w.WriteHeader(http.StatusNotFound)
		}
	})
	ctx := context.Background()
	if out, err := executor.Execute(ctx, contract.ExecuteRequest{ActionID: "apple_notary.submit_software", Credentials: appleNotaryCredentials, Input: map[string]any{"submissionName": "app.zip", "sha256": "abc123"}}); err != nil {
		t.Fatalf("submit_software: %v", err)
	} else if out.(map[string]any)["upload"].(map[string]any)["bucket"] != "uploads" {
		t.Fatalf("submit_software = %#v", out)
	}
	if out, err := executor.Execute(ctx, contract.ExecuteRequest{ActionID: "apple_notary.list_submissions", Credentials: appleNotaryCredentials}); err != nil || len(out.(map[string]any)["submissions"].([]any)) != 1 {
		t.Fatalf("list_submissions = %#v, %v", out, err)
	}
	if out, err := executor.Execute(ctx, contract.ExecuteRequest{ActionID: "apple_notary.get_submission_status", Credentials: appleNotaryCredentials, Input: map[string]any{"submissionId": "sub-1"}}); err != nil || out.(map[string]any)["submission"].(map[string]any)["status"] != "In Progress" {
		t.Fatalf("get_submission_status = %#v, %v", out, err)
	}
	if out, err := executor.Execute(ctx, contract.ExecuteRequest{ActionID: "apple_notary.get_submission_log", Credentials: appleNotaryCredentials, Input: map[string]any{"submissionId": "sub-1"}}); err != nil || out.(map[string]any)["developerLogUrl"] != "https://example.test/log" {
		t.Fatalf("get_submission_log = %#v, %v", out, err)
	}
}

func TestAppleNotaryErrors(t *testing.T) {
	t.Parallel()
	var seenJWT string
	executor := newAppleNotaryTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		seenJWT = strings.TrimPrefix(r.Header.Get("authorization"), "Bearer ")
		w.WriteHeader(http.StatusUnauthorized)
		_, _ = w.Write([]byte(`{"error":{"name":"` + seenJWT + `","description":"rejected"}}`))
	})
	ctx := context.Background()
	_, err := executor.Execute(ctx, contract.ExecuteRequest{ActionID: "apple_notary.list_submissions", Credentials: appleNotaryCredentials})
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
		{"", "apple_notary.list_submissions", nil, contract.ErrCredentialInvalid.Code},
		{`{"keyId":"K","privateKey":"bad"}`, "apple_notary.list_submissions", nil, contract.ErrCredentialInvalid.Code},
		{appleNotaryCredentials, "apple_notary.submit_software", map[string]any{"submissionName": "x"}, contract.ErrInvalidInput.Code},
		{appleNotaryCredentials, "apple_notary.get_submission_log", map[string]any{}, contract.ErrInvalidInput.Code},
		{appleNotaryCredentials, "apple_notary.unknown", nil, contract.ErrActionNotFound.Code},
	} {
		_, err := executor.Execute(ctx, contract.ExecuteRequest{ActionID: tc.action, Credentials: tc.credentials, Input: tc.input})
		providertest.AssertRuntimeCode(t, err, tc.code)
	}
}
