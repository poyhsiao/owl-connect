package productivity

import (
	"context"
	"net/http"
	"strings"
	"testing"

	"app/services/contract"
	"app/services/providers/providertest"
)

const productboardTestCredentials = `{"apiKey":"pb-secret"}`

func newProductboardTestExecutor(t *testing.T, handler http.HandlerFunc) *productboardExecutor {
	t.Helper()
	server := providertest.NewProviderTestServer(t, handler)
	executor := NewProductboardExecutor()
	executor.client, executor.baseURL = server.Client(), server.URL
	return executor
}

func TestProductboardActions(t *testing.T) {
	t.Parallel()

	cases := []struct {
		action string
		input  map[string]any
		path   string
		query  string
	}{
		{"productboard.list_entity_configurations", map[string]any{"types": []any{"feature"}}, "/entities/configurations", "type%5B%5D=feature"},
		{"productboard.get_entity_configuration", map[string]any{"type": "feature"}, "/entities/configurations/feature", ""},
		{"productboard.list_entities", map[string]any{"types": []any{"feature"}, "archived": false}, "/entities", "archived=false&type%5B%5D=feature"},
		{"productboard.get_entity", map[string]any{"id": "e/1", "fields": []any{"name"}}, "/entities/e%2F1", "fields%5B%5D=name"},
		{"productboard.list_note_configurations", map[string]any{}, "/notes/configurations", ""},
		{"productboard.get_note_configuration", map[string]any{"type": "feedback"}, "/notes/configurations/feedback", ""},
		{"productboard.list_notes", map[string]any{"archived": true}, "/notes", "archived=true"},
		{"productboard.get_note", map[string]any{"id": "n1"}, "/notes/n1", ""},
		{"productboard.list_members", map[string]any{"query": "ada"}, "/members", "query=ada"},
		{"productboard.get_member", map[string]any{"id": "m1"}, "/members/m1", ""},
		{"productboard.list_teams", map[string]any{"name": "core"}, "/teams", "name=core"},
		{"productboard.get_team", map[string]any{"id": "t1"}, "/teams/t1", ""},
		{"productboard.list_team_members", map[string]any{"teamId": "t1"}, "/teams/t1/members", ""},
	}
	for _, tc := range cases {
		t.Run(tc.action, func(t *testing.T) {
			called := false
			executor := newProductboardTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
				called = true
				if r.Method != http.MethodGet || r.URL.EscapedPath() != tc.path || r.URL.RawQuery != tc.query || r.Header.Get("Authorization") != "Bearer pb-secret" {
					t.Errorf("%s %s?%s Authorization=%q, want GET %s?%s", r.Method, r.URL.EscapedPath(), r.URL.RawQuery, r.Header.Get("Authorization"), tc.path, tc.query)
				}
				w.Header().Set("Content-Type", "application/json")
				_, _ = w.Write([]byte(`{"data":[],"links":{}}`))
			})
			out, err := executor.Execute(context.Background(), contract.ExecuteRequest{
				ActionID: tc.action, Input: tc.input, Credentials: productboardTestCredentials,
			})
			if err != nil || !called || out == nil {
				t.Fatalf("Execute: out=%v err=%v called=%v", out, err, called)
			}
		})
	}
}

func TestProductboardValidationAndErrors(t *testing.T) {
	t.Parallel()

	executor := newProductboardTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusUnauthorized)
		_, _ = w.Write([]byte(`{"errors":[{"title":"pb-secret rejected"}]}`))
	})
	for _, tc := range []struct {
		action string
		input  map[string]any
	}{
		{"productboard.get_entity", map[string]any{}},
		{"productboard.get_note", map[string]any{}},
		{"productboard.list_team_members", map[string]any{}},
	} {
		_, err := executor.Execute(context.Background(), contract.ExecuteRequest{
			ActionID: tc.action, Input: tc.input, Credentials: productboardTestCredentials,
		})
		providertest.AssertRuntimeCode(t, err, contract.ErrInvalidInput.Code)
	}
	_, err := executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID: "productboard.list_teams", Credentials: `bad`,
	})
	providertest.AssertRuntimeCode(t, err, contract.ErrCredentialInvalid.Code)
	_, err = executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID: "productboard.list_teams", Credentials: productboardTestCredentials,
	})
	providertest.AssertRuntimeCode(t, err, "provider_error")
	if !strings.Contains(err.Error(), "[REDACTED]") || strings.Contains(err.Error(), "pb-secret") {
		t.Fatalf("secret leaked: %v", err)
	}
	_, err = executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID: "productboard.unknown", Credentials: productboardTestCredentials,
	})
	providertest.AssertRuntimeCode(t, err, contract.ErrActionNotFound.Code)
	limited := newProductboardTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusTooManyRequests)
		_, _ = w.Write([]byte(`{"message":"slow down"}`))
	})
	_, err = limited.Execute(context.Background(), contract.ExecuteRequest{
		ActionID: "productboard.list_teams", Credentials: productboardTestCredentials,
	})
	providertest.RequireRuntimeStatus(t, err, "rate_limited", http.StatusTooManyRequests)
}
