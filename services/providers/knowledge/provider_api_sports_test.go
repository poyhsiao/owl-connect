package knowledge

import (
	"context"
	"io"
	"net/http"
	"net/url"
	"testing"

	"app/services/contract"
	"app/services/providers/providertest"
)

const apiSportsTestCredentials = `{"apiKey":"test-key"}`

func newApiSportsTestExecutor(t *testing.T, handler http.HandlerFunc) *apiSportsExecutor {
	t.Helper()

	server := providertest.NewProviderTestServer(t, handler)
	executor := NewApiSportsExecutor()
	executor.client, executor.baseURL = server.Client(), server.URL

	return executor
}

func apiSportsTestHandler(t *testing.T, queries map[string]url.Values) http.HandlerFunc {
	t.Helper()

	return func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("x-apisports-key") != "test-key" {
			t.Errorf("x-apisports-key = %q", r.Header.Get("x-apisports-key"))
		}
		queries[r.URL.Path] = r.URL.Query()
		switch r.URL.Path {
		case "/leagues":
			_, _ = io.WriteString(w, `{"results":1,"paging":{"current":1,"total":1},"response":[{"league":{"id":39,"name":"Premier League","type":"League","logo":"l"},"country":{"name":"England","code":"GB"},"seasons":[{"year":2024,"current":true,"coverage":{"standings":true,"fixtures":{"events":true}}}]}]}`)
		case "/teams":
			_, _ = io.WriteString(w, `{"results":1,"paging":{"current":1,"total":1},"response":[{"team":{"id":1,"name":"A","code":"A","country":"X","national":false,"logo":"l"},"venue":{"id":2,"name":"V","city":"C"}}]}`)
		case "/players/profiles":
			_, _ = io.WriteString(w, `{"results":1,"paging":{"current":1,"total":1},"response":[{"player":{"id":3,"name":"P","firstname":"F","lastname":"L","age":20,"nationality":"N","position":"M","number":8,"photo":"p"}}]}`)
		case "/fixtures":
			_, _ = io.WriteString(w, `{"results":1,"paging":{"current":1,"total":1},"response":[{"fixture":{"id":10,"date":"2024-01-01","timestamp":1,"status":{"short":"FT","long":"Full","elapsed":90}},"league":{"id":39,"name":"PL","country":"England","season":2024,"round":"R"},"teams":{"home":{"id":1,"name":"A","logo":"l","winner":true},"away":{"id":2,"name":"B","logo":"l","winner":false}},"goals":{"home":2,"away":1},"score":{"halftime":{"home":1,"away":0},"fulltime":{"home":2,"away":1},"extratime":{"home":null,"away":null},"penalty":{"home":null,"away":null}}}]}`)
		case "/standings":
			_, _ = io.WriteString(w, `{"results":1,"paging":{"current":1,"total":1},"response":[{"league":{"id":39,"name":"PL","country":"England","season":2024,"standings":[[{"rank":1,"team":{"id":1,"name":"A","logo":"l"},"points":3,"goalsDiff":2,"group":"G","form":"W","status":"same","description":"d","all":{"played":1,"win":1,"draw":0,"lose":0,"goals":{"for":2,"against":0}},"home":{"played":1,"win":1,"draw":0,"lose":0,"goals":{"for":2,"against":0}},"away":{"played":0,"win":0,"draw":0,"lose":0,"goals":{"for":0,"against":0}},"update":"2024"}]]}}]}`)
		case "/fixtures/events":
			_, _ = io.WriteString(w, `{"results":1,"paging":{"current":1,"total":1},"response":[{"time":{"elapsed":10,"extra":null},"team":{"id":1,"name":"A","logo":"l"},"player":{"id":5,"name":"P"},"assist":{"id":6,"name":"Q"},"type":"Goal","detail":"Normal","comments":null}]}`)
		case "/fixtures/lineups":
			_, _ = io.WriteString(w, `{"results":1,"paging":{"current":1,"total":1},"response":[{"team":{"id":1,"name":"A","logo":"l"},"formation":"4-3-3","startXI":[{"player":{"id":5,"name":"P","number":8,"pos":"M","grid":"1:1"}}],"substitutes":[],"coach":{"id":9,"name":"C","photo":"p"}}]}`)
		case "/fixtures/statistics":
			_, _ = io.WriteString(w, `{"results":1,"paging":{"current":1,"total":1},"response":[{"team":{"id":1,"name":"A","logo":"l"},"statistics":[{"type":"Shots","value":10}],"statistics_1h":[],"statistics_2h":[]}]}`)
		case "/teams/statistics":
			_, _ = io.WriteString(w, `{"results":1,"paging":{"current":1,"total":1},"response":{"form":"WW","fixtures":{"played":2}}}`)
		case "/players/squads":
			_, _ = io.WriteString(w, `{"results":1,"paging":{"current":1,"total":1},"response":[{"team":{"id":1},"players":[{"id":5,"name":"P","age":20,"number":8,"position":"M","photo":"p"}]}]}`)
		case "/players", "/players/topscorers":
			_, _ = io.WriteString(w, `{"results":1,"paging":{"current":1,"total":1},"response":[{"player":{"id":5,"name":"P"},"statistics":[{"games":{"minutes":90}}]}]}`)
		case "/injuries":
			_, _ = io.WriteString(w, `{"results":1,"paging":{"current":1,"total":1},"response":[{"player":{"id":5,"name":"P","photo":"p","reason":"Injury","type":"Knock"},"team":{"id":1,"name":"A","logo":"l"},"fixture":{"id":10,"date":"2024"}}]}`)
		case "/predictions":
			_, _ = io.WriteString(w, `{"results":1,"paging":{"current":1,"total":1},"response":[{"predictions":{"winner":{"id":1}},"league":{"id":39}}]}`)
		default:
			t.Errorf("unexpected path %s", r.URL.Path)
			w.WriteHeader(http.StatusNotFound)
		}
	}
}

