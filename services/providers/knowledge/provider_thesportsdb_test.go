package knowledge

import (
	"context"
	"net/http"
	"strings"
	"testing"

	"app/services/contract"
	"app/services/providers/providertest"
)

const thesportsdbTestCredentials = `{"apiKey":"sportsdb-secret"}`

func newTheSportsDBTestExecutor(t *testing.T, handler http.HandlerFunc) *thesportsdbExecutor {
	t.Helper()

	server := providertest.NewProviderTestServer(t, handler)
	executor := NewTheSportsDBExecutor()
	executor.client, executor.baseURL = server.Client(), server.URL
	return executor
}

func TestTheSportsDBActions(t *testing.T) {
	t.Parallel()

	cases := []struct {
		action   string
		input    map[string]any
		wantPath string
		envelope string
	}{
		{action: "thesportsdb.search_entities", input: map[string]any{"entity": "team", "query": "Real Madrid"}, wantPath: "/search/team/Real_Madrid", envelope: "search"},
		{action: "thesportsdb.lookup_entity", input: map[string]any{"entity": "league", "id": "4328"}, wantPath: "/lookup/league/4328", envelope: "lookup"},
		{action: "thesportsdb.list_catalog", input: map[string]any{"catalog": "sports"}, wantPath: "/all/sports", envelope: "all"},
		{action: "thesportsdb.list_related", input: map[string]any{"collection": "seasons", "id": "4328"}, wantPath: "/list/seasons/4328", envelope: "list"},
		{action: "thesportsdb.get_schedule", input: map[string]any{"entity": "team", "id": "1337", "direction": "next"}, wantPath: "/schedule/next/team/1337", envelope: "schedule"},
		{action: "thesportsdb.get_team_season_schedule", input: map[string]any{"id": "1337"}, wantPath: "/schedule/full/team/1337", envelope: "schedule"},
		{action: "thesportsdb.get_league_season_schedule", input: map[string]any{"id": "4328", "season": "2025-2026"}, wantPath: "/schedule/league/4328/2025-2026", envelope: "schedule"},
		{action: "thesportsdb.get_livescores", wantPath: "/livescore/all", envelope: "livescore"},
	}

	for _, tc := range cases {
		t.Run(tc.action, func(t *testing.T) {
			t.Parallel()
			executor := newTheSportsDBTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
				if r.Method != http.MethodGet || r.URL.EscapedPath() != tc.wantPath {
					t.Errorf("request = %s %s, want GET %s", r.Method, r.URL.EscapedPath(), tc.wantPath)
				}
				if got := r.Header.Get("X-API-KEY"); got != "sportsdb-secret" {
					t.Errorf("X-API-KEY = %q", got)
				}
				_, _ = w.Write([]byte(`{"` + tc.envelope + `":[{"id":"1"}]}`))
			})
			out, err := executor.Execute(context.Background(), contract.ExecuteRequest{
				ActionID: tc.action, Credentials: thesportsdbTestCredentials, Input: tc.input,
			})
			if err != nil {
				t.Fatalf("Execute: %v", err)
			}
			record, ok := out.(map[string]any)
			if !ok {
				t.Fatalf("output = %T, want object", out)
			}
			if items, ok := record["items"].([]any); !ok || len(items) != 1 {
				t.Errorf("items = %v", record["items"])
			}
		})
	}
}

func TestTheSportsDBValidationAndErrors(t *testing.T) {
	t.Parallel()

	executor := newTheSportsDBTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusUnauthorized)
		_, _ = w.Write([]byte(`{"Message":"sportsdb-secret rejected"}`))
	})

	_, err := executor.Execute(context.Background(), contract.ExecuteRequest{ActionID: "thesportsdb.list_catalog", Credentials: "bad"})
	providertest.AssertRuntimeCode(t, err, contract.ErrCredentialInvalid.Code)

	_, err = executor.Execute(context.Background(), contract.ExecuteRequest{ActionID: "thesportsdb.lookup_entity", Credentials: thesportsdbTestCredentials})
	providertest.AssertRuntimeCode(t, err, contract.ErrInvalidInput.Code)

	_, err = executor.Execute(context.Background(), contract.ExecuteRequest{ActionID: "thesportsdb.list_catalog", Credentials: thesportsdbTestCredentials, Input: map[string]any{"catalog": "invalid"}})
	providertest.AssertRuntimeCode(t, err, contract.ErrInvalidInput.Code)

	_, err = executor.Execute(context.Background(), contract.ExecuteRequest{ActionID: "thesportsdb.list_catalog", Credentials: thesportsdbTestCredentials, Input: map[string]any{"catalog": "sports"}})
	providertest.AssertRuntimeCode(t, err, contract.ErrProviderRequest.Code)
	if !strings.Contains(err.Error(), "[REDACTED]") || strings.Contains(err.Error(), "sportsdb-secret") {
		t.Fatalf("secret leaked: %v", err)
	}

	_, err = executor.Execute(context.Background(), contract.ExecuteRequest{ActionID: "thesportsdb.unknown", Credentials: thesportsdbTestCredentials})
	providertest.AssertRuntimeCode(t, err, contract.ErrActionNotFound.Code)
}
