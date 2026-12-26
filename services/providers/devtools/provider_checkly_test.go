package devtools

import (
	"context"
	"io"
	"net/http"
	"strings"
	"testing"

	"app/services/contract"
	"app/services/providers/providertest"
)

const checklyTestCredentials = `{"apiKey":"test-key","accountId":"acc_1"}`

func newChecklyTestExecutor(t *testing.T, handler http.HandlerFunc) *checklyExecutor {
	t.Helper()

	server := providertest.NewProviderTestServer(t, handler)
	executor := NewChecklyExecutor()
	executor.client, executor.baseURL = server.Client(), server.URL

	return executor
}

func TestChecklyAccountAndChecks(t *testing.T) {
	t.Parallel()

	var authorization, account, query string
	executor := newChecklyTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		authorization, account = r.Header.Get("authorization"), r.Header.Get("x-checkly-account")
		switch r.URL.Path {
		case "/v1/accounts/me":
			_, _ = io.WriteString(w, `{"id":"acc_1","name":"Acme","plan":"team"}`)
		case "/v1/checks":
			query = r.URL.RawQuery
			_, _ = io.WriteString(w, `[{"id":"chk_1","name":"Homepage","checkType":"API"}]`)
		default:
			w.WriteHeader(http.StatusNotFound)
			_, _ = io.WriteString(w, `{"message":"missing"}`)
		}
	})
	ctx := context.Background()

	out, err := executor.Execute(ctx, contract.ExecuteRequest{ActionID: "checkly.get_current_account", Credentials: checklyTestCredentials})
	if err != nil {
		t.Fatalf("get_current_account: %v", err)
	}
	if authorization != "Bearer test-key" || account != "acc_1" {
		t.Fatalf("headers = authorization %q, account %q", authorization, account)
	}
	if out.(map[string]any)["account"].(map[string]any)["name"] != "Acme" {
		t.Fatalf("account = %#v", out)
	}

	out, err = executor.Execute(ctx, contract.ExecuteRequest{
		ActionID: "checkly.list_checks",
		Input: map[string]any{
			"limit":              float64(10),
			"tag":                []any{"a", "b"},
			"status":             "passing",
			"applyGroupSettings": false,
		},
		Credentials: checklyTestCredentials,
	})
	if err != nil {
		t.Fatalf("list_checks: %v", err)
	}
	if query != "applyGroupSettings=false&limit=10&status=passing&tag=a&tag=b" {
		t.Fatalf("query = %q", query)
	}
	if checks := out.(map[string]any)["checks"].([]any); checks[0].(map[string]any)["id"] != "chk_1" {
		t.Fatalf("checks = %#v", checks)
	}
}

func TestChecklyCheckStatusAndResult(t *testing.T) {
	t.Parallel()

	var query string
	executor := newChecklyTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/v1/checks/chk_1":
			query = r.URL.RawQuery
			_, _ = io.WriteString(w, `{"id":"chk_1","name":"Homepage"}`)
		case "/v1/check-statuses":
			_, _ = io.WriteString(w, `[{"checkId":"chk_1","hasFailures":false}]`)
		case "/v1/check-statuses/chk_1":
			_, _ = io.WriteString(w, `{"checkId":"chk_1","hasFailures":true}`)
		case "/v1/check-results/chk_1":
			_, _ = io.WriteString(w, `[{"id":"res_1","hasFailures":true}]`)
		case "/v1/check-results/chk_1/res_1":
			_, _ = io.WriteString(w, `{"id":"res_1","hasFailures":true}`)
		default:
			w.WriteHeader(http.StatusNotFound)
		}
	})
	ctx := context.Background()

	if _, err := executor.Execute(ctx, contract.ExecuteRequest{ActionID: "checkly.get_check", Input: map[string]any{"checkId": "chk_1", "includeDependencies": true}, Credentials: checklyTestCredentials}); err != nil {
		t.Fatalf("get_check: %v", err)
	}
	if query != "includeDependencies=true" {
		t.Fatalf("query = %q", query)
	}
	out, err := executor.Execute(ctx, contract.ExecuteRequest{ActionID: "checkly.get_check_status", Input: map[string]any{"checkId": "chk_1"}, Credentials: checklyTestCredentials})
	if err != nil || out.(map[string]any)["status"].(map[string]any)["hasFailures"] != true {
		t.Fatalf("status = %#v, %v", out, err)
	}
	if _, err := executor.Execute(ctx, contract.ExecuteRequest{ActionID: "checkly.list_check_statuses", Credentials: checklyTestCredentials}); err != nil {
		t.Fatalf("list_check_statuses: %v", err)
	}
	if _, err := executor.Execute(ctx, contract.ExecuteRequest{ActionID: "checkly.list_check_results", Input: map[string]any{"checkId": "chk_1", "hasFailures": true}, Credentials: checklyTestCredentials}); err != nil {
		t.Fatalf("list_check_results: %v", err)
	}
	if _, err := executor.Execute(ctx, contract.ExecuteRequest{ActionID: "checkly.get_check_result", Input: map[string]any{"checkId": "chk_1", "checkResultId": "res_1"}, Credentials: checklyTestCredentials}); err != nil {
		t.Fatalf("get_check_result: %v", err)
	}
}

