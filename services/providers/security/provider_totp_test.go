package security

import (
	"context"
	"strings"
	"testing"
	"time"

	"app/services/contract"
	"app/services/providers/providertest"
)

func TestTotpGenerateCode(t *testing.T) {
	t.Parallel()

	// RFC 6238 SHA-1 test vector: ASCII "12345678901234567890" encoded in Base32.
	credential := `{"website":"https://example.com","username":"user@example.com","secret":"GEZDGNBVGY3TQOJQGEZDGNBVGY3TQOJQ"}`
	executor := &totpExecutor{now: func() time.Time { return time.Unix(59, 0).UTC() }}
	out, err := executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID:    "totp.generate_code",
		Credentials: credential,
	})
	if err != nil {
		t.Fatalf("Execute: %v", err)
	}
	result, ok := out.(map[string]any)
	if !ok {
		t.Fatalf("out = %#v", out)
	}
	// RFC 6238 T=59 for SHA-1 is 94287082; six digits are the last six.
	if result["code"] != "287082" {
		t.Fatalf("code = %v, want 287082", result["code"])
	}
	if result["website"] != "https://example.com" || result["username"] != "user@example.com" {
		t.Fatalf("identity = %v", result)
	}
	if result["expiresAt"] != "1970-01-01T00:01:00.000Z" || result["remainingSeconds"] != uint64(1) {
		t.Fatalf("window = %v", result)
	}
}

func TestTotpCredentialValidation(t *testing.T) {
	t.Parallel()

	executor := NewTotpExecutor()
	cases := []struct {
		name        string
		credentials string
	}{
		{"missing", ""},
		{"bad json", `not-json`},
		{"missing fields", `{"website":"https://example.com"}`},
		{"bad website", `{"website":"ftp://example.com","username":"u","secret":"JBSWY3DPEHPK3PXP"}`},
		{"bad secret", `{"website":"https://example.com","username":"u","secret":"not-base32!!"}`},
	}
	for _, tc := range cases {
		_, err := executor.Execute(context.Background(), contract.ExecuteRequest{
			ActionID:    "totp.generate_code",
			Credentials: tc.credentials,
		})
		providertest.RequireRuntimeStatus(t, err, "connection_credential_invalid", 422)
		if strings.Contains(err.Error(), "not-base32!!") {
			t.Fatalf("secret leaked in credential error: %v", err)
		}
	}
	_, err := executor.Execute(context.Background(), contract.ExecuteRequest{ActionID: "totp.unknown"})
	providertest.AssertRuntimeCode(t, err, "action_not_found")
}
