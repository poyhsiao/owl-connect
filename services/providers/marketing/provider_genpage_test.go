package marketing

import (
	"context"
	"net/http"
	"strings"
	"testing"

	"app/services/contract"
	"app/services/providers/providertest"
)

func genpageTestExecutor(t *testing.T, handler http.HandlerFunc) *genpageExecutor {
	t.Helper()
	server := providertest.NewProviderTestServer(t, handler)
	executor := NewGenpageExecutor()
	executor.baseURL = server.URL
	return executor
}

func TestGenpageActions(t *testing.T) {
	t.Parallel()
	credentials := `{"apiKey":"genpage-secret"}`

	t.Run("list actions", func(t *testing.T) {
		t.Parallel()
		want := map[string]struct {
			path, key, query string
		}{
			"genpage.list_workspaces":          {"/api/external/v1/workspaces/get-list", "workspaces", "page=1"},
			"genpage.list_workspace_variables": {"/api/external/v1/workspaces/get-variable-list", "variables", ""},
			"genpage.list_campaigns":           {"/api/external/v1/campaigns/get-list", "campaigns", ""},
			"genpage.list_audiences":           {"/api/external/v1/audiences/get-list", "audiences", ""},
		}
		for action, expected := range want {
			var gotPath, gotQuery, gotAuth string
			executor := genpageTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
				gotPath, gotQuery, gotAuth = r.URL.Path, r.URL.RawQuery, r.Header.Get("Authorization")
				_, _ = w.Write([]byte(`[{"id":1}]`))
			})
			input := map[string]any{}
			if action == "genpage.list_workspaces" {
				input["page"] = float64(1)
			}
			out, err := executor.Execute(context.Background(), contract.ExecuteRequest{
				ActionID: action, Credentials: credentials, Input: input,
			})
			if err != nil {
				t.Fatalf("%s: %v", action, err)
			}
			if gotPath != expected.path || gotAuth != "Bearer genpage-secret" || gotQuery != expected.query {
				t.Fatalf("%s: upstream = %s ?%s auth=%q", action, gotPath, gotQuery, gotAuth)
			}
			items := out.(map[string]any)[expected.key].([]any)
			if len(items) != 1 {
				t.Fatalf("%s: output = %#v", action, out)
			}
		}
	})

	t.Run("result actions", func(t *testing.T) {
		t.Parallel()
		routes := map[string]struct{ method, path string }{
			"genpage.get_credit_balance":            {http.MethodGet, "/api/external/v1/account/credits"},
			"genpage.create_campaign":               {http.MethodPost, "/api/external/v1/campaigns/create"},
			"genpage.get_campaign_analytics":        {http.MethodGet, "/api/external/v1/campaigns/analytics"},
			"genpage.create_audience":               {http.MethodPost, "/api/external/v1/audiences/create"},
			"genpage.add_audience_leads":            {http.MethodPost, "/api/external/v1/audiences/add-leads"},
			"genpage.remove_audience_leads":         {http.MethodPost, "/api/external/v1/audiences/remove-leads"},
			"genpage.link_audience_to_campaign":     {http.MethodPost, "/api/external/v1/audiences/link-to-campaign"},
			"genpage.unlink_audience_from_campaign": {http.MethodPost, "/api/external/v1/audiences/unlink-from-campaign"},
			"genpage.delete_audience":               {http.MethodPost, "/api/external/v1/audiences/delete"},
		}
		for action, expected := range routes {
			var gotMethod, gotPath string
			executor := genpageTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
				gotMethod, gotPath = r.Method, r.URL.Path
				_, _ = w.Write([]byte(`{"ok":true}`))
			})
			input := map[string]any{"name": "Test"}
			if action == "genpage.get_campaign_analytics" || action == "genpage.create_campaign" || action == "genpage.create_audience" {
				input["workspace_id"] = float64(1)
			}
			out, err := executor.Execute(context.Background(), contract.ExecuteRequest{
				ActionID: action, Credentials: credentials, Input: input,
			})
			if err != nil {
				t.Fatalf("%s: %v", action, err)
			}
			if gotMethod != expected.method || gotPath != expected.path {
				t.Fatalf("%s: upstream = %s %s", action, gotMethod, gotPath)
			}
			if out.(map[string]any)["result"].(map[string]any)["ok"] != true {
				t.Fatalf("%s: output = %#v", action, out)
			}
		}
	})
}

func TestGenpageErrors(t *testing.T) {
	t.Parallel()
	credentials := `{"apiKey":"genpage-secret"}`

	t.Run("input validation", func(t *testing.T) {
		t.Parallel()
		executor := NewGenpageExecutor()
		for _, tc := range []struct {
			action string
			input  map[string]any
		}{
			{"genpage.create_audience", map[string]any{"workspace_id": float64(1)}},
			{"genpage.create_campaign", map[string]any{}},
			{"genpage.get_campaign_analytics", map[string]any{"workspace_id": "not-int"}},
			{"genpage.unknown", map[string]any{}},
		} {
			_, err := executor.Execute(context.Background(), contract.ExecuteRequest{ActionID: tc.action, Credentials: credentials, Input: tc.input})
			if tc.action == "genpage.unknown" {
				providertest.AssertRuntimeCode(t, err, "action_not_found")
			} else {
				providertest.AssertRuntimeCode(t, err, "invalid_input")
			}
		}
	})

	t.Run("credential errors", func(t *testing.T) {
		t.Parallel()
		executor := NewGenpageExecutor()
		for _, cred := range []string{"", "not-json", `{"apiKey":""}`} {
			_, err := executor.Execute(context.Background(), contract.ExecuteRequest{
				ActionID: "genpage.list_workspaces", Credentials: cred, Input: map[string]any{},
			})
			providertest.AssertRuntimeCode(t, err, "connection_credential_invalid")
		}
	})

	t.Run("upstream errors and secret redaction", func(t *testing.T) {
		t.Parallel()
		executor := genpageTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
			w.WriteHeader(http.StatusTooManyRequests)
			_, _ = w.Write([]byte(`{"detail":"slow down genpage-secret"}`))
		})
		_, err := executor.Execute(context.Background(), contract.ExecuteRequest{
			ActionID: "genpage.list_workspaces", Credentials: credentials, Input: map[string]any{},
		})
		if err == nil || strings.Contains(err.Error(), "genpage-secret") {
			t.Fatalf("expected redacted error, got %v", err)
		}
		providertest.AssertRuntimeCode(t, err, "rate_limited")

		upstream := genpageTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
			w.WriteHeader(http.StatusUnauthorized)
			_, _ = w.Write([]byte(`{"detail":"bad key"}`))
		})
		_, err = upstream.Execute(context.Background(), contract.ExecuteRequest{
			ActionID: "genpage.list_workspaces", Credentials: credentials, Input: map[string]any{},
		})
		providertest.RequireRuntimeStatus(t, err, "provider_error", http.StatusBadGateway)
	})
}
