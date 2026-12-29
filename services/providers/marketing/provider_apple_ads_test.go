package marketing

import (
	"context"
	"io"
	"net/http"
	"net/url"
	"strings"
	"testing"
	"time"

	"app/services/contract"
	"app/services/providers/providertest"
)

const appleAdsCredentials = `{"clientId":"SEARCHADS.client","teamId":"TEAM123","keyId":"KEY123","adAccountId":"12345","privateKey":"` + providertest.AppleTestPrivateKey + `"}`

func newAppleAdsTestExecutor(t *testing.T, handler http.HandlerFunc) *appleAdsExecutor {
	t.Helper()
	server := providertest.NewProviderTestServer(t, handler)
	executor := NewAppleAdsExecutor()
	executor.client, executor.origin, executor.tokenOrigin = server.Client(), server.URL+"/ads", server.URL
	executor.now = func() time.Time { return time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC) }
	return executor
}

func TestAppleAdsActions(t *testing.T) {
	t.Parallel()
	var seen []string
	executor := newAppleAdsTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/auth/oauth2/token" {
			body, _ := io.ReadAll(r.Body)
			values, _ := url.ParseQuery(string(body))
			if values.Get("grant_type") != "client_credentials" || values.Get("client_id") != "SEARCHADS.client" ||
				len(strings.Split(values.Get("client_secret"), ".")) != 3 {
				t.Errorf("token form = %s", body)
			}
			_, _ = w.Write([]byte(`{"access_token":"ads-access-token"}`))
			return
		}
		if r.Header.Get("authorization") != "Bearer ads-access-token" || r.Header.Get("x-ap-context") != "adAccountId=12345" {
			t.Errorf("authorization = %q, context = %q", r.Header.Get("authorization"), r.Header.Get("x-ap-context"))
		}
		seen = append(seen, r.Method+" "+strings.TrimPrefix(r.URL.Path, "/ads"))
		_, _ = w.Write([]byte(`{"success":true,"data":{"id":"1"}}`))
	})
	ctx := context.Background()
	for _, tc := range []struct {
		action string
		input  map[string]any
		want   string
	}{
		{"apple_ads.get_me", nil, "GET /v1/me"},
		{"apple_ads.get_user_acls", nil, "GET /v1/acls"},
		{"apple_ads.query_campaigns", map[string]any{"limit": 10}, "POST /v1/campaigns/query"},
		{"apple_ads.get_campaign", map[string]any{"campaignId": "c1"}, "GET /v1/campaigns/c1"},
		{"apple_ads.create_campaign", map[string]any{"name": "test", "dailyBudget": 10}, "POST /v1/campaigns"},
		{"apple_ads.delete_campaign", map[string]any{"campaignId": "c1"}, "DELETE /v1/campaigns/c1"},
		{"apple_ads.get_keyword", map[string]any{"keywordId": "k1"}, "GET /v1/keywords/k1"},
		{"apple_ads.get_campaign_report", map[string]any{"timeRange": "DAILY"}, "POST /v1/reports/campaigns"},
	} {
		out, err := executor.Execute(ctx, contract.ExecuteRequest{ActionID: tc.action, Credentials: appleAdsCredentials, Input: tc.input})
		if err != nil {
			t.Fatalf("%s: %v", tc.action, err)
		}
		if out.(map[string]any)["success"] != true {
			t.Fatalf("%s output = %#v", tc.action, out)
		}
		if seen[len(seen)-1] != tc.want {
			t.Fatalf("%s request = %q, want %q", tc.action, seen[len(seen)-1], tc.want)
		}
	}
}

func TestAppleAdsErrors(t *testing.T) {
	t.Parallel()
	executor := newAppleAdsTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/auth/oauth2/token" {
			_, _ = w.Write([]byte(`{"access_token":"ads-secret-token"}`))
			return
		}
		w.WriteHeader(http.StatusForbidden)
		_, _ = w.Write([]byte(`{"success":false,"message":"ads-secret-token rejected"}`))
	})
	ctx := context.Background()
	_, err := executor.Execute(ctx, contract.ExecuteRequest{ActionID: "apple_ads.get_me", Credentials: appleAdsCredentials})
	providertest.RequireRuntimeStatus(t, err, "provider_error", http.StatusBadGateway)
	if strings.Contains(err.Error(), "ads-secret-token") || !strings.Contains(err.Error(), "[REDACTED]") {
		t.Fatalf("secret leaked: %v", err)
	}
	for _, tc := range []struct {
		credentials string
		action      string
		input       map[string]any
		code        string
	}{
		{"", "apple_ads.get_me", nil, contract.ErrCredentialInvalid.Code},
		{`{"clientId":"c","teamId":"t","keyId":"k","privateKey":"bad"}`, "apple_ads.get_me", nil, contract.ErrCredentialInvalid.Code},
		{appleAdsCredentials, "apple_ads.get_campaign", map[string]any{}, contract.ErrInvalidInput.Code},
		{appleAdsCredentials, "apple_ads.unknown", nil, contract.ErrActionNotFound.Code},
	} {
		_, err := executor.Execute(ctx, contract.ExecuteRequest{ActionID: tc.action, Credentials: tc.credentials, Input: tc.input})
		providertest.AssertRuntimeCode(t, err, tc.code)
	}
}
