package devtools

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"strings"
	"testing"

	"app/services/contract"
	"app/services/providers/providertest"
)

const daytonaTestCredentials = `{"apiKey":"daytona-secret"}`

func newDaytonaTestExecutor(t *testing.T, handler http.HandlerFunc) *daytonaExecutor {
	t.Helper()

	server := providertest.NewProviderTestServer(t, handler)
	executor := NewDaytonaExecutor()
	executor.client, executor.baseURL = server.Client(), server.URL

	return executor
}

func TestDaytonaActions(t *testing.T) {
	t.Parallel()

	cases := []struct {
		action, method, path string
		input                map[string]any
		wantQuery            string
		wantBody             bool
		response             string
		wantField            string
	}{
		{"daytona.list_sandboxes", http.MethodGet, "/sandbox", map[string]any{"limit": float64(5), "name": "dev"}, "limit=5&name=dev", false, `{"items":[{"id":"s1"}],"nextCursor":"c2"}`, "sandboxes"},
		{"daytona.get_sandbox", http.MethodGet, "/sandbox/s1", map[string]any{"sandboxIdOrName": "s1"}, "", false, `{"id":"s1"}`, "sandbox"},
		{"daytona.create_sandbox", http.MethodPost, "/sandbox", map[string]any{"name": "dev", "cpu": float64(2)}, "", true, `{"id":"s1"}`, "sandbox"},
		{"daytona.start_sandbox", http.MethodPost, "/sandbox/s1/start", map[string]any{"sandboxIdOrName": "s1"}, "", false, `{"state":"started"}`, "sandbox"},
		{"daytona.stop_sandbox", http.MethodPost, "/sandbox/s1/stop", map[string]any{"sandboxIdOrName": "s1", "force": true}, "force=true", false, `{"state":"stopped"}`, "sandbox"},
		{"daytona.delete_sandbox", http.MethodDelete, "/sandbox/s1", map[string]any{"sandboxIdOrName": "s1"}, "", false, `{"deleted":true}`, "sandbox"},
	}

	for _, tc := range cases {
		t.Run(tc.action, func(t *testing.T) {
			var gotMethod, gotPath, gotAuth, gotQuery string
			var gotBody map[string]any
			executor := newDaytonaTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
				gotMethod, gotPath, gotAuth, gotQuery = r.Method, r.URL.Path, r.Header.Get("Authorization"), r.URL.RawQuery
				_ = json.NewDecoder(r.Body).Decode(&gotBody)
				_, _ = io.WriteString(w, tc.response)
			})
			out, err := executor.Execute(context.Background(), contract.ExecuteRequest{
				ActionID: tc.action, Input: tc.input, Credentials: daytonaTestCredentials,
			})
			if err != nil {
				t.Fatalf("%s: %v", tc.action, err)
			}
			if gotMethod != tc.method || gotPath != tc.path || gotAuth != "Bearer daytona-secret" {
				t.Errorf("request = %s %s auth=%q", gotMethod, gotPath, gotAuth)
			}
			if tc.wantQuery != "" && gotQuery != tc.wantQuery {
				t.Errorf("query = %q, want %q", gotQuery, tc.wantQuery)
			}
			if tc.wantBody && gotBody["name"] != "dev" {
				t.Errorf("body = %#v", gotBody)
			}
			payload, ok := out.(map[string]any)
			if !ok || payload[tc.wantField] == nil {
				t.Fatalf("payload = %#v", out)
			}
			if tc.action == "daytona.list_sandboxes" && payload["nextCursor"] != "c2" {
				t.Errorf("payload = %#v", payload)
			}
		})
	}
}

func TestDaytonaErrorsAndRedaction(t *testing.T) {
	t.Parallel()

	executor := newDaytonaTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusForbidden)
		_, _ = io.WriteString(w, `{"message":"denied daytona-secret"}`)
	})

	_, err := executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID: "daytona.get_sandbox", Credentials: daytonaTestCredentials,
	})
	providertest.AssertRuntimeCode(t, err, contract.ErrInvalidInput.Code)

	_, err = executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID: "daytona.list_sandboxes", Credentials: `{}`,
	})
	providertest.AssertRuntimeCode(t, err, contract.ErrCredentialInvalid.Code)

	_, err = executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID: "daytona.unknown", Credentials: daytonaTestCredentials,
	})
	providertest.AssertRuntimeCode(t, err, contract.ErrActionNotFound.Code)

	_, err = executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID: "daytona.list_sandboxes", Credentials: daytonaTestCredentials,
	})
	providertest.AssertRuntimeCode(t, err, "provider_error")
	if !strings.Contains(err.Error(), "[REDACTED]") || strings.Contains(err.Error(), "daytona-secret") {
		t.Fatalf("secret leaked: %v", err)
	}

	var gotPath string
	okExecutor := newDaytonaTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		gotPath = r.URL.EscapedPath()
		_, _ = io.WriteString(w, `{}`)
	})
	_, err = okExecutor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID: "daytona.get_sandbox", Input: map[string]any{"sandboxIdOrName": "../etc/passwd"},
		Credentials: daytonaTestCredentials,
	})
	if err != nil {
		t.Fatalf("get_sandbox: %v", err)
	}
	if gotPath != "/sandbox/..%2Fetc%2Fpasswd" {
		t.Errorf("path = %q", gotPath)
	}
	_, err = okExecutor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID: "daytona.get_sandbox", Input: map[string]any{"sandboxIdOrName": "café"},
		Credentials: daytonaTestCredentials,
	})
	if err != nil {
		t.Fatalf("get_sandbox utf8: %v", err)
	}
	if gotPath != "/sandbox/caf%C3%A9" {
		t.Errorf("path = %q, want /sandbox/caf%%C3%%A9", gotPath)
	}
}