func TestApiSportsActions(t *testing.T) {
	t.Parallel()

	queries := map[string]url.Values{}
	executor := newApiSportsTestExecutor(t, apiSportsTestHandler(t, queries))

	cases := []struct {
		action string
		input  map[string]any
		field  string
	}{
		{"api_sports.football_list_leagues", map[string]any{"id": float64(39), "season": float64(2024)}, "leagues"},
		{"api_sports.football_list_teams", map[string]any{"league": float64(39)}, "teams"},
		{"api_sports.football_list_players_profiles", map[string]any{"player": float64(3), "page": float64(1)}, "players"},
		{"api_sports.football_list_fixtures", map[string]any{"league": float64(39), "ids": []any{float64(1), float64(2)}, "status": []any{"NS", "FT"}, "live": []any{float64(1)}}, "fixtures"},
		{"api_sports.football_get_standings", map[string]any{"league": float64(39), "season": float64(2024)}, "tables"},
		{"api_sports.football_get_fixture_events", map[string]any{"fixture": float64(10)}, "events"},
		{"api_sports.football_get_fixture_lineups", map[string]any{"fixture": float64(10)}, "lineups"},
		{"api_sports.football_get_fixture_statistics", map[string]any{"fixture": float64(10), "half": true}, "statistics"},
		{"api_sports.football_get_team_statistics", map[string]any{"league": float64(39), "season": float64(2024), "team": float64(1)}, "teamStatistics"},
		{"api_sports.football_list_team_squad", map[string]any{"team": float64(1)}, "squad"},
		{"api_sports.football_list_players_statistics", map[string]any{"team": float64(1), "season": float64(2024)}, "players"},
		{"api_sports.football_list_top_scorers", map[string]any{"league": float64(39), "season": float64(2024)}, "players"},
		{"api_sports.football_list_injuries", map[string]any{"league": float64(39), "season": float64(2024)}, "injuries"},
		{"api_sports.football_get_predictions", map[string]any{"fixture": float64(10)}, "prediction"},
	}
	for _, testCase := range cases {
		out, err := executor.Execute(context.Background(), contract.ExecuteRequest{
			ActionID:    testCase.action,
			Credentials: apiSportsTestCredentials,
			Input:       testCase.input,
		})
		if err != nil {
			t.Fatalf("%s: %v", testCase.action, err)
		}
		result, ok := out.(map[string]any)
		if !ok || result[testCase.field] == nil {
			t.Fatalf("%s output = %#v", testCase.action, out)
		}
	}

	fixtureQuery := queries["/fixtures"]
	if fixtureQuery.Get("ids") != "1-2" || fixtureQuery.Get("status") != "NS-FT" || fixtureQuery.Get("live") != "1" {
		t.Fatalf("fixtures query = %v", fixtureQuery)
	}
	if queries["/leagues"].Get("id") != "39" || queries["/leagues"].Get("season") != "2024" {
		t.Fatalf("leagues query = %v", queries["/leagues"])
	}
	if queries["/fixtures/statistics"].Get("half") != "true" {
		t.Fatalf("statistics query = %v", queries["/fixtures/statistics"])
	}
}

