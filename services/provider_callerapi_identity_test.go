package services

import (
	"context"
	"errors"
	"net/http"
	"testing"
)

// An accepted key resolves the CallerAPI account (id first, then email), a
// rejected one is ErrCredentialInvalid, and an upstream failure stays a
// provider error.
func TestCallerapiQueryIdentityClassifiesCredential(t *testing.T) {
	t.Parallel()

	for _, tc := range []struct {
		name     string
		status   int
		body     string
		wantID   string
		wantCode string
	}{
		{"accepted id", http.StatusOK, `{"status":"success","id":42,"email":"person@example.com"}`, "42", ""},
		{"accepted email fallback", http.StatusOK, `{"status":"success","email":"person@example.com"}`, "person@example.com", ""},
		{"accepted large id", http.StatusOK, `{"status":"success","id":9007199254740993}`, "9007199254740993", ""},
		{"rejected", http.StatusUnauthorized, `{"error":"bad key"}`, "", ErrCredentialInvalid.Code},
		{"forbidden", http.StatusForbidden, `{"error":"blocked"}`, "", ErrCredentialInvalid.Code},
		{"transient", http.StatusInternalServerError, `{"error":"boom"}`, "", "provider_error"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()

			executor := newCallerapiTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
				if r.Method != http.MethodGet || r.URL.Path != "/api/me" {
					t.Errorf("request = %s %s, want GET /api/me", r.Method, r.URL.Path)
				}
				if got := r.Header.Get("x-auth"); got != "test-key" {
					t.Errorf("x-auth = %q, want test-key", got)
				}
				w.WriteHeader(tc.status)
				_, _ = w.Write([]byte(tc.body))
			})

			identity, err := executor.QueryIdentity(context.Background(), callerapiTestCredentials)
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
