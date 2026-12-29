package ai

import (
	"context"
	"net/http"
	"strings"
	"testing"

	"app/services/contract"
	"app/services/providers/providertest"
)

const taggunTestCredentials = `{"apiKey":"tg-secret"}`

func newTaggunTestExecutor(t *testing.T, handler http.HandlerFunc) *taggunExecutor {
	t.Helper()
	server := providertest.NewProviderTestServer(t, handler)
	executor := NewTaggunExecutor()
	executor.client, executor.baseURL = server.Client(), server.URL
	return executor
}

func TestTaggunActions(t *testing.T) {
	t.Parallel()
	cases := []struct {
		action   string
		input    map[string]any
		method   string
		wantPath string
		response string
	}{
		{action: "taggun.extract_receipt_simple_url", input: map[string]any{"url": "https://example.com/receipt"}, method: http.MethodPost, wantPath: "/api/receipt/v1/simple/url", response: `{"trackingId":"t1","confidenceLevel":0.9,"totalAmount":{"data":12.5},"merchantName":{"data":"Shop"},"text":{"text":"TOTAL 12.50"}}`},
		{action: "taggun.extract_receipt_verbose_url", input: map[string]any{"url": "https://example.com/receipt"}, method: http.MethodPost, wantPath: "/api/receipt/v1/verbose/url", response: `{"trackingId":"t2"}`},
		{action: "taggun.list_campaign_ids", method: http.MethodGet, wantPath: "/api/validation/v1/campaign/settings/list", response: `["c1","c2"]`},
		{action: "taggun.get_campaign_settings", input: map[string]any{"campaignId": "c1"}, method: http.MethodGet, wantPath: "/api/validation/v1/campaign/settings/c1", response: `{"enabled":true}`},
		{action: "taggun.validate_receipt_url", input: map[string]any{"url": "https://example.com/receipt", "campaignId": "c1"}, method: http.MethodPost, wantPath: "/api/validation/v1/campaign/receipt-validation/url", response: `{"successful":true,"passedValidations":["total"]}`},
	}
	for _, tc := range cases {
		t.Run(tc.action, func(t *testing.T) {
			t.Parallel()
			executor := newTaggunTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
				if r.Method != tc.method || r.URL.Path != tc.wantPath {
					t.Errorf("request = %s %s, want %s %s", r.Method, r.URL.Path, tc.method, tc.wantPath)
				}
				if got := r.Header.Get("apikey"); got != "tg-secret" {
					t.Errorf("apikey = %q", got)
				}
				_, _ = w.Write([]byte(tc.response))
			})
			out, err := executor.Execute(context.Background(), contract.ExecuteRequest{
				ActionID: tc.action, Credentials: taggunTestCredentials, Input: tc.input,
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

func TestTaggunValidationAndErrors(t *testing.T) {
	t.Parallel()
	executor := newTaggunTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusUnauthorized)
		_, _ = w.Write([]byte(`{"message":"tg-secret rejected"}`))
	})
	_, err := executor.Execute(context.Background(), contract.ExecuteRequest{ActionID: "taggun.list_campaign_ids", Credentials: "bad"})
	providertest.AssertRuntimeCode(t, err, contract.ErrCredentialInvalid.Code)
	_, err = executor.Execute(context.Background(), contract.ExecuteRequest{ActionID: "taggun.extract_receipt_simple_url", Credentials: taggunTestCredentials})
	providertest.AssertRuntimeCode(t, err, contract.ErrInvalidInput.Code)
	_, err = executor.Execute(context.Background(), contract.ExecuteRequest{ActionID: "taggun.list_campaign_ids", Credentials: taggunTestCredentials})
	providertest.AssertRuntimeCode(t, err, contract.ErrCredentialInvalid.Code)
	if !strings.Contains(err.Error(), "[REDACTED]") || strings.Contains(err.Error(), "tg-secret") {
		t.Fatalf("secret leaked: %v", err)
	}
	_, err = executor.Execute(context.Background(), contract.ExecuteRequest{ActionID: "taggun.unknown", Credentials: taggunTestCredentials})
	providertest.AssertRuntimeCode(t, err, contract.ErrActionNotFound.Code)
}
