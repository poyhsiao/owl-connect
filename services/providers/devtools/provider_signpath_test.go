package devtools

import (
	"context"
	"io"
	"net/http"
	"strings"
	"testing"

	"app/services/contract"
	"app/services/providers/providertest"
)

const (
	signpathTestCredentials = `{"apiKey":"signpath-secret","organizationId":"094f5736-6b8c-4ca7-9514-0933c8b928e2"}`
	signpathTestUUID        = "11111111-2222-4333-8444-555555555555"
)

func newSignpathTestExecutor(t *testing.T, handler http.HandlerFunc) *signpathExecutor {
	t.Helper()
	server := providertest.NewProviderTestServer(t, handler)
	executor := NewSignpathExecutor()
	executor.client, executor.baseURL = server.Client(), server.URL
	return executor
}

func TestSignpathActions(t *testing.T) {
	t.Parallel()
	var gotPath, gotAuth, gotQuery, gotBody, gotContentType string
	executor := newSignpathTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		gotPath, gotAuth, gotQuery, gotContentType = r.URL.Path, r.Header.Get("Authorization"), r.URL.RawQuery, r.Header.Get("Content-Type")
		raw, _ := io.ReadAll(r.Body)
		gotBody = string(raw)
		switch {
		case strings.Contains(r.URL.Path, "MySigningPolicies"):
			_, _ = w.Write([]byte(`{"signingPolicies":[{"signingPolicyId":"` + signpathTestUUID + `","signingPolicySlug":"policy-1","projectSlug":"proj","keyType":"RSA"}]}`))
		case r.Method == http.MethodPost:
			_, _ = w.Write([]byte(`{"SigningRequestId":"` + signpathTestUUID + `","WebLink":"https://app.signpath.io/link","Signature":"sig","SignatureAlgorithm":"RsaPss","Base64EncodedHash":"abc"}`))
		default:
			_, _ = w.Write([]byte(`{"status":"Completed","isFinalStatus":true,"workflowStatus":"Done"}`))
		}
	})

	out, err := executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID: "signpath.list_signing_policies", Input: map[string]any{"projectSlug": "proj"},
		Credentials: signpathTestCredentials,
	})
	if err != nil {
		t.Fatalf("list_signing_policies: %v", err)
	}
	if gotPath != "/094f5736-6b8c-4ca7-9514-0933c8b928e2/Cryptoki/MySigningPolicies" || gotAuth != "Bearer signpath-secret" || !strings.Contains(gotQuery, "projectSlug=proj") {
		t.Fatalf("path=%s auth=%s query=%s", gotPath, gotAuth, gotQuery)
	}
	if len(out.(map[string]any)["signingPolicies"].([]any)) != 1 {
		t.Fatalf("out=%#v", out)
	}

	out, err = executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID: "signpath.get_signing_request", Input: map[string]any{"signingRequestId": signpathTestUUID},
		Credentials: signpathTestCredentials,
	})
	if err != nil {
		t.Fatalf("get_signing_request: %v", err)
	}
	if out.(map[string]any)["signingRequest"].(map[string]any)["status"] != "Completed" {
		t.Fatalf("out=%#v", out)
	}

	out, err = executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID: "signpath.fast_sign_hash",
		Input: map[string]any{
			"projectSlug": "proj", "signingPolicySlug": "policy-1", "signatureAlgorithm": "RsaPss",
			"rsaHashAlgorithm": "SHA256", "base64EncodedHash": "abc",
		},
		Credentials: signpathTestCredentials,
	})
	if err != nil {
		t.Fatalf("fast_sign_hash: %v", err)
	}
	if !strings.Contains(gotContentType, "multipart/form-data") || !strings.Contains(gotBody, `name="IsFastSigningRequest"`) || !strings.Contains(gotBody, "payload.json") {
		t.Fatalf("content-type=%s body=%s", gotContentType, gotBody)
	}
	if out.(map[string]any)["signingRequestId"] != signpathTestUUID {
		t.Fatalf("out=%#v", out)
	}
}

func TestSignpathValidationAndErrors(t *testing.T) {
	t.Parallel()
	executor := newSignpathTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusUnauthorized)
		_, _ = w.Write([]byte(`{"detail":"bad token signpath-secret"}`))
	})

	_, err := executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID: "signpath.get_signing_request", Input: map[string]any{"signingRequestId": "not-a-uuid"},
		Credentials: signpathTestCredentials,
	})
	providertest.AssertRuntimeCode(t, err, "invalid_input")
	_, err = executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID: "signpath.fast_sign_hash",
		Input: map[string]any{
			"projectSlug": "proj", "signingPolicySlug": "p", "signatureAlgorithm": "RsaPss", "base64EncodedHash": "abc",
		},
		Credentials: signpathTestCredentials,
	})
	providertest.AssertRuntimeCode(t, err, "invalid_input")
	_, err = executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID: "signpath.list_signing_policies", Credentials: signpathTestCredentials,
	})
	providertest.RequireRuntimeStatus(t, err, "provider_error", http.StatusBadGateway)
	if strings.Contains(err.Error(), "signpath-secret") || !strings.Contains(err.Error(), "[REDACTED]") {
		t.Fatalf("secret leaked: %v", err)
	}
	for _, credentials := range []string{"", "not-json", `{"apiKey":"k"}`, `{"apiKey":"k","organizationId":" "}`} {
		_, err = executor.Execute(context.Background(), contract.ExecuteRequest{
			ActionID: "signpath.list_signing_policies", Credentials: credentials,
		})
		providertest.AssertRuntimeCode(t, err, "connection_credential_invalid")
	}
	_, err = executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID: "signpath.unknown", Credentials: signpathTestCredentials,
	})
	providertest.AssertRuntimeCode(t, err, "action_not_found")
}
