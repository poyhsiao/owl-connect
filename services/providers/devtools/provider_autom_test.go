package devtools

import (
	"context"
	"io"
	"net/http"
	"testing"

	"app/services/contract"
	"app/services/providers/providertest"
)

const automTestCredentials = `{"apiKey":"test-key"}`

func newAutomTestExecutor(t *testing.T, handler http.HandlerFunc) *automExecutor {
	t.Helper()

	server := providertest.NewProviderTestServer(t, handler)
	executor := NewAutomExecutor()
	executor.client, executor.baseURL = server.Client(), server.URL

	return executor
}

func TestAutomGetUsage(t *testing.T) {
	t.Parallel()

	var gotKey string
	executor := newAutomTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		gotKey = r.Header.Get("x-api-key")
		if r.URL.Path != automUsagePath {
			t.Errorf("path = %q", r.URL.Path)
		}
		_, _ = io.WriteString(w, `{"remaining":10,"account":{"name":"Acme","slug":"acme"}}`)
	})

	out, err := executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID:    "autom.get_usage",
		Credentials: automTestCredentials,
	})
	if err != nil {
		t.Fatalf("get_usage: %v", err)
	}
	if gotKey != "test-key" {
		t.Fatalf("x-api-key = %q", gotKey)
	}
	payload := out.(map[string]any)
	if payload["remaining"] != float64(10) {
		t.Fatalf("remaining = %#v", payload["remaining"])
	}
}

func TestAutomFinders(t *testing.T) {
	t.Parallel()

	var gotPath, gotQuery string
	executor := newAutomTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		gotPath, gotQuery = r.URL.Path, r.URL.Query().Get("query")
		_, _ = io.WriteString(w, `[{"id":"one"}]`)
	})

	for action, want := range map[string]struct{ path, key string }{
		"autom.find_google_countries": {"/v1/finder/google-countries", "countries"},
		"autom.find_google_languages": {"/v1/finder/google-languages", "languages"},
		"autom.find_google_locations": {"/v1/finder/google-locations", "locations"},
	} {
		out, err := executor.Execute(context.Background(), contract.ExecuteRequest{
			ActionID:    action,
			Input:       map[string]any{"query": "Tai"},
			Credentials: automTestCredentials,
		})
		if err != nil {
			t.Fatalf("%s: %v", action, err)
		}
		if gotPath != want.path || gotQuery != "Tai" {
			t.Fatalf("%s request = %s?query=%s", action, gotPath, gotQuery)
		}
		items, ok := out.(map[string]any)[want.key].([]any)
		if !ok || len(items) != 1 {
			t.Fatalf("%s %s = %#v", action, want.key, out)
		}
	}
}

func TestAutomInvalidInput(t *testing.T) {
	t.Parallel()

	executor := newAutomTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		t.Errorf("unexpected request %s", r.URL)
	})

	_, err := executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID:    "autom.find_google_countries",
		Credentials: automTestCredentials,
	})
	providertest.AssertRuntimeCode(t, err, "invalid_input")
}

func TestAutomUpstreamError(t *testing.T) {
	t.Parallel()

	executor := newAutomTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusUnauthorized)
		_, _ = io.WriteString(w, `{"error":"bad key"}`)
	})

	_, err := executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID:    "autom.get_usage",
		Credentials: automTestCredentials,
	})
	providertest.RequireRuntimeStatus(t, err, "provider_error", http.StatusBadGateway)
	if err.Error() != "bad key" {
		t.Fatalf("message = %q", err.Error())
	}
}

func TestAutomCredentialError(t *testing.T) {
	t.Parallel()

	executor := newAutomTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		t.Errorf("unexpected request %s", r.URL)
	})

	_, err := executor.Execute(context.Background(), contract.ExecuteRequest{ActionID: "autom.get_usage"})
	providertest.AssertRuntimeCode(t, err, "connection_credential_invalid")
}

func TestAutomUnsupportedAction(t *testing.T) {
	t.Parallel()

	executor := newAutomTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		t.Errorf("unexpected request %s", r.URL)
	})

	_, err := executor.Execute(context.Background(), contract.ExecuteRequest{ActionID: "autom.nope"})
	providertest.AssertRuntimeCode(t, err, "action_not_found")
}
