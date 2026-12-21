package services

import (
	"context"
	"errors"
	"net/http"
	"testing"
)

// An accepted token resolves the ntfy username, a rejected one is
// ErrCredentialInvalid, and an upstream failure stays a provider error.
func TestNtfyQueryIdentityClassifiesCredential(t *testing.T) {
	t.Parallel()

	for _, tc := range []struct {
		name     string
		status   int
		body     string
		wantID   string
		wantCode string
	}{
		{"accepted", http.StatusOK, `{"username":"alice"}`, "alice", ""},
		{"rejected", http.StatusUnauthorized, `{"error":"bad token"}`, "", ErrCredentialInvalid.Code},
		{"forbidden", http.StatusForbidden, `{"error":"blocked"}`, "", ErrCredentialInvalid.Code},
		{"transient", http.StatusInternalServerError, `{"error":"boom"}`, "", "provider_error"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()

			server := newProviderTestServer(t, func(w http.ResponseWriter, r *http.Request) {
				if r.Method != http.MethodGet || r.URL.Path != "/v1/account" {
					t.Errorf("request = %s %s, want GET /v1/account", r.Method, r.URL.Path)
				}
				if got := r.Header.Get("Authorization"); got != "Bearer secret" {
					t.Errorf("Authorization = %q, want Bearer secret", got)
				}
				w.WriteHeader(tc.status)
				_, _ = w.Write([]byte(tc.body))
			})
			executor := newNtfyExecutor()
			executor.client, executor.baseURL = server.Client(), server.URL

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
