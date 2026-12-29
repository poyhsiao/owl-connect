package knowledge

import (
	"context"
	"net/http"
	"strings"
	"testing"

	"app/services/contract"
	"app/services/providers/providertest"
)

const qiuxiaoceTestCredentials = `{"apiKey":"qiuxiaoce-secret"}`

func newQiuxiaoceTestExecutor(t *testing.T, handler http.HandlerFunc) *qiuxiaoceExecutor {
	t.Helper()
	server := providertest.NewProviderTestServer(t, handler)
	executor := NewQiuxiaoceExecutor()
	executor.client, executor.baseURL = server.Client(), server.URL
	return executor
}

func TestQiuxiaoceActions(t *testing.T) {
	t.Parallel()

	cases := []struct {
		action   string
		input    map[string]any
		wantPath string
		wantID   string
	}{
		{action: "qiuxiaoce.get_quota", wantPath: "/quota"},
		{action: "qiuxiaoce.get_daily_digest", wantPath: "/today/digest"},
		{action: "qiuxiaoce.list_fixtures", input: map[string]any{"league_id": 5}, wantPath: "/fixtures", wantID: "5"},
		{action: "qiuxiaoce.get_fixture", input: map[string]any{"id": "f/1"}, wantPath: "/fixtures/f%2F1"},
		{action: "qiuxiaoce.get_fixture_stats", input: map[string]any{"id": 7}, wantPath: "/fixtures/7/stats"},
		{action: "qiuxiaoce.get_fixture_events", input: map[string]any{"id": 7}, wantPath: "/fixtures/7/events"},
		{action: "qiuxiaoce.get_fixture_lineups", input: map[string]any{"id": 7}, wantPath: "/fixtures/7/lineups"},
		{action: "qiuxiaoce.get_fixture_players", input: map[string]any{"id": 7}, wantPath: "/fixtures/7/players"},
		{action: "qiuxiaoce.search_teams", input: map[string]any{"search": "foo"}, wantPath: "/teams"},
		{action: "qiuxiaoce.get_team", input: map[string]any{"id": 3}, wantPath: "/teams/3"},
		{action: "qiuxiaoce.list_leagues", wantPath: "/leagues"},
		{action: "qiuxiaoce.get_league", input: map[string]any{"id": 2}, wantPath: "/leagues/2"},
		{action: "qiuxiaoce.get_standings", input: map[string]any{"league_id": 2}, wantPath: "/standings"},
		{action: "qiuxiaoce.list_league_fixtures", input: map[string]any{"id": 2}, wantPath: "/leagues/2/fixtures"},
		{action: "qiuxiaoce.list_league_teams", input: map[string]any{"id": 2}, wantPath: "/leagues/2/teams"},
		{action: "qiuxiaoce.list_league_top_scorers", input: map[string]any{"id": 2}, wantPath: "/leagues/2/topscorers"},
		{action: "qiuxiaoce.list_league_top_assists", input: map[string]any{"id": 2}, wantPath: "/leagues/2/topassists"},
		{action: "qiuxiaoce.list_league_seasons", input: map[string]any{"id": 2}, wantPath: "/leagues/2/seasons"},
	}

	for _, tc := range cases {
		t.Run(tc.action, func(t *testing.T) {
			t.Parallel()
			executor := newQiuxiaoceTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
				if r.Method != http.MethodGet || r.URL.EscapedPath() != tc.wantPath {
					t.Errorf("request = %s %s, want GET %s", r.Method, r.URL.EscapedPath(), tc.wantPath)
				}
				if got := r.Header.Get("X-API-Key"); got != "qiuxiaoce-secret" {
					t.Errorf("X-API-Key = %q", got)
				}
				if tc.wantID != "" && r.URL.Query().Get("league_id") != tc.wantID {
					t.Errorf("league_id = %q, want %q", r.URL.Query().Get("league_id"), tc.wantID)
				}
				_, _ = w.Write([]byte(`{"success":true,"data":[{"id":1}]}`))
			})
			out, err := executor.Execute(context.Background(), contract.ExecuteRequest{
				ActionID: tc.action, Credentials: qiuxiaoceTestCredentials, Input: tc.input,
			})
			if err != nil {
				t.Fatalf("Execute: %v", err)
			}
			if _, ok := out.(map[string]any); !ok {
				t.Fatalf("output = %T, want object", out)
			}
		})
	}
}

func TestQiuxiaoceValidationAndErrors(t *testing.T) {
	t.Parallel()

	executor := newQiuxiaoceTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		_, _ = w.Write([]byte(`{"success":false,"code":"AUTH","message":"qiuxiaoce-secret invalid"}`))
	})

	_, err := executor.Execute(context.Background(), contract.ExecuteRequest{ActionID: "qiuxiaoce.get_quota", Credentials: `bad`})
	providertest.AssertRuntimeCode(t, err, contract.ErrCredentialInvalid.Code)

	_, err = executor.Execute(context.Background(), contract.ExecuteRequest{ActionID: "qiuxiaoce.get_fixture", Credentials: qiuxiaoceTestCredentials})
	providertest.AssertRuntimeCode(t, err, contract.ErrInvalidInput.Code)

	_, err = executor.Execute(context.Background(), contract.ExecuteRequest{ActionID: "qiuxiaoce.get_quota", Credentials: qiuxiaoceTestCredentials})
	providertest.RequireRuntimeStatus(t, err, "provider_error", http.StatusBadGateway)
	if !strings.Contains(err.Error(), "[REDACTED]") || strings.Contains(err.Error(), "qiuxiaoce-secret") {
		t.Fatalf("secret leaked: %v", err)
	}

	_, err = executor.Execute(context.Background(), contract.ExecuteRequest{ActionID: "qiuxiaoce.unknown", Credentials: qiuxiaoceTestCredentials})
	providertest.AssertRuntimeCode(t, err, contract.ErrActionNotFound.Code)

	limited := newQiuxiaoceTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusTooManyRequests)
		_, _ = w.Write([]byte(`{"message":"slow down"}`))
	})
	_, err = limited.Execute(context.Background(), contract.ExecuteRequest{ActionID: "qiuxiaoce.get_quota", Credentials: qiuxiaoceTestCredentials})
	providertest.RequireRuntimeStatus(t, err, "rate_limited", http.StatusTooManyRequests)
}
