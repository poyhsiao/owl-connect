package marketing

import (
	"context"
	"io"
	"net/http"
	"strings"
	"testing"

	"app/services/contract"
	"app/services/providers/providertest"
)

const metaTestCredentials = `{"apiKey":"fb-secret"}`

func TestMetaExecutorActions(t *testing.T) {
	t.Parallel()

	var lastRequest *http.Request
	status := http.StatusOK
	body := `{}`
	server := providertest.NewProviderTestServer(t, func(w http.ResponseWriter, r *http.Request) {
		lastRequest = r
		_, _ = io.ReadAll(r.Body)
		w.WriteHeader(status)
		_, _ = io.WriteString(w, body)
	})

	executor := NewMetaExecutor()
	executor.client, executor.baseURL = server.Client(), server.URL
	execute := func(action string, creds string, input map[string]any) (any, error) {
		t.Helper()

		return executor.Execute(context.Background(), contract.ExecuteRequest{
			ActionID:    action,
			Input:       input,
			Credentials: creds,
		})
	}

	status, body = http.StatusOK, `{"id":"u1","name":"Ada"}`
	out, err := execute("meta.get_current_user", metaTestCredentials, nil)
	if err != nil {
		t.Fatalf("get_current_user: %v", err)
	}
	if lastRequest.URL.Path != "/me" || lastRequest.Header.Get("Authorization") != "Bearer fb-secret" {
		t.Fatalf("get_current_user = %s %s", lastRequest.URL.Path, lastRequest.Header.Get("Authorization"))
	}
	user, _ := out.(map[string]any)["user"].(map[string]any)
	if user["name"] != "Ada" {
		t.Fatalf("get_current_user = %#v", out)
	}

	status, body = http.StatusOK, `{"data":[{"id":"act_1","account_id":"1","name":"Ads","currency":"USD"}],"paging":{"cursors":{"after":"c1"}}}`
	out, err = execute("meta.list_ad_accounts", metaTestCredentials, map[string]any{"limit": 5})
	if err != nil {
		t.Fatalf("list_ad_accounts: %v", err)
	}
	if lastRequest.URL.Path != "/me/adaccounts" || lastRequest.URL.Query().Get("limit") != "5" {
		t.Fatalf("list_ad_accounts = %s %s", lastRequest.URL.Path, lastRequest.URL.RawQuery)
	}
	accounts, _ := out.(map[string]any)["adAccounts"].([]any)
	if len(accounts) != 1 || accounts[0].(map[string]any)["currency"] != "USD" {
		t.Fatalf("list_ad_accounts = %#v", out)
	}

	status, body = http.StatusOK, `{"data":[{"id":"c1","name":"Campaign","status":"ACTIVE"}]}`
	out, err = execute("meta.list_campaigns", metaTestCredentials, map[string]any{"adAccountId": "123", "limit": 2})
	if err != nil {
		t.Fatalf("list_campaigns: %v", err)
	}
	if lastRequest.URL.Path != "/act_123/campaigns" {
		t.Fatalf("list_campaigns path = %s", lastRequest.URL.Path)
	}
	campaigns, _ := out.(map[string]any)["campaigns"].([]any)
	if len(campaigns) != 1 {
		t.Fatalf("list_campaigns = %#v", out)
	}

	status, body = http.StatusOK, `{"data":[{"impressions":"10","spend":"1.5"}]}`
	out, err = execute("meta.get_insights", metaTestCredentials, map[string]any{
		"objectId": "act_123", "level": "campaign", "datePreset": "last_7d",
	})
	if err != nil {
		t.Fatalf("get_insights: %v", err)
	}
	if lastRequest.URL.Path != "/act_123/insights" || lastRequest.URL.Query().Get("date_preset") != "last_7d" {
		t.Fatalf("get_insights = %s %s", lastRequest.URL.Path, lastRequest.URL.RawQuery)
	}
	insights, _ := out.(map[string]any)["insights"].([]any)
	if len(insights) != 1 {
		t.Fatalf("get_insights = %#v", out)
	}

	status, body = http.StatusUnauthorized, `{"error":{"message":"Invalid OAuth token fb-secret","code":190}}`
	_, err = execute("meta.get_current_user", metaTestCredentials, nil)
	providertest.RequireRuntimeStatus(t, err, "provider_error", http.StatusBadGateway)
	if strings.Contains(err.Error(), "fb-secret") {
		t.Fatalf("secret leaked: %v", err)
	}
	status, body = http.StatusOK, `{"error":{"message":"rate limit","code":4}}`
	_, err = execute("meta.get_current_user", metaTestCredentials, nil)
	providertest.AssertRuntimeCode(t, err, "rate_limited")
	_, err = execute("meta.get_current_user", `{}`, nil)
	providertest.AssertRuntimeCode(t, err, "connection_credential_invalid")
	_, err = execute("meta.list_campaigns", metaTestCredentials, nil)
	providertest.AssertRuntimeCode(t, err, "invalid_input")
	_, err = execute("meta.get_insights", metaTestCredentials, nil)
	providertest.AssertRuntimeCode(t, err, "invalid_input")
}
