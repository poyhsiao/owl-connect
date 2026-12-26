package knowledge

import (
	"context"
	"net/http"
	"net/url"
	"strings"
	"testing"

	"app/services/contract"
	"app/services/providers/providertest"
)

func footballDataTestExecutor(t *testing.T, handler http.HandlerFunc) *footballDataExecutor {
	t.Helper()
	server := providertest.NewProviderTestServer(t, handler)
	return &footballDataExecutor{client: server.Client(), baseURL: server.URL + "/v4"}
}

func footballDataExecute(e *footballDataExecutor, action string, input map[string]any) (any, error) {
	return e.Execute(context.Background(), contract.ExecuteRequest{
		ActionID:    action,
		Input:       input,
		Credentials: `{"apiKey":"fd-secret"}`,
	})
}

func TestFootballDataExecutorActions(t *testing.T) {
	t.Parallel()
	var path, key string
	var query url.Values
	e := footballDataTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		path, key, query = r.URL.Path, r.Header.Get("X-Auth-Token"), r.URL.Query()
		switch {
		case strings.HasSuffix(path, "/standings"):
			_, _ = w.Write([]byte(`{"competition":{"code":"PL"},"standings":[{"type":"TOTAL"}]}`))
		case strings.HasSuffix(path, "/teams"):
			_, _ = w.Write([]byte(`{"teams":[{"id":1}],"resultSet":{"count":1}}`))
		case strings.HasSuffix(path, "/matches"):
			_, _ = w.Write([]byte(`{"matches":[{"id":7}],"filters":{"status":"FINISHED"},"resultSet":{"count":1}}`))
		case strings.HasPrefix(path, "/v4/matches/"):
			_, _ = w.Write([]byte(`{"id":7,"homeTeam":{"name":"A"}}`))
		default:
			_, _ = w.Write([]byte(`{"competitions":[{"code":"PL"}]}`))
		}
	})

	out, err := footballDataExecute(e, "football_data.list_competitions", nil)
	if err != nil || path != "/v4/competitions" || key != "fd-secret" || out.(map[string]any)["count"] != 1 {
		t.Fatalf("list_competitions: %v %s %s %#v", err, path, key, out)
	}

	_, err = footballDataExecute(e, "football_data.list_all_matches", map[string]any{
		"status": "FINISHED", "competitions": []any{"pl", "wc"},
	})
	if err != nil || path != "/v4/matches" || query.Get("competitions") != "PL,WC" || query.Get("status") != "FINISHED" {
		t.Fatalf("list_all_matches: %v %s %#v", err, path, query)
	}

	out, err = footballDataExecute(e, "football_data.get_match", map[string]any{"matchId": 7})
	if err != nil || path != "/v4/matches/7" || out.(map[string]any)["match"] == nil {
		t.Fatalf("get_match: %v %s %#v", err, path, out)
	}

	_, err = footballDataExecute(e, "football_data.list_matches", map[string]any{"competition": "pl", "season": 2025, "stage": "FINAL"})
	if err != nil || path != "/v4/competitions/PL/matches" || query.Get("season") != "2025" || query.Get("stage") != "FINAL" {
		t.Fatalf("list_matches: %v %s %#v", err, path, query)
	}

	out, err = footballDataExecute(e, "football_data.get_standings", map[string]any{"competition": "pl"})
	if err != nil || path != "/v4/competitions/PL/standings" || out.(map[string]any)["standings"] == nil {
		t.Fatalf("get_standings: %v %s %#v", err, path, out)
	}

	_, err = footballDataExecute(e, "football_data.list_teams", map[string]any{"competition": "pl"})
	if err != nil || path != "/v4/competitions/PL/teams" {
		t.Fatalf("list_teams: %v %s", err, path)
	}
}

func TestFootballDataExecutorValidation(t *testing.T) {
	t.Parallel()
	e := footballDataTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		t.Errorf("unexpected upstream request: %s", r.URL)
	})
	_, err := footballDataExecute(e, "football_data.unknown", nil)
	providertest.AssertRuntimeCode(t, err, "action_not_found")
	for _, tc := range []struct {
		action string
		input  map[string]any
	}{
		{"football_data.get_match", map[string]any{"matchId": 0}},
		{"football_data.get_match", map[string]any{"matchId": "7"}},
		{"football_data.list_all_matches", map[string]any{"status": "UNKNOWN"}},
		{"football_data.list_matches", map[string]any{"competition": "PL", "season": 1800}},
		{"football_data.get_standings", map[string]any{}},
	} {
		_, err = footballDataExecute(e, tc.action, tc.input)
		providertest.AssertRuntimeCode(t, err, "invalid_input")
	}
}

func TestFootballDataExecutorErrorsAndRedaction(t *testing.T) {
	t.Parallel()
	e := footballDataTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusForbidden)
		_, _ = w.Write([]byte(`{"message":"token fd-secret rejected"}`))
	})
	_, err := footballDataExecute(e, "football_data.list_competitions", nil)
	providertest.RequireRuntimeStatus(t, err, "provider_error", 502)
	if strings.Contains(err.Error(), "fd-secret") {
		t.Fatalf("secret leaked: %v", err)
	}

	e429 := footballDataTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusTooManyRequests)
		_, _ = w.Write([]byte(`{"message":"limit reached"}`))
	})
	_, err = footballDataExecute(e429, "football_data.list_competitions", nil)
	providertest.RequireRuntimeStatus(t, err, "rate_limited", 429)

	bad := footballDataTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		_, _ = w.Write([]byte(`["not-object"]`))
	})
	_, err = footballDataExecute(bad, "football_data.list_competitions", nil)
	providertest.AssertRuntimeCode(t, err, "provider_error")
}

func TestFootballDataExecutorCredentialErrors(t *testing.T) {
	t.Parallel()
	e := footballDataTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {})
	for _, credentials := range []string{"", "not-json", `{"apiKey":""}`} {
		_, err := e.Execute(context.Background(), contract.ExecuteRequest{
			ActionID: "football_data.list_competitions", Credentials: credentials,
		})
		providertest.AssertRuntimeCode(t, err, "connection_credential_invalid")
	}
}
