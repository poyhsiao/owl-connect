package services

import (
	"context"
	"errors"
	"net/http"
	"testing"
)

// An accepted key resolves the LeadIQ account, a rejected one is
// ErrCredentialInvalid (HTTP or GraphQL status), and an upstream failure stays
// a provider error.
func TestLeadiqQueryIdentityClassifiesCredential(t *testing.T) {
	t.Parallel()

	for _, tc := range []struct {
		name     string
		status   int
		body     string
		wantID   string
		wantCode string
	}{
		{"accepted id", http.StatusOK, `{"data":{"account":{"id":"acc-1","plans":[]}}}`, "acc-1", ""},
		{"accepted without identity", http.StatusOK, `{"data":{"account":{"plans":[{"name":"Growth"}]}}}`, "", ""},
		{"rejected", http.StatusUnauthorized, `{"errors":[{"message":"bad key"}]}`, "", ErrCredentialInvalid.Code},
		{"forbidden", http.StatusForbidden, `{"errors":[{"message":"blocked"}]}`, "", ErrCredentialInvalid.Code},
		{"graphql rejected", http.StatusOK, `{"errors":[{"message":"bad key","extensions":{"response":{"status":401}}}]}`, "", ErrCredentialInvalid.Code},
		{"transient", http.StatusInternalServerError, `{"errors":[{"message":"boom"}]}`, "", "provider_error"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()

			executor := newLeadiqTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
				if r.Method != http.MethodPost || r.URL.Path != "/graphql" {
					t.Errorf("request = %s %s, want POST /graphql", r.Method, r.URL.Path)
				}
				w.WriteHeader(tc.status)
				_, _ = w.Write([]byte(tc.body))
			})

			identity, err := executor.QueryIdentity(context.Background(), leadiqTestCredentials)
			if tc.wantCode == "" {
				if err != nil || identity != tc.wantID {
					t.Fatalf("identity = %q, err = %v; want %q", identity, err, tc.wantID)
				}

				return
			}
			var runtimeError *RuntimeError
			if !errors.As(err, &runtimeError) || runtimeError.Code != tc.wantCode {
				t.Fatalf("err = %v, want code %s", err, tc.wantCode)
			}
		})
	}
}
