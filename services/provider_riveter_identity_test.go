package services

import (
	"context"
	"errors"
	"net/http"
	"testing"
)

// An accepted key resolves the Riveter account uuid, a rejected one is
// ErrCredentialInvalid, and an upstream failure stays a provider error.
func TestRiveterQueryIdentityClassifiesCredential(t *testing.T) {
	t.Parallel()

	for _, tc := range []struct {
		name     string
		status   int
		body     string
		wantID   string
		wantCode string
	}{
		{"accepted uuid", http.StatusOK, `{"account":{"uuid":"acct-1"}}`, "acct-1", ""},
		{"accepted email fallback", http.StatusOK, `{"account":{"email":"person@example.com"}}`, "person@example.com", ""},
		{"rejected", http.StatusUnauthorized, `{"message":"bad key"}`, "", ErrCredentialInvalid.Code},
		{"forbidden", http.StatusForbidden, `{"message":"blocked"}`, "", ErrCredentialInvalid.Code},
		{"transient", http.StatusInternalServerError, `{"message":"boom"}`, "", "provider_error"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()

			server := newProviderTestServer(t, func(w http.ResponseWriter, r *http.Request) {
				if r.Method != http.MethodGet || r.URL.Path != "/v1/account" {
					t.Errorf("request = %s %s, want GET /v1/account", r.Method, r.URL.Path)
				}
				w.WriteHeader(tc.status)
				_, _ = w.Write([]byte(tc.body))
			})
			executor := newRiveterExecutor()
			executor.client, executor.baseURL = server.Client(), server.URL+"/v1"

			identity, err := executor.QueryIdentity(context.Background(), `{"apiKey":"secret"}`)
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
