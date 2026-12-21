package services

import (
	"context"
	"errors"
	"net/http"
	"testing"
)

// An accepted token resolves the username, a rejected one is
// ErrCredentialInvalid, and an upstream failure stays a provider error.
func TestNpmQueryIdentityClassifiesCredential(t *testing.T) {
	t.Parallel()
	for _, tc := range []struct {
		name         string
		status       int
		body         string
		wantUsername string
		wantCode     string
	}{
		{"accepted", http.StatusOK, `{"username":"octocat"}`, "octocat", ""},
		{"rejected", http.StatusUnauthorized, `{"message":"bad token"}`, "", ErrCredentialInvalid.Code},
		{"transient", http.StatusInternalServerError, `{"message":"boom"}`, "", "provider_error"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			server := newProviderTestServer(t, func(w http.ResponseWriter, r *http.Request) {
				if r.URL.Path != "/-/whoami" {
					t.Errorf("path = %s, want /-/whoami", r.URL.Path)
				}
				if r.Header.Get("authorization") != "Bearer npm-token" {
					t.Errorf("authorization = %q", r.Header.Get("authorization"))
				}
				w.WriteHeader(tc.status)
				_, _ = w.Write([]byte(tc.body))
			})
			executor := newNpmExecutor()
			executor.client, executor.baseURL = server.Client(), server.URL

			username, err := executor.QueryIdentity(context.Background(), `{"apiKey":"npm-token"}`)
			if tc.wantCode == "" {
				if err != nil || username != tc.wantUsername {
					t.Fatalf("username = %q, err = %v; want %q", username, err, tc.wantUsername)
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
