package services

import (
	"context"
	"encoding/base64"
	"errors"
	"net/http"
	"testing"
)

// An accepted key resolves the ChartMogul account (uuid first, then email), a
// rejected one is ErrCredentialInvalid, and an upstream failure stays a
// provider error.
func TestChartMogulQueryIdentityClassifiesCredential(t *testing.T) {
	t.Parallel()

	for _, tc := range []struct {
		name     string
		status   int
		body     string
		wantID   string
		wantCode string
	}{
		{"accepted uuid", http.StatusOK, `{"chartmogul_account_uuid":"acc-1","name":"Acme"}`, "acc-1", ""},
		{"accepted email fallback", http.StatusOK, `{"email":"person@example.com"}`, "person@example.com", ""},
		{"rejected", http.StatusUnauthorized, `{"error":"bad key"}`, "", ErrCredentialInvalid.Code},
		{"forbidden", http.StatusForbidden, `{"error":"blocked"}`, "", ErrCredentialInvalid.Code},
		{"transient", http.StatusInternalServerError, `{"error":"boom"}`, "", "provider_error"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()

			server := newProviderTestServer(t, func(w http.ResponseWriter, r *http.Request) {
				if r.Method != http.MethodGet || r.URL.Path != "/v1/account" {
					t.Errorf("request = %s %s, want GET /v1/account", r.Method, r.URL.Path)
				}
				want := "Basic " + base64.StdEncoding.EncodeToString([]byte("secret:"))
				if got := r.Header.Get("Authorization"); got != want {
					t.Errorf("Authorization = %q, want %q", got, want)
				}
				w.WriteHeader(tc.status)
				_, _ = w.Write([]byte(tc.body))
			})
			executor := newChartMogulExecutor()
			executor.client, executor.baseURL = server.Client(), server.URL

			identity, err := executor.QueryIdentity(context.Background(), chartMogulTestCredentials)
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
