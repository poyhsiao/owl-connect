package ai

import (
	"context"
	"io"
	"net"
	"net/http"
	"net/url"
	"strings"
	"testing"

	"app/services/contract"
	"app/services/providers/providertest"
)

const botpressTestCredentials = `{"apiKey":"test-key","workspaceId":"wkspace_1"}`

func newBotpressTestExecutor(t *testing.T, handler http.HandlerFunc) *botpressExecutor {
	t.Helper()

	server := providertest.NewProviderTestServer(t, handler)
	executor := NewBotpressExecutor()
	executor.client, executor.baseURL = server.Client(), server.URL

	return executor
}

func TestBotpressActions(t *testing.T) {
	t.Parallel()

	var gotAuthorization, gotWorkspace string
	var gotQuery url.Values
	var gotPath string
	executor := newBotpressTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		gotAuthorization, gotWorkspace = r.Header.Get("authorization"), r.Header.Get("x-workspace-id")
		gotQuery, gotPath = r.URL.Query(), r.URL.Path
		switch r.URL.Path {
		case "/workspaces":
			_, _ = io.WriteString(w, `{"workspaces":[{"id":"w1","name":"Acme"}],"meta":{"nextToken":"n1"}}`)
		case "/bots":
			_, _ = io.WriteString(w, `{"bots":[{"id":"b1","name":"Bot"}],"meta":{}}`)
		case "/bots/b1":
			_, _ = io.WriteString(w, `{"bot":{"id":"b1","name":"Bot","dev":false}}`)
		default:
			w.WriteHeader(http.StatusNotFound)
			_, _ = io.WriteString(w, `{"message":"missing"}`)
		}
	})

	out, err := executor.Execute(context.Background(), contract.ExecuteRequest{ActionID: "botpress.list_workspaces", Credentials: botpressTestCredentials, Input: map[string]any{"handle": "acme"}})
	if err != nil {
		t.Fatalf("list_workspaces: %v", err)
	}
	if gotAuthorization != "Bearer test-key" || gotWorkspace != "wkspace_1" || gotPath != "/workspaces" || gotQuery.Get("handle") != "acme" {
		t.Fatalf("request = %q %q %s %v", gotAuthorization, gotWorkspace, gotPath, gotQuery)
	}
	if out.(map[string]any)["meta"].(map[string]any)["nextToken"] != "n1" {
		t.Fatalf("out = %#v", out)
	}

	if _, err := executor.Execute(context.Background(), contract.ExecuteRequest{ActionID: "botpress.list_bots", Credentials: botpressTestCredentials, Input: map[string]any{
		"dev": true, "sortField": "createdAt", "tags": map[string]any{"env": "prod"},
	}}); err != nil {
		t.Fatalf("list_bots: %v", err)
	}
	if gotQuery.Get("dev") != "true" || gotQuery.Get("sortField") != "createdAt" || gotQuery.Get("tags[env]") != "prod" {
		t.Fatalf("query = %v", gotQuery)
	}

	if _, err := executor.Execute(context.Background(), contract.ExecuteRequest{ActionID: "botpress.get_bot", Credentials: botpressTestCredentials, Input: map[string]any{"botId": "b1"}}); err != nil {
		t.Fatalf("get_bot: %v", err)
	}
}

func TestBotpressCredentialErrors(t *testing.T) {
	t.Parallel()

	executor := NewBotpressExecutor()
	for _, test := range []struct {
		name        string
		credentials string
	}{
		{"missing", ""},
		{"invalid json", "nope"},
		{"missing key", `{"workspaceId":"w1"}`},
		{"missing workspace", `{"apiKey":"key"}`},
	} {
		t.Run(test.name, func(t *testing.T) {
			t.Parallel()
			_, err := executor.Execute(context.Background(), contract.ExecuteRequest{ActionID: "botpress.list_workspaces", Credentials: test.credentials})
			providertest.RequireRuntimeStatus(t, err, "connection_credential_invalid", http.StatusUnprocessableEntity)
		})
	}
}

