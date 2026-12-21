package services

import (
	"context"
	"encoding/base64"
	"errors"
	"net/http"
	"testing"
)

// An accepted key resolves the Streak user (userKey first, then email), a
// rejected one is ErrCredentialInvalid, and an upstream failure stays a
// provider error.
func TestStreakQueryIdentityClassifiesCredential(t *testing.T) {
	t.Parallel()

	for _, tc := range []struct {
		name     string
		status   int
		body     string
		wantID   string
		wantCode string
	}{
		{"accepted userKey", http.StatusOK, `{"userKey":"user_1","email":"person@example.com"}`, "user_1", ""},
		{"accepted email fallback", http.StatusOK, `{"email":"person@example.com"}`, "person@example.com", ""},
		{"rejected", http.StatusUnauthorized, `{"error":"bad key"}`, "", ErrCredentialInvalid.Code},
		{"forbidden", http.StatusForbidden, `{"error":"blocked"}`, "", ErrCredentialInvalid.Code},
		{"transient", http.StatusInternalServerError, `{"error":"boom"}`, "", "provider_error"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()

			executor := newStreakTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
				if r.Method != http.MethodGet || r.URL.Path != "/users/me" {
					t.Errorf("request = %s %s, want GET /users/me", r.Method, r.URL.Path)
				}
				want := "Basic " + base64.StdEncoding.EncodeToString([]byte("secret:"))
				if got := r.Header.Get("Authorization"); got != want {
					t.Errorf("Authorization = %q, want %q", got, want)
				}
				w.WriteHeader(tc.status)
				_, _ = w.Write([]byte(tc.body))
			})

			identity, err := executor.QueryIdentity(context.Background(), streakTestCredentials)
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
