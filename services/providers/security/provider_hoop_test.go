package security

import (
	"context"
	"net/http"
	"net/url"
	"strings"
	"testing"

	"app/services/contract"
	"app/services/providers/providertest"
)

func TestHoopActionsAndValidation(t *testing.T) {
	t.Parallel()
	const secret = "hoop-key"
	var seen url.Values
	server := providertest.NewProviderTestServer(t, func(w http.ResponseWriter, r *http.Request) {
		if got := r.Header.Get("Authorization"); got != "Bearer "+secret {
			t.Errorf("authorization = %q", got)
		}
		seen = r.URL.Query()
		switch r.URL.Path {
		case "/userinfo":
			_, _ = w.Write([]byte(`{"subject":"user-1","email":"a@b.c","name":"Ada"}`))
		case "/connections":
			_, _ = w.Write([]byte(`{"data":[{"name":"prod","agent_id":"agent-1"}]}`))
		case "/sessions":
			_, _ = w.Write([]byte(`{"data":[{"id":"s1","status":"closed"}]}`))
		default:
			w.WriteHeader(http.StatusNotFound)
		}
	})
	executor := NewHoopExecutor()
	executor.baseURL = server.URL
	creds := `{"apiKey":"` + secret + `"}`

	out, err := executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID: "hoop.get_current_user", Credentials: creds,
	})
	if err != nil {
		t.Fatalf("get_current_user: %v", err)
	}
	if out.(map[string]any)["user"].(map[string]any)["subject"] != "user-1" {
		t.Fatalf("out = %#v", out)
	}
	for _, tc := range []struct {
		action string
		input  map[string]any
		want   string
	}{
		{"list_connections", map[string]any{"agentId": "agent-1", "pageSize": 20}, "agent-1"},
		{"list_sessions", map[string]any{"connectionName": "prod", "reviewApprover": "ada", "limit": 5}, "ada"},
	} {
		out, err := executor.Execute(context.Background(), contract.ExecuteRequest{
			ActionID: "hoop." + tc.action, Credentials: creds, Input: tc.input,
		})
		if err != nil {
			t.Fatalf("%s: %v", tc.action, err)
		}
		key := map[string]string{"list_connections": "connections", "list_sessions": "sessions"}[tc.action]
		if out.(map[string]any)[key] == nil {
			t.Fatalf("%s missing collection", tc.action)
		}
		if seen.Get("agent_id") != tc.want && seen.Get("review.approver") != tc.want {
			t.Fatalf("query = %v", seen)
		}
	}
	_, err = executor.Execute(context.Background(), contract.ExecuteRequest{ActionID: "hoop.get_current_user"})
	providertest.AssertRuntimeCode(t, err, "connection_credential_invalid")
	_, err = executor.Execute(context.Background(), contract.ExecuteRequest{ActionID: "hoop.unknown", Credentials: creds})
	providertest.AssertRuntimeCode(t, err, "action_not_found")
}

func TestHoopErrorRedaction(t *testing.T) {
	t.Parallel()
	const secret = "hoop-echo-key"
	server := providertest.NewProviderTestServer(t, func(w http.ResponseWriter, _ *http.Request) {
		w.WriteHeader(http.StatusForbidden)
		_, _ = w.Write([]byte(`{"message":"Bad ` + secret + `"}`))
	})
	executor := NewHoopExecutor()
	executor.baseURL = server.URL
	_, err := executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID: "hoop.get_current_user", Credentials: `{"apiKey":"` + secret + `"}`,
	})
	providertest.RequireRuntimeStatus(t, err, "provider_error", http.StatusBadGateway)
	if strings.Contains(err.Error(), secret) {
		t.Fatalf("secret leaked: %v", err)
	}
}
