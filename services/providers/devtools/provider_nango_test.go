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

const nangoTestCredentials = `{"apiKey":"nango-secret"}`

func newNangoTestExecutor(t *testing.T, handler http.HandlerFunc) *nangoExecutor {
	t.Helper()

	server := providertest.NewProviderTestServer(t, handler)
	executor := NewNangoExecutor()
	executor.client, executor.baseURL = server.Client(), server.URL

	return executor
}

func TestNangoActions(t *testing.T) {
	t.Parallel()

	var gotMethod, gotPath, gotQuery, gotAuth string
	var gotBody map[string]any
	executor := newNangoTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		gotMethod, gotPath, gotQuery, gotAuth = r.Method, r.URL.Path, r.URL.RawQuery, r.Header.Get("Authorization")
		_ = json.NewDecoder(r.Body).Decode(&gotBody)
		_, _ = io.WriteString(w, `{"data":[]}`)
	})

	cases := []struct {
		action, method, path string
		input                map[string]any
	}{
		{"nango.list_providers", http.MethodGet, "/providers", map[string]any{}},
		{"nango.get_provider", http.MethodGet, "/providers/github", map[string]any{"provider": "github"}},
		{"nango.list_integrations", http.MethodGet, "/integrations", map[string]any{}},
		{"nango.get_integration", http.MethodGet, "/integrations/github", map[string]any{"uniqueKey": "github", "include": []any{"flows"}}},
		{"nango.list_connections", http.MethodGet, "/connections", map[string]any{"connectionId": "c1", "tags": map[string]any{"env": "prod"}, "limit": float64(10)}},
		{"nango.get_connection", http.MethodGet, "/connections/c1", map[string]any{"connection_id": "c1", "provider_config_key": "github", "force_refresh": true}},
		{"nango.set_connection_metadata", http.MethodPost, "/connections/metadata", map[string]any{"connection_id": "c1", "provider_config_key": "github", "metadata": map[string]any{"a": "b"}}},
		{"nango.patch_connection_tags", http.MethodPatch, "/connections/c1", map[string]any{"connection_id": "c1", "provider_config_key": "github", "tags": map[string]any{"env": "prod"}}},
		{"nango.delete_connection", http.MethodDelete, "/connections/c1", map[string]any{"connection_id": "c1", "provider_config_key": "github"}},
	}
	for _, tc := range cases {
		t.Run(tc.action, func(t *testing.T) {
			gotBody = nil
			out, err := executor.Execute(context.Background(), contract.ExecuteRequest{
				ActionID: tc.action, Input: tc.input, Credentials: nangoTestCredentials,
			})
			if err != nil {
				t.Fatalf("%s: %v", tc.action, err)
			}
			if gotMethod != tc.method || gotPath != tc.path || gotAuth != "Bearer nango-secret" || out == nil {
				t.Errorf("got %s %s?%s auth=%q out=%#v", gotMethod, gotPath, gotQuery, gotAuth, out)
			}
		})
	}
}

func TestNangoErrorsAndRedaction(t *testing.T) {
	t.Parallel()

	executor := newNangoTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusUnauthorized)
		_, _ = io.WriteString(w, `{"message":"invalid nango-secret"}`)
	})

	_, err := executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID: "nango.get_provider", Credentials: nangoTestCredentials,
	})
	providertest.AssertRuntimeCode(t, err, contract.ErrInvalidInput.Code)

	_, err = executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID: "nango.set_connection_metadata", Credentials: `not-json`,
	})
	providertest.AssertRuntimeCode(t, err, contract.ErrCredentialInvalid.Code)

	_, err = executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID: "nango.unknown", Credentials: nangoTestCredentials,
	})
	providertest.AssertRuntimeCode(t, err, contract.ErrActionNotFound.Code)

	_, err = executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID: "nango.list_providers", Credentials: nangoTestCredentials,
	})
	providertest.AssertRuntimeCode(t, err, "provider_error")
	if !strings.Contains(err.Error(), "[REDACTED]") || strings.Contains(err.Error(), "nango-secret") {
		t.Fatalf("secret leaked: %v", err)
	}
}
