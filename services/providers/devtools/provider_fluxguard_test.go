package devtools

import (
	"context"
	"encoding/json"
	"net/http"
	"strings"
	"testing"

	"app/services/contract"
	"app/services/providers/providertest"
)

func fluxguardTestExecutor(t *testing.T, handler http.HandlerFunc) *fluxguardExecutor {
	t.Helper()
	server := providertest.NewProviderTestServer(t, handler)
	return &fluxguardExecutor{client: server.Client(), baseURL: server.URL}
}

func fluxguardExecute(e *fluxguardExecutor, action string, input map[string]any) (any, error) {
	return e.Execute(context.Background(), contract.ExecuteRequest{
		ActionID:    action,
		Input:       input,
		Credentials: `{"apiKey":"flux-secret"}`,
	})
}

func TestFluxguardExecutorActions(t *testing.T) {
	t.Parallel()
	var method, path, key string
	var body map[string]any
	e := fluxguardTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		method, path, key = r.Method, r.URL.EscapedPath(), r.Header.Get("x-api-key")
		if r.Method == http.MethodPost || r.Method == http.MethodPut {
			_ = json.NewDecoder(r.Body).Decode(&body)
		}
		switch {
		case path == "/account/category" && r.Method == http.MethodGet:
			_, _ = w.Write([]byte(`{"categories":[{"id":"c1","name":"News"}]}`))
		case path == "/account/category":
			_, _ = w.Write([]byte(`{"id":"c2","name":"Tech"}`))
		case path == "/account/webhook/sample":
			_, _ = w.Write([]byte(`{"sample":true}`))
		case path == "/account/webhook" && r.Method == http.MethodGet:
			_, _ = w.Write([]byte(`{"webhooks":[{"id":"w1","url":"https://example.com/hook"}]}`))
		case path == "/account/webhook":
			_, _ = w.Write([]byte(`{"id":"w1","url":"https://example.com/hook"}`))
		case path == "/account":
			_, _ = w.Write([]byte(`{"id":"acct-1","status":"active"}`))
		case path == "/add-page":
			_, _ = w.Write([]byte(`{"siteId":"s1","sessionId":"sess1","pageId":"p1"}`))
		default:
			_, _ = w.Write([]byte(`{"ok":true,"id":"p1","url":"https://example.com"}`))
		}
	})

	out, err := fluxguardExecute(e, "fluxguard.get_account", nil)
	if err != nil || path != "/account" || key != "flux-secret" || out.(map[string]any)["account"].(map[string]any)["id"] != "acct-1" {
		t.Fatalf("get_account: %v %s %s %#v", err, path, key, out)
	}

	out, err = fluxguardExecute(e, "fluxguard.add_page", map[string]any{"url": "https://example.com", "siteId": "s1", "categoryIds": []any{"c1"}})
	if err != nil || method != http.MethodPost || path != "/add-page" || body["categoryIds"] == nil || out.(map[string]any)["page"].(map[string]any)["pageId"] != "p1" {
		t.Fatalf("add_page: %v %s %s %#v %#v", err, method, path, body, out)
	}

	_, err = fluxguardExecute(e, "fluxguard.initiate_crawl", map[string]any{"siteId": "s/1", "sessionId": "sess1"})
	if err != nil || method != http.MethodPost || path != "/site/s%2F1/session/sess1/crawl" {
		t.Fatalf("initiate_crawl: %v %s %s", err, method, path)
	}

	out, err = fluxguardExecute(e, "fluxguard.get_page", map[string]any{"siteId": "s1", "sessionId": "sess1", "pageId": "p1"})
	if err != nil || method != http.MethodGet || out.(map[string]any)["page"].(map[string]any)["url"] != "https://example.com" {
		t.Fatalf("get_page: %v %s %#v", err, method, out)
	}

	_, err = fluxguardExecute(e, "fluxguard.get_sample_webhook", nil)
	if err != nil || path != "/account/webhook/sample" {
		t.Fatalf("get_sample_webhook: %v %s", err, path)
	}

	out, err = fluxguardExecute(e, "fluxguard.list_webhooks", nil)
	if err != nil || len(out.(map[string]any)["webhooks"].([]any)) != 1 {
		t.Fatalf("list_webhooks: %v %#v", err, out)
	}

	_, err = fluxguardExecute(e, "fluxguard.upsert_webhook", map[string]any{"url": "https://example.com/hook"})
	if err != nil || method != http.MethodPut || body["url"] != "https://example.com/hook" {
		t.Fatalf("upsert_webhook: %v %s %#v", err, method, body)
	}

	_, err = fluxguardExecute(e, "fluxguard.delete_webhook", nil)
	if err != nil || method != http.MethodDelete || path != "/account/webhook" {
		t.Fatalf("delete_webhook: %v %s %s", err, method, path)
	}

	out, err = fluxguardExecute(e, "fluxguard.list_categories", nil)
	if err != nil || len(out.(map[string]any)["categories"].([]any)) != 1 {
		t.Fatalf("list_categories: %v %#v", err, out)
	}

	out, err = fluxguardExecute(e, "fluxguard.create_category", map[string]any{"name": "Tech"})
	if err != nil || out.(map[string]any)["category"].(map[string]any)["id"] != "c2" {
		t.Fatalf("create_category: %v %#v", err, out)
	}

	_, err = fluxguardExecute(e, "fluxguard.delete_site", map[string]any{"siteId": "s1"})
	if err != nil || method != http.MethodDelete || path != "/site/s1" {
		t.Fatalf("delete_site: %v %s %s", err, method, path)
	}

	_, err = fluxguardExecute(e, "fluxguard.delete_page", map[string]any{"siteId": "s1", "sessionId": "sess1", "pageId": "p1"})
	if err != nil || path != "/site/s1/session/sess1/page/p1" {
		t.Fatalf("delete_page: %v %s", err, path)
	}
}

