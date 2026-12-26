package ai

import (
	"context"
	"io"
	"net/http"
	"strings"
	"testing"

	"app/services/contract"
	"app/services/providers/providertest"
)

const faradayTestCredentials = `{"apiKey":"secret-faraday-key"}`

func newFaradayTestExecutor(t *testing.T, handler http.HandlerFunc) *faradayExecutor {
	t.Helper()

	server := providertest.NewProviderTestServer(t, handler)
	executor := NewFaradayExecutor()
	executor.client, executor.baseURL = server.Client(), server.URL

	return executor
}

func TestFaradayActions(t *testing.T) {
	t.Parallel()

	cases := []struct {
		action string
		input  map[string]any
		path   string
		array  bool
	}{
		{"faraday.get_current_account", nil, "/accounts/current", false},
		{"faraday.list_accounts", nil, "/accounts", true},
		{"faraday.get_account", map[string]any{"account_id": "a1"}, "/accounts/a1", false},
		{"faraday.list_scopes", nil, "/scopes", true},
		{"faraday.get_scope", map[string]any{"scope_id": "s1"}, "/scopes/s1", false},
		{"faraday.list_datasets", nil, "/datasets", true},
		{"faraday.get_dataset", map[string]any{"dataset_id": "d1"}, "/datasets/d1", false},
		{"faraday.list_traits", nil, "/traits", true},
		{"faraday.get_trait", map[string]any{"trait_id": "t1"}, "/traits/t1", false},
		{"faraday.list_targets", nil, "/targets", true},
		{"faraday.get_target", map[string]any{"target_id": "tg1"}, "/targets/tg1", false},
		{"faraday.list_usages", nil, "/usages", true},
	}
	for _, tc := range cases {
		t.Run(tc.action, func(t *testing.T) {
			var gotPath, gotAuth string
			executor := newFaradayTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
				gotPath, gotAuth = r.URL.Path, r.Header.Get("Authorization")
				if tc.array {
					_, _ = io.WriteString(w, `[{"id":"1"}]`)
				} else {
					_, _ = io.WriteString(w, `{"id":"1"}`)
				}
			})
			out, err := executor.Execute(context.Background(), contract.ExecuteRequest{
				ActionID: tc.action, Input: tc.input, Credentials: faradayTestCredentials,
			})
			if err != nil {
				t.Fatalf("%s: %v", tc.action, err)
			}
			if gotPath != tc.path || gotAuth != "Bearer secret-faraday-key" {
				t.Errorf("request = %s auth=%q, want %s", gotPath, gotAuth, tc.path)
			}
			payload, ok := out.(map[string]any)
			if !ok || payload["raw"] == nil {
				t.Fatalf("output = %#v", out)
			}
		})
	}
}

func TestFaradayValidationCredentialErrorsAndRedaction(t *testing.T) {
	t.Parallel()

	executor := newFaradayTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		_, _ = io.WriteString(w, `{}`)
	})

	_, err := executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID: "faraday.get_account", Input: map[string]any{}, Credentials: faradayTestCredentials,
	})
	providertest.AssertRuntimeCode(t, err, "invalid_input")

	_, err = executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID: "faraday.get_current_account", Credentials: `{}`,
	})
	providertest.AssertRuntimeCode(t, err, "connection_credential_invalid")

	_, err = executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID: "faraday.unknown", Credentials: faradayTestCredentials,
	})
	providertest.AssertRuntimeCode(t, err, "action_not_found")

	bad := newFaradayTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusUnauthorized)
		_, _ = io.WriteString(w, `{"message":"invalid secret-faraday-key"}`)
	})
	_, err = bad.Execute(context.Background(), contract.ExecuteRequest{
		ActionID: "faraday.list_accounts", Credentials: faradayTestCredentials,
	})
	providertest.RequireRuntimeStatus(t, err, "provider_error", http.StatusBadGateway)
	if strings.Contains(err.Error(), "secret-faraday-key") {
		t.Fatalf("secret leaked in error: %v", err)
	}
}
