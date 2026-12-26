package marketing

import (
	"context"
	"encoding/json"
	"net/http"
	"strings"
	"testing"

	"app/services/contract"
	"app/services/providers/providertest"
)

const rebrandlyTestCredentials = `{"apiKey":"rebrandly-secret"}`

func newRebrandlyTestExecutor(t *testing.T, handler http.HandlerFunc) *rebrandlyExecutor {
	t.Helper()
	server := providertest.NewProviderTestServer(t, handler)
	executor := NewRebrandlyExecutor()
	executor.client, executor.baseURL = server.Client(), server.URL
	return executor
}

func TestRebrandlyActions(t *testing.T) {
	t.Parallel()

	cases := []struct {
		action string
		input  map[string]any
		method string
		path   string
		key    string
		list   bool
	}{
		{"rebrandly.get_account", nil, http.MethodGet, "/account", "account", false},
		{"rebrandly.list_domains", map[string]any{"limit": 10}, http.MethodGet, "/domains", "domains", true},
		{"rebrandly.list_links", map[string]any{"status": "active"}, http.MethodGet, "/links", "links", true},
		{"rebrandly.get_link", map[string]any{"linkId": "l1"}, http.MethodGet, "/links/l1", "link", false},
		{"rebrandly.create_link", map[string]any{"workspaceId": "ws1", "destination": "https://example.com"}, http.MethodPost, "/links", "link", false},
		{"rebrandly.update_link", map[string]any{"linkId": "l1", "title": "New"}, http.MethodPost, "/links/l1", "link", false},
		{"rebrandly.delete_link", map[string]any{"linkId": "l1"}, http.MethodDelete, "/links/l1", "deleted", false},
	}

	for _, tc := range cases {
		executor := newRebrandlyTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
			if r.Method != tc.method || r.URL.Path != tc.path {
				t.Errorf("%s: got %s %s, want %s %s", tc.action, r.Method, r.URL.Path, tc.method, tc.path)
			}
			if r.Header.Get("apikey") != "rebrandly-secret" {
				t.Errorf("%s: missing apikey", tc.action)
			}
			if tc.action == "rebrandly.create_link" && r.Header.Get("Workspace") != "ws1" {
				t.Errorf("create_link workspace = %q", r.Header.Get("Workspace"))
			}
			if tc.action == "rebrandly.create_link" {
				var body map[string]any
				_ = json.NewDecoder(r.Body).Decode(&body)
				if body["destination"] != "https://example.com" {
					t.Errorf("create_link body = %#v", body)
				}
			}
			w.Header().Set("content-type", "application/json")
			if tc.method == http.MethodDelete {
				w.WriteHeader(http.StatusNoContent)
			} else if tc.list {
				_, _ = w.Write([]byte(`[{"id":"x"}]`))
			} else {
				_, _ = w.Write([]byte(`{"id":"x"}`))
			}
		})
		out, err := executor.Execute(context.Background(), contract.ExecuteRequest{
			ActionID: tc.action, Credentials: rebrandlyTestCredentials, Input: tc.input,
		})
		if err != nil {
			t.Fatalf("%s: %v", tc.action, err)
		}
		record, ok := out.(map[string]any)
		if !ok {
			t.Fatalf("%s: unexpected output %#v", tc.action, out)
		}
		if _, ok := record[tc.key]; !ok {
			t.Fatalf("%s: missing %s in %#v", tc.action, tc.key, out)
		}
	}
}

func TestRebrandlyValidationAndErrors(t *testing.T) {
	t.Parallel()

	executor := newRebrandlyTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/account" {
			w.WriteHeader(http.StatusUnauthorized)
			_, _ = w.Write([]byte(`{"message":"invalid rebrandly-secret"}`))
			return
		}
		w.WriteHeader(http.StatusTooManyRequests)
		_, _ = w.Write([]byte(`{"message":"slow down"}`))
	})

	_, err := executor.Execute(context.Background(), contract.ExecuteRequest{ActionID: "rebrandly.get_account", Credentials: `bad`})
	providertest.AssertRuntimeCode(t, err, contract.ErrCredentialInvalid.Code)

	_, err = executor.Execute(context.Background(), contract.ExecuteRequest{ActionID: "rebrandly.create_link", Credentials: rebrandlyTestCredentials})
	providertest.AssertRuntimeCode(t, err, contract.ErrInvalidInput.Code)

	_, err = executor.Execute(context.Background(), contract.ExecuteRequest{ActionID: "rebrandly.update_link", Credentials: rebrandlyTestCredentials, Input: map[string]any{"linkId": "l1"}})
	providertest.AssertRuntimeCode(t, err, contract.ErrInvalidInput.Code)

	_, err = executor.Execute(context.Background(), contract.ExecuteRequest{ActionID: "rebrandly.get_account", Credentials: rebrandlyTestCredentials})
	if err == nil || strings.Contains(err.Error(), "rebrandly-secret") || !strings.Contains(err.Error(), "[REDACTED]") {
		t.Fatalf("expected redacted upstream error, got %v", err)
	}
	providertest.RequireRuntimeStatus(t, err, "provider_error", http.StatusBadGateway)

	_, err = executor.Execute(context.Background(), contract.ExecuteRequest{ActionID: "rebrandly.unknown", Credentials: rebrandlyTestCredentials})
	providertest.AssertRuntimeCode(t, err, contract.ErrActionNotFound.Code)
}