func TestApiSportsMapping(t *testing.T) {
	t.Parallel()

	executor := newApiSportsTestExecutor(t, apiSportsTestHandler(t, map[string]url.Values{}))
	ctx := context.Background()

	out, err := executor.Execute(ctx, contract.ExecuteRequest{
		ActionID:    "api_sports.football_list_leagues",
		Credentials: apiSportsTestCredentials,
		Input:       map[string]any{"id": float64(39)},
	})
	if err != nil {
		t.Fatalf("leagues: %v", err)
	}
	league := out.(map[string]any)["leagues"].([]any)[0].(map[string]any)
	if league["leagueId"] != float64(39) || league["name"] != "Premier League" || league["currentSeason"] != float64(2024) {
		t.Fatalf("league = %#v", league)
	}
	coverage := league["coverage"].(map[string]any)
	if coverage["standings"] != true || coverage["events"] != true {
		t.Fatalf("coverage = %#v", coverage)
	}
	if _, ok := coverage["odds"]; ok {
		t.Fatalf("absent coverage should be omitted: %#v", coverage)
	}

	out, err = executor.Execute(ctx, contract.ExecuteRequest{
		ActionID:    "api_sports.football_list_fixtures",
		Credentials: apiSportsTestCredentials,
		Input:       map[string]any{"league": float64(39)},
	})
	if err != nil {
		t.Fatalf("fixtures: %v", err)
	}
	fixture := out.(map[string]any)["fixtures"].([]any)[0].(map[string]any)
	if fixture["fixtureId"] != float64(10) || fixture["date"] != "2024-01-01" {
		t.Fatalf("fixture = %#v", fixture)
	}
	if goals := fixture["goals"].(map[string]any); goals["home"] != float64(2) || goals["away"] != float64(1) {
		t.Fatalf("goals = %#v", goals)
	}
	if teams := fixture["teams"].(map[string]any); teams["home"].(map[string]any)["winner"] != true {
		t.Fatalf("teams = %#v", teams)
	}

	out, err = executor.Execute(ctx, contract.ExecuteRequest{
		ActionID:    "api_sports.football_get_standings",
		Credentials: apiSportsTestCredentials,
		Input:       map[string]any{"league": float64(39), "season": float64(2024)},
	})
	if err != nil {
		t.Fatalf("standings: %v", err)
	}
	tables := out.(map[string]any)["tables"].([]any)
	row := tables[0].([]any)[0].(map[string]any)
	if row["rank"] != float64(1) || row["all"].(map[string]any)["goalsFor"] != float64(2) {
		t.Fatalf("row = %#v", row)
	}

	out, err = executor.Execute(ctx, contract.ExecuteRequest{
		ActionID:    "api_sports.football_list_injuries",
		Credentials: apiSportsTestCredentials,
		Input:       map[string]any{"team": float64(1), "season": float64(2024)},
	})
	if err != nil {
		t.Fatalf("injuries: %v", err)
	}
	injury := out.(map[string]any)["injuries"].([]any)[0].(map[string]any)
	if injury["reason"] != "Injury" || injury["type"] != "Knock" {
		t.Fatalf("injury = %#v", injury)
	}
}

