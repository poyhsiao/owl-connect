package devtools

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"testing"

	"app/services/contract"
	"app/services/providers/providertest"
)

const anchorBrowserTestCredentials = `{"apiKey":"test-key"}`

func newAnchorBrowserTestExecutor(t *testing.T, handler http.HandlerFunc) *anchorBrowserExecutor {
	t.Helper()

	server := providertest.NewProviderTestServer(t, handler)
	executor := NewAnchorBrowserExecutor()
	executor.client, executor.baseURL = server.Client(), server.URL

	return executor
}

func TestAnchorBrowserGetBillingInfo(t *testing.T) {
	t.Parallel()

	var path, apiKey string
	executor := newAnchorBrowserTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		path, apiKey = r.URL.Path, r.Header.Get("anchor-api-key")
		_, _ = io.WriteString(w, `{"data":{"credits":10,"credits_used":2,"included_credits":8,"billing_period":"2026-12","tier":"pro","gifts_balance":null,"max_concurrent_browsers":5,"cost_limit":null}}`)
	})

	out, err := executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID:    "anchor_browser.get_billing_info",
		Credentials: anchorBrowserTestCredentials,
	})
	if err != nil {
		t.Fatalf("get_billing_info: %v", err)
	}
	if path != "/v1/billing" || apiKey != "test-key" {
		t.Fatalf("request = %s key %q", path, apiKey)
	}
	billing := out.(map[string]any)["billing"].(map[string]any)
	if billing["credits"] != float64(10) || billing["tier"] != "pro" || billing["cost_limit"] != nil {
		t.Fatalf("billing = %#v", billing)
	}
}

func TestAnchorBrowserStartBrowserSession(t *testing.T) {
	t.Parallel()

	var method, path string
	var body map[string]any
	executor := newAnchorBrowserTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		method, path = r.Method, r.URL.Path
		_ = json.NewDecoder(r.Body).Decode(&body)
		_, _ = io.WriteString(w, `{"data":{"id":"s1","cdp_url":"wss://cdp","live_view_url":"https://live"}}`)
	})

	out, err := executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID: "anchor_browser.start_browser_session",
		Input: map[string]any{
			"session": map[string]any{"initial_url": "https://example.com"},
			"browser": map[string]any{"headless": map[string]any{"active": true}},
		},
		Credentials: anchorBrowserTestCredentials,
	})
	if err != nil {
		t.Fatalf("start_browser_session: %v", err)
	}
	if method != http.MethodPost || path != "/v1/sessions" {
		t.Fatalf("request = %s %s", method, path)
	}
	if body["session"].(map[string]any)["initial_url"] != "https://example.com" {
		t.Fatalf("body = %#v", body)
	}
	session := out.(map[string]any)["session"].(map[string]any)
	if session["id"] != "s1" || session["cdp_url"] != "wss://cdp" || session["live_view_url"] != "https://live" {
		t.Fatalf("session = %#v", session)
	}
}

func TestAnchorBrowserGetProjectMetadata(t *testing.T) {
	t.Parallel()

	var path string
	executor := newAnchorBrowserTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		path = r.URL.EscapedPath()
		_, _ = io.WriteString(w, `{"name":"Project","domain":"example.com","logo_url":null}`)
	})

	out, err := executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID:    "anchor_browser.get_project_metadata",
		Input:       map[string]any{"projectId": "proj/1"},
		Credentials: anchorBrowserTestCredentials,
	})
	if err != nil {
		t.Fatalf("get_project_metadata: %v", err)
	}
	if path != "/v1/projects/proj%2F1/metadata" {
		t.Fatalf("path = %s", path)
	}
	project := out.(map[string]any)["project"].(map[string]any)
	if project["name"] != "Project" || project["domain"] != "example.com" || project["logo_url"] != nil {
		t.Fatalf("project = %#v", project)
	}
}

func TestAnchorBrowserErrors(t *testing.T) {
	t.Parallel()

	var status int
	executor := newAnchorBrowserTestExecutor(t, func(w http.ResponseWriter, _ *http.Request) {
		w.WriteHeader(status)
		_, _ = io.WriteString(w, `{"error":{"message":"upstream says no"}}`)
	})

	for name, test := range map[string]struct {
		status int
		code   string
	}{
		"unauthorized":     {http.StatusUnauthorized, "provider_error"},
		"upstream failure": {http.StatusInternalServerError, "provider_error"},
		"rate limited":     {http.StatusTooManyRequests, "rate_limited"},
	} {
		t.Run(name, func(t *testing.T) {
			status = test.status
			_, err := executor.Execute(context.Background(), contract.ExecuteRequest{
				ActionID:    "anchor_browser.get_billing_info",
				Credentials: anchorBrowserTestCredentials,
			})
			providertest.AssertRuntimeCode(t, err, test.code)
		})
	}
}

func TestAnchorBrowserInvalidInputAndCredentials(t *testing.T) {
	t.Parallel()

	executor := newAnchorBrowserTestExecutor(t, func(w http.ResponseWriter, _ *http.Request) {
		_, _ = io.WriteString(w, `{}`)
	})

	_, err := executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID:    "anchor_browser.get_project_metadata",
		Credentials: anchorBrowserTestCredentials,
	})
	providertest.AssertRuntimeCode(t, err, "invalid_input")

	_, err = executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID: "anchor_browser.get_billing_info",
	})
	providertest.AssertRuntimeCode(t, err, "connection_credential_invalid")

	_, err = executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID:    "anchor_browser.unknown",
		Credentials: anchorBrowserTestCredentials,
	})
	providertest.AssertRuntimeCode(t, err, "action_not_found")
}
