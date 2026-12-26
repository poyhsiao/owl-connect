package finance

import (
	"context"
	"net/http"
	"strings"
	"testing"

	"app/services/contract"
	"app/services/providers/providertest"
)

func newGivebutterTestExecutor(t *testing.T, handler http.HandlerFunc) (*givebutterExecutor, string) {
	t.Helper()
	server := providertest.NewProviderTestServer(t, handler)
	executor := NewGivebutterExecutor()
	executor.client = server.Client()
	executor.baseURL = server.URL
	return executor, `{"apiKey":"test-key"}`
}

func TestGivebutterActions(t *testing.T) {
	t.Parallel()
	executor, credentials := newGivebutterTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("Authorization") != "Bearer test-key" {
			t.Errorf("auth=%q", r.Header.Get("Authorization"))
		}
		if r.URL.Path == "/v1/campaigns" {
			if r.URL.Query().Get("page") != "2" || r.URL.Query().Get("per_page") != "10" {
				t.Errorf("query = %s", r.URL.RawQuery)
			}
			_, _ = w.Write([]byte(`{"data":[{"id":7,"name":"Spring"}],"links":{},"meta":{"total":1}}`))
			return
		}
		if r.URL.EscapedPath() != "/v1/campaigns/7%2F2" {
			t.Errorf("path = %s", r.URL.EscapedPath())
		}
		_, _ = w.Write([]byte(`{"data":{"id":7,"name":"Spring"}}`))
	})
	out, err := executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID: "givebutter.list_campaigns", Input: map[string]any{"page": float64(2), "perPage": float64(10)}, Credentials: credentials,
	})
	if err != nil {
		t.Fatalf("list_campaigns: %v", err)
	}
	payload := out.(map[string]any)
	campaigns := payload["campaigns"].([]any)
	if len(campaigns) != 1 || campaigns[0].(map[string]any)["name"] != "Spring" {
		t.Fatalf("campaigns = %#v", campaigns)
	}
	getOut, err := executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID: "givebutter.get_campaign", Input: map[string]any{"campaignId": "7/2"}, Credentials: credentials,
	})
	if err != nil {
		t.Fatalf("get_campaign: %v", err)
	}
	if getOut.(map[string]any)["campaign"].(map[string]any)["id"] != float64(7) {
		t.Fatalf("get_campaign = %#v", getOut)
	}
}

func TestGivebutterValidationCredentialAndUpstreamError(t *testing.T) {
	t.Parallel()
	executor, credentials := newGivebutterTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusUnauthorized)
		_, _ = w.Write([]byte(`{"message":"bad key test-key"}`))
	})
	_, err := executor.Execute(context.Background(), contract.ExecuteRequest{ActionID: "givebutter.list_campaigns", Input: map[string]any{"page": float64(2), "perPage": float64(10)}, Credentials: credentials})
	providertest.RequireRuntimeStatus(t, err, "provider_error", http.StatusBadGateway)
	if !strings.Contains(err.Error(), "[REDACTED]") || strings.Contains(err.Error(), "test-key") {
		t.Fatalf("message = %q", err.Error())
	}
	_, err = executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID: "givebutter.get_campaign", Input: map[string]any{"campaignId": " "}, Credentials: credentials,
	})
	providertest.AssertRuntimeCode(t, err, "invalid_input")

	for _, creds := range []string{"", "not json", "{\"apiKey\":\" \"}"} {
		_, err := executor.Execute(context.Background(), contract.ExecuteRequest{ActionID: "givebutter.list_campaigns", Credentials: creds})
		providertest.AssertRuntimeCode(t, err, "connection_credential_invalid")
	}
	_, err = executor.Execute(context.Background(), contract.ExecuteRequest{ActionID: "givebutter.nope"})
	providertest.AssertRuntimeCode(t, err, "action_not_found")
}
