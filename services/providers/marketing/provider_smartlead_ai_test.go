package marketing

import (
	"context"
	"net/http"
	"strings"
	"testing"

	"app/services/contract"
	"app/services/providers/providertest"
)

const smartleadAITestCredentials = `{"apiKey":"smartlead-secret"}`

func newSmartleadAITestExecutor(t *testing.T, handler http.HandlerFunc) *smartleadAIExecutor {
	t.Helper()
	server := providertest.NewProviderTestServer(t, handler)
	executor := NewSmartleadAIExecutor()
	executor.client, executor.baseURL = server.Client(), server.URL
	return executor
}

func TestSmartleadAIActions(t *testing.T) {
	t.Parallel()

	cases := []struct {
		action   string
		input    map[string]any
		wantPath string
		wantKey  string
		response string
	}{
		{action: "smartlead_ai.list_campaigns", input: map[string]any{"client_id": 3}, wantPath: "/campaigns/", wantKey: "campaigns", response: `[{"id":1,"name":"Outreach"}]`},
		{action: "smartlead_ai.get_campaign", input: map[string]any{"campaign_id": 7}, wantPath: "/campaigns/7", wantKey: "campaign", response: `{"data":{"id":7,"name":"Outreach"}}`},
		{action: "smartlead_ai.list_email_accounts", wantPath: "/email-accounts/", wantKey: "email_accounts", response: `[{"id":2,"from_email":"a@example.com"}]`},
		{action: "smartlead_ai.list_campaign_leads", input: map[string]any{"campaign_id": 7, "limit": 5}, wantPath: "/campaigns/7/leads", wantKey: "leads",
			response: `{"total_leads":"2","offset":0,"limit":5,"data":[{"campaign_lead_map_id":1}]}`},
	}

	for _, tc := range cases {
		t.Run(tc.action, func(t *testing.T) {
			t.Parallel()
			executor := newSmartleadAITestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
				if r.URL.Path != tc.wantPath {
					t.Errorf("path = %s, want %s", r.URL.Path, tc.wantPath)
				}
				if got := r.URL.Query().Get("api_key"); got != "smartlead-secret" {
					t.Errorf("api_key = %q", got)
				}
				_, _ = w.Write([]byte(tc.response))
			})
			out, err := executor.Execute(context.Background(), contract.ExecuteRequest{
				ActionID: tc.action, Credentials: smartleadAITestCredentials, Input: tc.input,
			})
			if err != nil {
				t.Fatalf("Execute: %v", err)
			}
			result, ok := out.(map[string]any)
			if !ok {
				t.Fatalf("output = %T, want object", out)
			}
			if _, ok := result[tc.wantKey]; !ok {
				t.Fatalf("missing %q in %#v", tc.wantKey, result)
			}
		})
	}
}

func TestSmartleadAIValidationAndErrors(t *testing.T) {
	t.Parallel()

	executor := newSmartleadAITestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusBadRequest)
		_, _ = w.Write([]byte(`{"message":"invalid smartlead-secret"}`))
	})

	_, err := executor.Execute(context.Background(), contract.ExecuteRequest{ActionID: "smartlead_ai.list_campaigns", Credentials: `bad`})
	providertest.AssertRuntimeCode(t, err, contract.ErrCredentialInvalid.Code)

	_, err = executor.Execute(context.Background(), contract.ExecuteRequest{ActionID: "smartlead_ai.get_campaign", Credentials: smartleadAITestCredentials})
	providertest.AssertRuntimeCode(t, err, contract.ErrInvalidInput.Code)

	_, err = executor.Execute(context.Background(), contract.ExecuteRequest{ActionID: "smartlead_ai.unknown", Credentials: smartleadAITestCredentials})
	providertest.AssertRuntimeCode(t, err, contract.ErrActionNotFound.Code)

	_, err = executor.Execute(context.Background(), contract.ExecuteRequest{ActionID: "smartlead_ai.list_campaigns", Credentials: smartleadAITestCredentials})
	providertest.RequireRuntimeStatus(t, err, "provider_error", http.StatusBadRequest)
	if strings.Contains(err.Error(), "smartlead-secret") || !strings.Contains(err.Error(), "[REDACTED]") {
		t.Fatalf("secret leaked: %v", err)
	}

	limited := newSmartleadAITestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusTooManyRequests)
		_, _ = w.Write([]byte(`{"message":"slow down"}`))
	})
	_, err = limited.Execute(context.Background(), contract.ExecuteRequest{ActionID: "smartlead_ai.list_campaigns", Credentials: smartleadAITestCredentials})
	providertest.RequireRuntimeStatus(t, err, "rate_limited", http.StatusTooManyRequests)
}