func TestChecklyErrors(t *testing.T) {
	t.Parallel()

	status := http.StatusOK
	executor := newChecklyTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		if status != http.StatusOK {
			w.WriteHeader(status)
			_, _ = io.WriteString(w, `{"message":"denied"}`)
			return
		}
		if r.URL.Path == "/v1/checks" {
			_, _ = io.WriteString(w, `{"not":"an array"}`)
			return
		}
		_, _ = io.WriteString(w, `{"id":"chk_1"}`)
	})
	ctx := context.Background()

	_, err := executor.Execute(ctx, contract.ExecuteRequest{ActionID: "checkly.get_check", Credentials: checklyTestCredentials})
	providertest.AssertRuntimeCode(t, err, "invalid_input")

	_, err = executor.Execute(ctx, contract.ExecuteRequest{ActionID: "checkly.list_checks", Credentials: checklyTestCredentials})
	providertest.AssertRuntimeCode(t, err, "provider_error")

	status = http.StatusTooManyRequests
	_, err = executor.Execute(ctx, contract.ExecuteRequest{ActionID: "checkly.get_current_account", Credentials: checklyTestCredentials})
	providertest.AssertRuntimeCode(t, err, "rate_limited")

	status = http.StatusInternalServerError
	_, err = executor.Execute(ctx, contract.ExecuteRequest{ActionID: "checkly.get_current_account", Credentials: checklyTestCredentials})
	providertest.AssertRuntimeCode(t, err, "provider_error")

	for _, credentials := range []string{`{}`, `{"apiKey":"key"}`, `not-json`} {
		_, err = executor.Execute(ctx, contract.ExecuteRequest{ActionID: "checkly.get_current_account", Credentials: credentials})
		providertest.AssertRuntimeCode(t, err, "connection_credential_invalid")
	}
}

func TestChecklyProxyCredentialValidation(t *testing.T) {
	t.Parallel()

	for _, credentials := range []string{"", "not-json", `{"apiKey":"key"}`, `{}`} {
		_, err := NewChecklyProxy().Proxy(context.Background(), contract.ProxyRequest{Path: "/v1/checks", Credentials: credentials})
		providertest.RequireRuntimeStatus(t, err, "connection_credential_invalid", http.StatusUnprocessableEntity)
	}
}

func TestChecklyProxyOverridesAccountHeader(t *testing.T) {
	t.Parallel()

	var accounts []string
	server := providertest.NewProviderTestServer(t, func(w http.ResponseWriter, r *http.Request) {
		accounts = r.Header.Values("x-checkly-account")
		_, _ = io.WriteString(w, `{"ok":true}`)
	})
	proxy := NewChecklyProxy()
	proxy.baseURL = strings.Replace(server.URL, "127.0.0.1", "localhost", 1)
	proxy.forward.Resolve = providertest.PublicResolve

	_, err := proxy.Proxy(providertest.ProxyTestContext(t), contract.ProxyRequest{
		Path:        "/v1/checks",
		Credentials: checklyTestCredentials,
		Headers: map[string][]string{
			"X-Checkly-Account":   {"attacker-account"},
			" x-checkly-account ": {"attacker-account-2"},
		},
	})
	if err != nil {
		t.Fatalf("proxy: %v", err)
	}
	if len(accounts) != 1 || accounts[0] != "acc_1" {
		t.Fatalf("account headers = %v", accounts)
	}
}

func TestChecklyIdentity(t *testing.T) {
	t.Parallel()

	status := http.StatusOK
	executor := newChecklyTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		if status != http.StatusOK {
			w.WriteHeader(status)
			_, _ = io.WriteString(w, `{"message":"bad key"}`)
			return
		}
		_, _ = io.WriteString(w, `{"id":"acc_1","name":"Acme"}`)
	})

	identity, err := executor.QueryIdentity(context.Background(), checklyTestCredentials)
	if err != nil || identity != "acc_1" {
		t.Fatalf("identity = %q, %v", identity, err)
	}

	status = http.StatusUnauthorized
	_, err = executor.QueryIdentity(context.Background(), checklyTestCredentials)
	providertest.AssertRuntimeCode(t, err, "connection_credential_invalid")
}