func TestApiSportsInputErrors(t *testing.T) {
	t.Parallel()

	executor := newApiSportsTestExecutor(t, func(http.ResponseWriter, *http.Request) {
		t.Error("the upstream must not be called")
	})
	requests := []contract.ExecuteRequest{
		{ActionID: "api_sports.football_list_teams"},
		{ActionID: "api_sports.football_list_fixtures"},
		{ActionID: "api_sports.football_get_standings", Input: map[string]any{"season": float64(2024)}},
		{ActionID: "api_sports.football_list_players_statistics"},
		{ActionID: "api_sports.football_list_players_statistics", Input: map[string]any{"search": "name"}},
		{ActionID: "api_sports.football_list_players_statistics", Input: map[string]any{"team": float64(1)}},
		{ActionID: "api_sports.football_list_injuries"},
		{ActionID: "api_sports.football_list_injuries", Input: map[string]any{"league": float64(39)}},
	}
	for _, request := range requests {
		request.Credentials = apiSportsTestCredentials
		_, err := executor.Execute(context.Background(), request)
		providertest.AssertRuntimeCode(t, err, "invalid_input")
		if err == nil {
			t.Fatalf("%s: expected an error", request.ActionID)
		}
	}

	_, err := executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID:    "api_sports.unknown",
		Credentials: apiSportsTestCredentials,
	})
	providertest.AssertRuntimeCode(t, err, "action_not_found")
}

func TestApiSportsUpstreamErrors(t *testing.T) {
	t.Parallel()

	status := http.StatusOK
	body := ""
	executor := newApiSportsTestExecutor(t, func(w http.ResponseWriter, _ *http.Request) {
		w.WriteHeader(status)
		_, _ = io.WriteString(w, body)
	})
	run := func() error {
		_, err := executor.Execute(context.Background(), contract.ExecuteRequest{
			ActionID:    "api_sports.football_list_leagues",
			Credentials: apiSportsTestCredentials,
		})
		return err
	}

	status, body = http.StatusTooManyRequests, `{"errors":{"rateLimit":"Too many requests"}}`
	providertest.AssertRuntimeCode(t, run(), "rate_limited")

	status, body = http.StatusOK, `{"errors":{"rateLimit":"Too many requests"}}`
	providertest.AssertRuntimeCode(t, run(), "rate_limited")

	status, body = http.StatusUnauthorized, `{"errors":{"token":"Invalid key"}}`
	providertest.AssertRuntimeCode(t, run(), "provider_error")

	status, body = http.StatusOK, `{"errors":{"token":"Invalid key"}}`
	providertest.AssertRuntimeCode(t, run(), "provider_error")

	status, body = http.StatusBadRequest, `{"errors":{"param":"bad"}}`
	providertest.AssertRuntimeCode(t, run(), "invalid_input")

	status, body = http.StatusInternalServerError, `{"message":"boom"}`
	providertest.AssertRuntimeCode(t, run(), "provider_error")

	status, body = http.StatusOK, `{"errors":{"plan":"Upgrade required"}}`
	providertest.AssertRuntimeCode(t, run(), "provider_error")

	status, body = http.StatusOK, `not json`
	providertest.AssertRuntimeCode(t, run(), "provider_error")
}

func TestApiSportsCredentialErrors(t *testing.T) {
	t.Parallel()

	executor := newApiSportsTestExecutor(t, func(http.ResponseWriter, *http.Request) {})
	for name, credentials := range map[string]string{
		"missing":   "",
		"bad json":  "not-json",
		"blank key": `{"apiKey":"  "}`,
	} {
		_, err := executor.Execute(context.Background(), contract.ExecuteRequest{
			ActionID:    "api_sports.football_list_leagues",
			Credentials: credentials,
		})
		providertest.AssertRuntimeCode(t, err, "connection_credential_invalid")
		if err == nil {
			t.Fatalf("%s: expected an error", name)
		}
	}
}
