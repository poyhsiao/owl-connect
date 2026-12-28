package devtools

import (
	"context"
	"net/http"
	"strings"
	"testing"

	"app/services/contract"
	"app/services/providers/providertest"
)

const webshareTestCredentials = `{"apiKey":"webshare-secret"}`

func newWebshareTestExecutor(t *testing.T, handler http.HandlerFunc) *webshareExecutor {
	t.Helper()
	server := providertest.NewProviderTestServer(t, handler)
	executor := NewWebshareExecutor()
	executor.client, executor.baseURL = server.Client(), server.URL
	return executor
}

func TestWebshareActions(t *testing.T) {
	t.Parallel()
	var gotPath, gotAuth, gotQuery string
	executor := newWebshareTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		gotPath, gotAuth, gotQuery = r.URL.Path, r.Header.Get("Authorization"), r.URL.RawQuery
		switch gotPath {
		case "/api/v2/profile/":
			_, _ = w.Write([]byte(`{"id":10,"email":"a@example.com"}`))
		case "/api/v2/proxy/list/":
			_, _ = w.Write([]byte(`{"count":1,"next":null,"previous":null,"results":[{"proxy_address":"1.2.3.4"}]}`))
		case "/api/v3/proxy/config":
			_, _ = w.Write([]byte(`{"username":"u","password":"p"}`))
		case "/api/v2/stats/":
			_, _ = w.Write([]byte(`[{"date":"2026-01-01","bytes":100}]`))
		default:
			w.WriteHeader(http.StatusNotFound)
		}
	})

	out, err := executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID: "webshare.get_profile", Credentials: webshareTestCredentials,
	})
	if err != nil || gotPath != "/api/v2/profile/" || gotAuth != "Token webshare-secret" ||
		out.(map[string]any)["profile"].(map[string]any)["email"] != "a@example.com" {
		t.Fatalf("get_profile: out=%#v err=%v auth=%s", out, err, gotAuth)
	}

	out, err = executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID:    "webshare.list_proxies",
		Input:       map[string]any{"planId": "p1", "page": 1, "pageSize": 10, "valid": true},
		Credentials: webshareTestCredentials,
	})
	if err != nil || !strings.Contains(gotQuery, "plan_id=p1") || !strings.Contains(gotQuery, "page_size=10") ||
		len(out.(map[string]any)["proxies"].([]any)) != 1 || out.(map[string]any)["count"] != float64(1) {
		t.Fatalf("list_proxies: out=%#v err=%v query=%s", out, err, gotQuery)
	}

	out, err = executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID: "webshare.get_proxy_config", Input: map[string]any{"planId": "p1"},
		Credentials: webshareTestCredentials,
	})
	if err != nil || gotPath != "/api/v3/proxy/config" || out.(map[string]any)["proxyConfig"].(map[string]any)["username"] != "u" {
		t.Fatalf("get_proxy_config: out=%#v err=%v", out, err)
	}

	out, err = executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID: "webshare.list_stats", Input: map[string]any{"planId": "p1"},
		Credentials: webshareTestCredentials,
	})
	if err != nil || gotPath != "/api/v2/stats/" || len(out.(map[string]any)["stats"].([]any)) != 1 {
		t.Fatalf("list_stats: out=%#v err=%v", out, err)
	}
}

func TestWebshareValidationAndErrors(t *testing.T) {
	t.Parallel()
	executor := newWebshareTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusUnauthorized)
		_, _ = w.Write([]byte(`{"detail":"bad webshare-secret"}`))
	})

	_, err := executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID: "webshare.get_profile", Credentials: webshareTestCredentials,
	})
	providertest.RequireRuntimeStatus(t, err, "provider_error", http.StatusBadGateway)
	if strings.Contains(err.Error(), "webshare-secret") || !strings.Contains(err.Error(), "[REDACTED]") {
		t.Fatalf("secret leaked: %v", err)
	}
	for _, credentials := range []string{"", "not-json", `{"apiKey":" "}`} {
		_, err = executor.Execute(context.Background(), contract.ExecuteRequest{
			ActionID: "webshare.get_profile", Credentials: credentials,
		})
		providertest.AssertRuntimeCode(t, err, "connection_credential_invalid")
	}
	_, err = executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID: "webshare.unknown", Credentials: webshareTestCredentials,
	})
	providertest.AssertRuntimeCode(t, err, "action_not_found")
}
