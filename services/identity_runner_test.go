package services

import (
	"context"
	"encoding/base64"
	"io"
	"net/http"
	"testing"
)

// identitySuite is one provider spec exercised by the shared identity runner
// table. A provider migration adds an entry instead of copying the cases.
type identitySuite struct {
	name         string
	spec         identitySpec
	credential   string
	acceptedBody string
	wantIdentity string
	checkRequest func(t *testing.T, r *http.Request)
	// extraCases covers provider-specific responses beyond the shared contract.
	extraCases []identityCase
}

// identityCase is one response case run against a provider's identity spec.
type identityCase struct {
	name         string
	status       int
	body         string
	wantCode     string
	wantStatus   int
	wantIdentity string
}

func TestIdentityRunner(t *testing.T) {
	t.Parallel()

	for _, suite := range []identitySuite{
		{
			name:         "callerapi",
			spec:         callerapiIdentitySpec,
			credential:   callerapiTestCredentials,
			acceptedBody: `{"status":"success","id":42,"email":"person@example.com"}`,
			wantIdentity: "42",
			extraCases: []identityCase{
				{
					name:       "payload unauthorized",
					status:     http.StatusOK,
					body:       `{"status":"unauthorized","message":"nope"}`,
					wantCode:   ErrCredentialInvalid.Code,
					wantStatus: http.StatusUnprocessableEntity,
				},
				{
					name:       "payload error",
					status:     http.StatusOK,
					body:       `{"status":"error"}`,
					wantCode:   "provider_error",
					wantStatus: http.StatusBadGateway,
				},
			},
			checkRequest: func(t *testing.T, r *http.Request) {
				t.Helper()

				if got := r.Header.Get("x-auth"); got != "test-key" {
					t.Errorf("x-auth = %q, want test-key", got)
				}
			},
		},
		{
			name:         "chartmogul",
			spec:         chartMogulIdentitySpec,
			credential:   chartMogulTestCredentials,
			acceptedBody: `{"chartmogul_account_uuid":"acc-1","name":"Acme"}`,
			wantIdentity: "acc-1",
			checkRequest: func(t *testing.T, r *http.Request) {
				t.Helper()

				want := "Basic " + base64.StdEncoding.EncodeToString([]byte("secret:"))
				if got := r.Header.Get("Authorization"); got != want {
					t.Errorf("Authorization = %q, want %q", got, want)
				}
			},
		},
		{
			name:         "ntfy",
			spec:         ntfyIdentitySpec,
			credential:   `{"apiKey":"secret"}`,
			acceptedBody: `{"username":"alice"}`,
			wantIdentity: "alice",
			checkRequest: func(t *testing.T, r *http.Request) {
				t.Helper()

				if got := r.Header.Get("Authorization"); got != "Bearer secret" {
					t.Errorf("Authorization = %q, want Bearer secret", got)
				}
			},
		},
		{
			name:         "streak",
			spec:         streakIdentitySpec,
			credential:   `{"apiKey":"secret"}`,
			acceptedBody: `{"userKey":"user_1","email":"person@example.com"}`,
			wantIdentity: "user_1",
			checkRequest: func(t *testing.T, r *http.Request) {
				t.Helper()

				want := "Basic " + base64.StdEncoding.EncodeToString([]byte("secret:"))
				if got := r.Header.Get("Authorization"); got != want {
					t.Errorf("Authorization = %q, want %q", got, want)
				}
			},
		},
	} {
		suite := suite
		t.Run(suite.name, func(t *testing.T) {
			t.Parallel()

			runIdentitySuite(t, suite)
		})
	}
}

// runIdentitySuite covers the runner contract every provider spec shares:
// success, rejected credentials, upstream failures, malformed bodies and a
// payload without an identity.
func runIdentitySuite(t *testing.T, suite identitySuite) {
	t.Helper()

	cases := []identityCase{
		{"accepted", http.StatusOK, suite.acceptedBody, "", 0, suite.wantIdentity},
		{"unauthorized", http.StatusUnauthorized, `{"message":"bad key"}`, "connection_credential_invalid", http.StatusUnprocessableEntity, ""},
		{"forbidden", http.StatusForbidden, `{"message":"blocked"}`, "connection_credential_invalid", http.StatusUnprocessableEntity, ""},
		{"server error", http.StatusInternalServerError, `{"message":"boom"}`, "provider_error", http.StatusBadGateway, ""},
		{"non JSON", http.StatusOK, `not json`, "provider_error", http.StatusBadGateway, ""},
		{"missing identity", http.StatusOK, `{"unrelated":"value"}`, "provider_error", http.StatusBadGateway, ""},
	}
	cases = append(cases, suite.extraCases...)
	for _, test := range cases {
		test := test
		t.Run(test.name, func(t *testing.T) {
			t.Parallel()

			server := newProviderTestServer(t, func(w http.ResponseWriter, r *http.Request) {
				if r.Method != http.MethodGet || r.URL.Path != suite.spec.Path {
					t.Errorf("request = %s %s, want GET %s", r.Method, r.URL.Path, suite.spec.Path)
				}
				if suite.checkRequest != nil {
					suite.checkRequest(t, r)
				}
				w.WriteHeader(test.status)
				_, _ = io.WriteString(w, test.body)
			})

			runner := identityRunner{client: server.Client(), baseURL: server.URL, spec: suite.spec}
			identity, err := runner.QueryIdentity(context.Background(), suite.credential)
			if test.wantCode == "" {
				if err != nil || identity != test.wantIdentity {
					t.Fatalf("identity = %q, err = %v; want %q", identity, err, test.wantIdentity)
				}

				return
			}
			requireRuntimeStatus(t, err, test.wantCode, test.wantStatus)
		})
	}
}
