package marketing

import (
	"context"
	"net/http"
	"strings"
	"testing"

	"app/services/contract"
	"app/services/providers/providertest"
)

const ringbaTestCredentials = `{"apiKey":"ringba-secret","accountId":"ACC1"}`

func newRingbaTestExecutor(t *testing.T, handler http.HandlerFunc) *ringbaExecutor {
	t.Helper()

	server := providertest.NewProviderTestServer(t, handler)
	executor := NewRingbaExecutor()
	executor.client, executor.baseURL = server.Client(), server.URL
	return executor
}

func TestRingbaActions(t *testing.T) {
	t.Parallel()

	cases := []struct {
		action   string
		input    map[string]any
		wantPath string
	}{
		{action: "ringba.get_account", wantPath: "/ringbaaccounts"},
		{action: "ringba.list_campaigns", wantPath: "/ACC1/campaigns"},
		{action: "ringba.get_campaign", input: map[string]any{"campaignId": "CA123"}, wantPath: "/ACC1/campaigns/CA123"},
		{action: "ringba.list_publishers", wantPath: "/ACC1/Publishers"},
		{action: "ringba.get_publisher", input: map[string]any{"publisherId": "PUB1"}, wantPath: "/ACC1/Publishers/PUB1"},
		{action: "ringba.list_numbers", wantPath: "/ACC1/numbers"},
		{action: "ringba.get_number", input: map[string]any{"numberId": "NUM1"}, wantPath: "/ACC1/numbers/NUM1"},
	}

	for _, tc := range cases {
		t.Run(tc.action, func(t *testing.T) {
			t.Parallel()
			executor := newRingbaTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
				if r.Method != http.MethodGet || r.URL.Path != tc.wantPath {
					t.Errorf("request = %s %s, want GET %s", r.Method, r.URL.Path, tc.wantPath)
				}
				if got := r.Header.Get("Authorization"); got != "Token ringba-secret" {
					t.Errorf("authorization = %q", got)
				}
				_, _ = w.Write([]byte(`{"account":[]}`))
			})
			out, err := executor.Execute(context.Background(), contract.ExecuteRequest{
				ActionID: tc.action, Credentials: ringbaTestCredentials, Input: tc.input,
			})
			if err != nil {
				t.Fatalf("Execute: %v", err)
			}
			if _, ok := out.(map[string]any); !ok {
				t.Fatalf("output = %T, want object", out)
			}
		})
	}
}

func TestRingbaValidationAndErrors(t *testing.T) {
	t.Parallel()

	executor := newRingbaTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusUnauthorized)
		_, _ = w.Write([]byte(`{"message":"ringba-secret rejected"}`))
	})

	_, err := executor.Execute(context.Background(), contract.ExecuteRequest{ActionID: "ringba.get_account", Credentials: "bad"})
	providertest.AssertRuntimeCode(t, err, contract.ErrCredentialInvalid.Code)

	_, err = executor.Execute(context.Background(), contract.ExecuteRequest{ActionID: "ringba.get_campaign", Credentials: ringbaTestCredentials, Input: map[string]any{"campaignId": "bad"}})
	providertest.AssertRuntimeCode(t, err, contract.ErrInvalidInput.Code)

	_, err = executor.Execute(context.Background(), contract.ExecuteRequest{ActionID: "ringba.list_campaigns", Credentials: `{"apiKey":"ringba-secret"}`})
	providertest.AssertRuntimeCode(t, err, contract.ErrInvalidInput.Code)

	_, err = executor.Execute(context.Background(), contract.ExecuteRequest{ActionID: "ringba.get_account", Credentials: ringbaTestCredentials})
	providertest.AssertRuntimeCode(t, err, contract.ErrInvalidInput.Code)
	if !strings.Contains(err.Error(), "[REDACTED]") || strings.Contains(err.Error(), "ringba-secret") {
		t.Fatalf("secret leaked: %v", err)
	}

	_, err = executor.Execute(context.Background(), contract.ExecuteRequest{ActionID: "ringba.unknown", Credentials: ringbaTestCredentials})
	providertest.AssertRuntimeCode(t, err, contract.ErrActionNotFound.Code)
}
