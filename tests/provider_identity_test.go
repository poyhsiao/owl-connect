package tests

import (
	"context"
	"encoding/base64"
	"io"
	"net/http"
	"strings"
	"testing"

	"app/services/contract"
	"app/services/credentials"
	"app/services/providers"
	"app/services/providers/ai"
	"app/services/providers/comms"
	"app/services/providers/devtools"
	"app/services/providers/finance"
	"app/services/providers/marketing"
	"app/services/providers/productivity"
	"app/services/providers/providertest"
)

// Credentials of the provider suites below. They mirror the values the owning
// subpackage tests use, which an external test package cannot import.
const (
	callerapiTestCredentials  = `{"apiKey":"test-key"}`
	chartMogulTestCredentials = `{"apiKey":"secret"}`
	leadiqTestCredentials     = `{"apiKey":"secret"}`
)

// identitySuite is one provider spec exercised by the shared identity runner
// table. A provider migration adds an entry instead of copying the cases.
type identitySuite struct {
	name         string
	spec         credentials.IdentitySpec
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
			spec:         comms.CallerAPIIdentitySpec,
			credential:   callerapiTestCredentials,
			acceptedBody: `{"status":"success","id":42,"email":"person@example.com"}`,
			wantIdentity: "42",
			extraCases: []identityCase{
				{
					name:       "payload unauthorized",
					status:     http.StatusOK,
					body:       `{"status":"unauthorized","message":"nope"}`,
					wantCode:   contract.ErrCredentialInvalid.Code,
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
			spec:         finance.ChartMogulIdentitySpec,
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
			name:         "leadiq",
			spec:         marketing.LeadIQIdentitySpec,
			credential:   leadiqTestCredentials,
			acceptedBody: `{"data":{"account":{"plans":[{"name":"Growth"}]}}}`,
			checkRequest: func(t *testing.T, r *http.Request) {
				t.Helper()

				if got := r.Header.Get("Authorization"); got != "Basic secret" {
					t.Errorf("Authorization = %q, want Basic secret", got)
				}
				raw, _ := io.ReadAll(r.Body)
				if !strings.Contains(string(raw), `"query"`) || !strings.Contains(string(raw), "account") {
					t.Errorf("body = %s, want the account query", raw)
				}
			},
			extraCases: []identityCase{
				{
					name:       "graphql rejected",
					status:     http.StatusOK,
					body:       `{"errors":[{"message":"bad key","extensions":{"response":{"status":401}}}]}`,
					wantCode:   contract.ErrCredentialInvalid.Code,
					wantStatus: http.StatusUnprocessableEntity,
				},
				{
					name:       "graphql error",
					status:     http.StatusOK,
					body:       `{"errors":[{"message":"boom"}]}`,
					wantCode:   "provider_error",
					wantStatus: http.StatusBadGateway,
				},
			},
		},
		{
			name:         "ntfy",
			spec:         comms.NtfyIdentitySpec,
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
			name:         "npm",
			spec:         devtools.NPMIdentitySpec,
			credential:   `{"apiKey":"npm-token"}`,
			acceptedBody: `{"username":"octocat"}`,
			wantIdentity: "octocat",
			checkRequest: func(t *testing.T, r *http.Request) {
				t.Helper()

				if got := r.Header.Get("authorization"); got != "Bearer npm-token" {
					t.Errorf("authorization = %q, want Bearer npm-token", got)
				}
			},
		},
		{
			name:         "riveter",
			spec:         ai.RiveterIdentitySpec,
			credential:   `{"apiKey":"secret"}`,
			acceptedBody: `{"account":{"uuid":"acct-1"}}`,
			wantIdentity: "acct-1",
			checkRequest: func(t *testing.T, r *http.Request) {
				t.Helper()

				if got := r.Header.Get("Authorization"); got != "Bearer secret" {
					t.Errorf("Authorization = %q, want Bearer secret", got)
				}
			},
			extraCases: []identityCase{
				{"accepted email fallback", http.StatusOK, `{"account":{"email":"person@example.com"}}`, "", 0, "person@example.com"},
			},
		},
		{
			name:         "streak",
			spec:         productivity.StreakIdentitySpec,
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

// An injection the runner cannot place on the request must fail instead of
// sending the call without its credential.
func TestIdentityRunnerRejectsUnsupportedInjection(t *testing.T) {
	t.Parallel()

	for _, test := range []struct {
		name      string
		injection providers.APIKeyInjection
	}{
		{name: "json body", injection: providers.APIKeyJSONBody("key")},
		{name: "form body", injection: providers.APIKeyFormBody("key")},
		{name: "path", injection: providers.APIKeyPath()},
	} {
		test := test
		t.Run(test.name, func(t *testing.T) {
			t.Parallel()

			server := providertest.NewProviderTestServer(t, func(w http.ResponseWriter, r *http.Request) {
				t.Errorf("sent %s %s without its credential", r.Method, r.URL.Path)
			})
			runner := providers.NewIdentityRunner(server.Client(), server.URL, credentials.IdentitySpec{Label: "example", Path: "/identity", Injection: test.injection})

			_, err := runner.QueryIdentity(context.Background(), `{"apiKey":"secret"}`)
			providertest.RequireRuntimeStatus(t, err, contract.ErrProviderRequest.Code, http.StatusBadGateway)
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
	method := suite.spec.Method
	if method == "" {
		method = http.MethodGet
	}
	for _, test := range cases {
		test := test
		if test.name == "missing identity" && suite.spec.AllowMissingIdentity {
			continue
		}
		t.Run(test.name, func(t *testing.T) {
			t.Parallel()

			server := providertest.NewProviderTestServer(t, func(w http.ResponseWriter, r *http.Request) {
				if r.Method != method || r.URL.Path != suite.spec.Path {
					t.Errorf("request = %s %s, want %s %s", r.Method, r.URL.Path, method, suite.spec.Path)
				}
				if suite.checkRequest != nil {
					suite.checkRequest(t, r)
				}
				w.WriteHeader(test.status)
				_, _ = io.WriteString(w, test.body)
			})

			runner := providers.NewIdentityRunner(server.Client(), server.URL, suite.spec)
			identity, err := runner.QueryIdentity(context.Background(), suite.credential)
			if test.wantCode == "" {
				if err != nil || identity != test.wantIdentity {
					t.Fatalf("identity = %q, err = %v; want %q", identity, err, test.wantIdentity)
				}

				return
			}
			providertest.RequireRuntimeStatus(t, err, test.wantCode, test.wantStatus)
		})
	}
}
