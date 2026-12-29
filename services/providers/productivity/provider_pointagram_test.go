package productivity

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

const pointagramTestCredentials = `{"apiKey":"pointagram-secret","apiUser":"user@example.com"}`

func newPointagramTestExecutor(t *testing.T, handler http.HandlerFunc) *pointagramExecutor {
	t.Helper()
	server := providertest.NewProviderTestServer(t, handler)
	executor := NewPointagramExecutor()
	executor.client, executor.baseURL = server.Client(), server.URL
	return executor
}

func TestPointagramActions(t *testing.T) {
	t.Parallel()

	cases := []struct {
		action string
		input  map[string]any
		method string
		path   string
		query  string
	}{
		{"pointagram.list_players", map[string]any{"limit": float64(5)}, http.MethodGet, "/players", "limit=5"},
		{"pointagram.get_player", map[string]any{"player_id": "p1"}, http.MethodGet, "/players/p1", ""},
		{"pointagram.create_player", map[string]any{"player_name": "Alice", "player_email": "a@example.com"}, http.MethodPost, "/players", ""},
		{"pointagram.update_player", map[string]any{"player_id": "p1", "player_name": "Alicia"}, http.MethodPost, "/players/p1", ""},
		{"pointagram.delete_player", map[string]any{"player_id": "p1"}, http.MethodDelete, "/players/p1", ""},
		{"pointagram.list_teams", map[string]any{}, http.MethodGet, "/teams", ""},
		{"pointagram.get_team", map[string]any{"team_id": "t1"}, http.MethodGet, "/teams/t1", ""},
		{"pointagram.create_team", map[string]any{"team_name": "Red", "icon": "star"}, http.MethodPost, "/teams", ""},
		{"pointagram.update_team", map[string]any{"team_id": "t1", "team_name": "Blue", "icon": "star"}, http.MethodPost, "/teams/t1", ""},
		{"pointagram.list_team_players", map[string]any{"team_id": "t1"}, http.MethodGet, "/teams/t1/players", ""},
		{"pointagram.add_team_player", map[string]any{"team_id": "t1", "player_id": "p1"}, http.MethodPost, "/teams/t1/players", ""},
		{"pointagram.remove_team_player", map[string]any{"team_id": "t1", "player_id": "p1"}, http.MethodDelete, "/teams/t1/p1", ""},
	}

	for _, tc := range cases {
		t.Run(tc.action, func(t *testing.T) {
			var method, path, query, key, user string
			var body map[string]any
			executor := newPointagramTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
				method, path, query = r.Method, r.URL.Path, r.URL.RawQuery
				key, user = r.Header.Get("Api-Key"), r.Header.Get("Api-User")
				if r.Body != nil {
					_ = json.NewDecoder(r.Body).Decode(&body)
				}
				_, _ = io.WriteString(w, `{"status":"Ok","data":{}}`)
			})
			out, err := executor.Execute(context.Background(), contract.ExecuteRequest{
				ActionID: tc.action, Input: tc.input, Credentials: pointagramTestCredentials,
			})
			if err != nil {
				t.Fatalf("execute: %v", err)
			}
			if method != tc.method || path != tc.path || query != tc.query || key != "pointagram-secret" || user != "user@example.com" || out == nil {
				t.Fatalf("%s %s?%s key=%q user=%q out=%#v", method, path, query, key, user, out)
			}
			if tc.action == "pointagram.update_player" {
				if _, leaked := body["player_id"]; leaked {
					t.Fatalf("path parameter leaked into body: %#v", body)
				}
			}
		})
	}
}

func TestPointagramValidationAndErrors(t *testing.T) {
	t.Parallel()
	executor := newPointagramTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusInternalServerError)
		_, _ = io.WriteString(w, `{"status":"error","message":"pointagram-secret rejected"}`)
	})

	for _, tc := range []struct {
		action string
		input  map[string]any
	}{
		{"pointagram.get_player", map[string]any{}},
		{"pointagram.create_player", map[string]any{}},
		{"pointagram.create_team", map[string]any{"team_name": "Red"}},
		{"pointagram.add_team_player", map[string]any{"team_id": "t1"}},
		{"pointagram.remove_team_player", map[string]any{"team_id": "t1"}},
	} {
		_, err := executor.Execute(context.Background(), contract.ExecuteRequest{
			ActionID: tc.action, Input: tc.input, Credentials: pointagramTestCredentials,
		})
		providertest.AssertRuntimeCode(t, err, contract.ErrInvalidInput.Code)
	}
	_, err := executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID: "pointagram.unknown", Credentials: pointagramTestCredentials,
	})
	providertest.AssertRuntimeCode(t, err, contract.ErrActionNotFound.Code)

	for _, credentials := range []string{"", "bad", `{}`, `{"apiKey":"pointagram-secret"}`, `{"apiKey":"pointagram-secret","apiUser":" "}`} {
		_, err = executor.Execute(context.Background(), contract.ExecuteRequest{
			ActionID: "pointagram.list_teams", Credentials: credentials,
		})
		providertest.AssertRuntimeCode(t, err, contract.ErrCredentialInvalid.Code)
	}
	_, err = executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID: "pointagram.list_teams", Credentials: pointagramTestCredentials,
	})
	providertest.AssertRuntimeCode(t, err, "provider_error")
	if !strings.Contains(err.Error(), "[REDACTED]") || strings.Contains(err.Error(), "pointagram-secret") {
		t.Fatalf("secret leaked: %v", err)
	}

	limited := newPointagramTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusTooManyRequests)
		_, _ = io.WriteString(w, `{"status":"error","message":"slow down"}`)
	})
	_, err = limited.Execute(context.Background(), contract.ExecuteRequest{
		ActionID: "pointagram.list_teams", Credentials: pointagramTestCredentials,
	})
	providertest.RequireRuntimeStatus(t, err, "rate_limited", http.StatusTooManyRequests)
}