func TestBotpressInputErrors(t *testing.T) {
	t.Parallel()

	executor := newBotpressTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		t.Errorf("unexpected request %s", r.URL.Path)
	})
	_, err := executor.Execute(context.Background(), contract.ExecuteRequest{ActionID: "botpress.get_bot", Credentials: botpressTestCredentials})
	providertest.RequireRuntimeStatus(t, err, "invalid_input", http.StatusUnprocessableEntity)
}

func TestBotpressUpstreamErrors(t *testing.T) {
	t.Parallel()

	for _, test := range []struct {
		name       string
		status     int
		body       string
		code       string
		wantStatus int
	}{
		{"server", http.StatusInternalServerError, `{"message":"boom test-key"}`, "provider_error", http.StatusBadGateway},
		{"unauthorized", http.StatusUnauthorized, `{"message":"no"}`, "provider_error", http.StatusBadGateway},
		{"rate limit", http.StatusTooManyRequests, `{"message":"slow"}`, "rate_limited", http.StatusTooManyRequests},
		{"not found", http.StatusNotFound, `{"message":"gone"}`, "provider_error", http.StatusBadRequest},
		{"invalid json success", http.StatusOK, `<html>boom test-key</html>`, "provider_error", http.StatusBadGateway},
	} {
		t.Run(test.name, func(t *testing.T) {
			t.Parallel()
			executor := newBotpressTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
				w.WriteHeader(test.status)
				_, _ = io.WriteString(w, test.body)
			})
			_, err := executor.Execute(context.Background(), contract.ExecuteRequest{ActionID: "botpress.list_workspaces", Credentials: botpressTestCredentials})
			providertest.RequireRuntimeStatus(t, err, test.code, test.wantStatus)
		})
	}
}

func TestBotpressProxy(t *testing.T) {
	t.Parallel()

	var gotAuthorization, gotWorkspace, gotPath string
	server := providertest.NewProviderTestServer(t, func(w http.ResponseWriter, r *http.Request) {
		gotAuthorization, gotWorkspace, gotPath = r.Header.Get("authorization"), r.Header.Get("x-workspace-id"), r.URL.Path
		_, _ = io.WriteString(w, `{"ok":true}`)
	})
	proxy := NewBotpressProxy()
	proxy.baseURL = strings.Replace(server.URL, "127.0.0.1", "localhost", 1)
	proxy.forward.Resolve = func(string) ([]net.IP, error) { return []net.IP{net.ParseIP("93.184.216.34")}, nil }

	if _, err := proxy.Proxy(providerTestContext(t), contract.ProxyRequest{Path: "/bots", Credentials: botpressTestCredentials}); err != nil {
		t.Fatalf("proxy: %v", err)
	}
	if gotAuthorization != "Bearer test-key" || gotWorkspace != "wkspace_1" || gotPath != "/bots" {
		t.Fatalf("authorization = %q, workspace = %q, path = %q", gotAuthorization, gotWorkspace, gotPath)
	}
}

func TestBotpressProxyOverridesWorkspaceHeader(t *testing.T) {
	t.Parallel()

	var workspaces []string
	server := providertest.NewProviderTestServer(t, func(w http.ResponseWriter, r *http.Request) {
		workspaces = r.Header.Values("x-workspace-id")
		_, _ = io.WriteString(w, `{"ok":true}`)
	})
	proxy := NewBotpressProxy()
	proxy.baseURL = strings.Replace(server.URL, "127.0.0.1", "localhost", 1)
	proxy.forward.Resolve = func(string) ([]net.IP, error) { return []net.IP{net.ParseIP("93.184.216.34")}, nil }

	_, err := proxy.Proxy(providerTestContext(t), contract.ProxyRequest{
		Path:        "/bots",
		Credentials: botpressTestCredentials,
		Headers: map[string][]string{
			"X-Workspace-Id":   {"attacker-workspace"},
			" x-workspace-id ": {"attacker-workspace-2"},
		},
	})
	if err != nil {
		t.Fatalf("proxy: %v", err)
	}
	if len(workspaces) != 1 || workspaces[0] != "wkspace_1" {
		t.Fatalf("workspace headers = %v", workspaces)
	}
}
