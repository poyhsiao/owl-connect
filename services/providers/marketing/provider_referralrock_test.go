package marketing

import (
	"context"
	"encoding/base64"
	"net/http"
	"strings"
	"testing"

	"app/services/contract"
	"app/services/providers/providertest"
)

const referralrockTestCredentials = `{"apiKey":"rr-public","privateKey":"rr-secret"}`

func newReferralrockTestExecutor(t *testing.T, handler http.HandlerFunc) *referralrockExecutor {
	t.Helper()
	server := providertest.NewProviderTestServer(t, handler)
	executor := NewReferralrockExecutor()
	executor.client, executor.baseURL = server.Client(), server.URL
	return executor
}

func TestReferralrockActions(t *testing.T) {
	t.Parallel()

	cases := []struct {
		action string
		input  map[string]any
		path   string
	}{
		{"referralrock.list_programs", map[string]any{"offset": 0, "count": 10}, "/api/programs"},
		{"referralrock.list_members", map[string]any{"programId": "p1", "showDisabled": true}, "/api/members"},
		{"referralrock.list_referrals", map[string]any{"status": "pending"}, "/api/referrals"},
		{"referralrock.get_member_stats", map[string]any{"query": "m1"}, "/api/memberstats/getsingle"},
	}

	for _, tc := range cases {
		executor := newReferralrockTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
			if r.URL.Path != tc.path {
				t.Errorf("%s: path = %q, want %q", tc.action, r.URL.Path, tc.path)
			}
			if r.Header.Get("Authorization") != "Basic "+base64.StdEncoding.EncodeToString([]byte("rr-public:rr-secret")) {
				t.Errorf("%s: missing basic auth", tc.action)
			}
			w.Header().Set("content-type", "application/json")
			_, _ = w.Write([]byte(`{"data":[]}`))
		})
		out, err := executor.Execute(context.Background(), contract.ExecuteRequest{
			ActionID: tc.action, Credentials: referralrockTestCredentials, Input: tc.input,
		})
		if err != nil {
			t.Fatalf("%s: %v", tc.action, err)
		}
		if _, ok := out.(map[string]any)["data"]; !ok {
			t.Fatalf("%s: unexpected output %#v", tc.action, out)
		}
	}
}

func TestReferralrockValidationAndErrors(t *testing.T) {
	t.Parallel()

	executor := newReferralrockTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusUnauthorized)
		_, _ = w.Write([]byte(`{"message":"invalid rr-secret"}`))
	})

	_, err := executor.Execute(context.Background(), contract.ExecuteRequest{ActionID: "referralrock.list_programs", Credentials: `{}`})
	providertest.AssertRuntimeCode(t, err, contract.ErrCredentialInvalid.Code)

	_, err = executor.Execute(context.Background(), contract.ExecuteRequest{ActionID: "referralrock.list_programs", Credentials: referralrockTestCredentials})
	if err == nil || strings.Contains(err.Error(), "rr-secret") || !strings.Contains(err.Error(), "[REDACTED]") {
		t.Fatalf("expected redacted upstream error, got %v", err)
	}
	providertest.RequireRuntimeStatus(t, err, "provider_error", http.StatusBadGateway)

	_, err = executor.Execute(context.Background(), contract.ExecuteRequest{ActionID: "referralrock.unknown", Credentials: referralrockTestCredentials})
	providertest.AssertRuntimeCode(t, err, contract.ErrActionNotFound.Code)
}