func TestFluxguardExecutorValidation(t *testing.T) {
	t.Parallel()
	e := fluxguardTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		t.Errorf("unexpected upstream request: %s", r.URL)
	})
	_, err := fluxguardExecute(e, "fluxguard.unknown", nil)
	providertest.AssertRuntimeCode(t, err, "action_not_found")
	for _, tc := range []struct {
		action string
		input  map[string]any
	}{
		{"fluxguard.add_page", map[string]any{}},
		{"fluxguard.initiate_crawl", map[string]any{"siteId": "s1"}},
		{"fluxguard.get_page", map[string]any{"siteId": "s1", "sessionId": "sess1"}},
		{"fluxguard.upsert_webhook", map[string]any{}},
		{"fluxguard.create_category", map[string]any{"name": ""}},
		{"fluxguard.delete_site", map[string]any{}},
	} {
		_, err = fluxguardExecute(e, tc.action, tc.input)
		providertest.AssertRuntimeCode(t, err, "invalid_input")
	}
}

func TestFluxguardExecutorErrorsAndRedaction(t *testing.T) {
	t.Parallel()
	e := fluxguardTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusUnauthorized)
		_, _ = w.Write([]byte(`{"message":"invalid flux-secret"}`))
	})
	_, err := fluxguardExecute(e, "fluxguard.get_account", nil)
	providertest.RequireRuntimeStatus(t, err, "provider_error", 502)
	if strings.Contains(err.Error(), "flux-secret") {
		t.Fatalf("secret leaked: %v", err)
	}

	e429 := fluxguardTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusTooManyRequests)
		_, _ = w.Write([]byte(`{"message":"slow down"}`))
	})
	_, err = fluxguardExecute(e429, "fluxguard.get_account", nil)
	providertest.RequireRuntimeStatus(t, err, "rate_limited", 429)

	bad := fluxguardTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		_, _ = w.Write([]byte(`["not-object"]`))
	})
	_, err = fluxguardExecute(bad, "fluxguard.get_account", nil)
	providertest.AssertRuntimeCode(t, err, "provider_error")
}

func TestFluxguardExecutorCredentialErrors(t *testing.T) {
	t.Parallel()
	e := fluxguardTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {})
	for _, credentials := range []string{"", "not-json", `{"apiKey":""}`} {
		_, err := e.Execute(context.Background(), contract.ExecuteRequest{
			ActionID: "fluxguard.get_account", Credentials: credentials,
		})
		providertest.AssertRuntimeCode(t, err, "connection_credential_invalid")
	}
}
