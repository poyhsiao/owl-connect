package knowledge

import (
	"context"
	"encoding/json"
	"math"
	"net/http"
	"net/url"
	"strconv"
	"strings"

	"app/services/contract"
	"app/services/providers"
)

const apiSportsBaseURL = "https://v3.football.api-sports.io"

// apiSportsExecutor implements the API-SPORTS football actions.
type apiSportsExecutor struct {
	client  *http.Client
	baseURL string
}

func NewApiSportsExecutor() *apiSportsExecutor {
	return &apiSportsExecutor{client: http.DefaultClient, baseURL: apiSportsBaseURL}
}

func (e *apiSportsExecutor) Execute(ctx context.Context, req contract.ExecuteRequest) (any, error) {
	switch req.ActionID {
	case "api_sports.football_list_leagues":
		query := url.Values{}
		for _, key := range []string{"id", "season", "team", "last"} {
			apiSportsSetInt(query, key, req.Input[key])
		}
		for _, key := range []string{"name", "country", "code", "type", "search"} {
			apiSportsSetString(query, key, req.Input[key])
		}
		apiSportsSetBool(query, "current", req.Input["current"])
		payload, err := e.request(ctx, req.Credentials, "/leagues", query)
		if err != nil {
			return nil, err
		}
		return map[string]any{
			"leagues":    apiSportsMapArray(payload["response"], apiSportsMapLeagueSummary),
			"pagination": apiSportsPagination(payload),
		}, nil
	case "api_sports.football_list_teams":
		if err := apiSportsRequireAny(req.Input, "id", "name", "league", "season", "country", "code", "venue", "search"); err != nil {
			return nil, err
		}
		query := url.Values{}
		for _, key := range []string{"id", "league", "season", "venue"} {
			apiSportsSetInt(query, key, req.Input[key])
		}
		for _, key := range []string{"name", "country", "code", "search"} {
			apiSportsSetString(query, key, req.Input[key])
		}
		payload, err := e.request(ctx, req.Credentials, "/teams", query)
		if err != nil {
			return nil, err
		}
		return map[string]any{
			"teams":      apiSportsMapArray(payload["response"], apiSportsMapTeamSummary),
			"pagination": apiSportsPagination(payload),
		}, nil
	case "api_sports.football_list_players_profiles":
		query := url.Values{}
		apiSportsSetInt(query, "player", req.Input["player"])
		apiSportsSetInt(query, "page", req.Input["page"])
		apiSportsSetString(query, "search", req.Input["search"])
		payload, err := e.request(ctx, req.Credentials, "/players/profiles", query)
		if err != nil {
			return nil, err
		}
		return map[string]any{
			"players":    apiSportsMapArray(payload["response"], apiSportsMapPlayerProfileResult),
			"pagination": apiSportsPagination(payload),
		}, nil
	case "api_sports.football_list_fixtures":
		if err := apiSportsRequireAny(
			req.Input,
			"id", "ids", "live", "date", "league", "team", "last", "next", "venue", "from", "to",
		); err != nil {
			return nil, err
		}
		query := url.Values{}
		for _, key := range []string{"id", "league", "season", "team", "last", "next", "venue"} {
			apiSportsSetInt(query, key, req.Input[key])
		}
		for _, key := range []string{"date", "from", "to", "round", "timezone"} {
			apiSportsSetString(query, key, req.Input[key])
		}
		apiSportsSetIntArray(query, "ids", req.Input["ids"])
		apiSportsSetStringArray(query, "status", req.Input["status"])
		if live := req.Input["live"]; live != nil {
			if text, ok := live.(string); ok && text == "all" {
				query.Set("live", "all")
			} else {
				apiSportsSetIntArray(query, "live", live)
			}
		}
		payload, err := e.request(ctx, req.Credentials, "/fixtures", query)
		if err != nil {
			return nil, err
		}
		return map[string]any{
			"fixtures":   apiSportsMapArray(payload["response"], apiSportsMapFixture),
			"pagination": apiSportsPagination(payload),
		}, nil
	case "api_sports.football_get_standings":
		if err := apiSportsRequireAny(req.Input, "league", "team"); err != nil {
			return nil, contract.Errorf(contract.ErrInvalidInput, "league or team provides at least one.")
		}
		query := url.Values{}
		for _, key := range []string{"league", "team", "season"} {
			apiSportsSetInt(query, key, req.Input[key])
		}
		payload, err := e.request(ctx, req.Credentials, "/standings", query)
		if err != nil {
			return nil, err
		}
		first := apiSportsFirstObject(payload)
		league := apiSportsMap(first["league"])
		tables := []any{}
		if standings, ok := league["standings"].([]any); ok {
			for _, table := range standings {
				rows := []any{}
				for _, row := range apiSportsObjectArray(table) {
					rows = append(rows, apiSportsMapStandingRow(row))
				}
				tables = append(tables, rows)
			}
		}
		return map[string]any{
			"league": apiSportsMapFixtureLeagueSummary(league),
			"tables": tables,
		}, nil
	case "api_sports.football_get_fixture_events":
		query := url.Values{}
		for _, key := range []string{"fixture", "team", "player"} {
			apiSportsSetInt(query, key, req.Input[key])
		}
		apiSportsSetString(query, "type", req.Input["type"])
		payload, err := e.request(ctx, req.Credentials, "/fixtures/events", query)
		if err != nil {
			return nil, err
		}
		return map[string]any{"events": apiSportsMapArray(payload["response"], apiSportsMapEvent)}, nil
	case "api_sports.football_get_fixture_lineups":
		query := url.Values{}
		for _, key := range []string{"fixture", "team", "player"} {
			apiSportsSetInt(query, key, req.Input[key])
		}
		apiSportsSetString(query, "type", req.Input["type"])
		payload, err := e.request(ctx, req.Credentials, "/fixtures/lineups", query)
		if err != nil {
			return nil, err
		}
		return map[string]any{"lineups": apiSportsMapArray(payload["response"], apiSportsMapLineup)}, nil
	case "api_sports.football_get_fixture_statistics":
		query := url.Values{}
		apiSportsSetInt(query, "fixture", req.Input["fixture"])
		apiSportsSetInt(query, "team", req.Input["team"])
		apiSportsSetString(query, "type", req.Input["type"])
		apiSportsSetBool(query, "half", req.Input["half"])
		payload, err := e.request(ctx, req.Credentials, "/fixtures/statistics", query)
		if err != nil {
			return nil, err
		}
		return map[string]any{"statistics": apiSportsMapArray(payload["response"], apiSportsMapFixtureStatistics)}, nil
	case "api_sports.football_get_team_statistics":
		query := url.Values{}
		for _, key := range []string{"league", "season", "team"} {
			apiSportsSetInt(query, key, req.Input[key])
		}
		apiSportsSetString(query, "date", req.Input["date"])
		payload, err := e.request(ctx, req.Credentials, "/teams/statistics", query)
		if err != nil {
			return nil, err
		}
		statistics := apiSportsMap(payload["response"])
		if statistics == nil {
			statistics = map[string]any{}
		}
		return map[string]any{"teamStatistics": statistics}, nil
	case "api_sports.football_list_team_squad":
		query := url.Values{}
		apiSportsSetInt(query, "team", req.Input["team"])
		payload, err := e.request(ctx, req.Credentials, "/players/squads", query)
		if err != nil {
			return nil, err
		}
		first := apiSportsFirstObject(payload)
		squad := []any{}
		for _, player := range apiSportsObjectArray(first["players"]) {
			squad = append(squad, apiSportsMapSquadPlayer(player))
		}
		return map[string]any{"squad": squad}, nil
	case "api_sports.football_list_players_statistics":
		if err := apiSportsValidatePlayersStatistics(req.Input); err != nil {
			return nil, err
		}
		query := url.Values{}
		for _, key := range []string{"id", "team", "league", "season", "page"} {
			apiSportsSetInt(query, key, req.Input[key])
		}
		apiSportsSetString(query, "search", req.Input["search"])
		payload, err := e.request(ctx, req.Credentials, "/players", query)
		if err != nil {
			return nil, err
		}
		return map[string]any{
			"players":    apiSportsMapArray(payload["response"], apiSportsMapPlayerStatisticsResult),
			"pagination": apiSportsPagination(payload),
		}, nil
	case "api_sports.football_list_top_scorers":
		query := url.Values{}
		apiSportsSetInt(query, "league", req.Input["league"])
		apiSportsSetInt(query, "season", req.Input["season"])
		payload, err := e.request(ctx, req.Credentials, "/players/topscorers", query)
		if err != nil {
			return nil, err
		}
		return map[string]any{"players": apiSportsMapArray(payload["response"], apiSportsMapPlayerStatisticsResult)}, nil
	case "api_sports.football_list_injuries":
		if err := apiSportsValidateInjuries(req.Input); err != nil {
			return nil, err
		}
		query := url.Values{}
		for _, key := range []string{"league", "season", "fixture", "team", "player"} {
			apiSportsSetInt(query, key, req.Input[key])
		}
		apiSportsSetString(query, "date", req.Input["date"])
		apiSportsSetString(query, "timezone", req.Input["timezone"])
		apiSportsSetIntArray(query, "ids", req.Input["ids"])
		payload, err := e.request(ctx, req.Credentials, "/injuries", query)
		if err != nil {
			return nil, err
		}
		return map[string]any{
			"injuries":   apiSportsMapArray(payload["response"], apiSportsMapInjury),
			"pagination": apiSportsPagination(payload),
		}, nil
	case "api_sports.football_get_predictions":
		query := url.Values{}
		apiSportsSetInt(query, "fixture", req.Input["fixture"])
		payload, err := e.request(ctx, req.Credentials, "/predictions", query)
		if err != nil {
			return nil, err
		}
		prediction := apiSportsFirstObject(payload)
		if prediction == nil {
			prediction = map[string]any{}
		}
		return map[string]any{"prediction": prediction}, nil
	default:
		return nil, contract.Errorf(contract.ErrActionNotFound, "Action %s is not supported.", req.ActionID)
	}
}

func (e *apiSportsExecutor) request(
	ctx context.Context,
	credentials, path string,
	query url.Values,
) (map[string]any, error) {
	auth, apiKey, err := providers.ResolveAPIKeySecret(
		credentials,
		"API-SPORTS",
		providers.APIKeyHeader("x-apisports-key", ""),
	)
	if err != nil {
		return nil, err
	}
	target := e.baseURL + path
	if encoded := query.Encode(); encoded != "" {
		target += "?" + encoded
	}

	raw, status, err := providers.DoProviderCall(ctx, e.client, providers.ProviderCall{
		Method:  http.MethodGet,
		URL:     target,
		Headers: map[string]string{auth.HeaderName: auth.HeaderValue, "accept": "application/json"},
	})
	if err != nil {
		return nil, providers.ProviderRedactError(err, apiKey)
	}

	payload, parseErr := providers.ProviderJSONObject(raw, "API-SPORTS response")
	if parseErr != nil {
		return nil, contract.Errorf(contract.ErrProviderRequest, "API-SPORTS returned invalid JSON.")
	}
	if status < 200 || status >= 300 || apiSportsHasErrors(payload) {
		return nil, apiSportsStatusError(status, payload)
	}

	return payload, nil
}

func apiSportsStatusError(status int, payload map[string]any) error {
	message := apiSportsErrorMessage(status, payload)
	errorsObject := apiSportsMap(payload["errors"])
	if status == http.StatusTooManyRequests || errorsObject["rateLimit"] != nil {
		return providers.ProviderStatusError(http.StatusTooManyRequests, message)
	}
	if status == http.StatusUnauthorized || status == http.StatusForbidden ||
		errorsObject["token"] != nil || errorsObject["auth"] != nil {
		return providers.ProviderStatusError(status, message)
	}
	if errorsObject["plan"] != nil || errorsObject["subscription"] != nil {
		if status < 400 {
			status = http.StatusInternalServerError
		}
		return providers.ProviderStatusError(status, message)
	}
	if apiSportsHasErrors(payload) || (status >= 400 && status < 500) {
		return contract.Errorf(contract.ErrInvalidInput, "%s", message)
	}
	if status < 400 {
		status = http.StatusInternalServerError
	}

	return providers.ProviderStatusError(status, message)
}

func apiSportsErrorMessage(status int, payload map[string]any) string {
	if message, ok := payload["message"].(string); ok && strings.TrimSpace(message) != "" {
		return message
	}
	if errors, ok := payload["errors"].([]any); ok && len(errors) > 0 {
		parts := make([]string, 0, len(errors))
		for _, item := range errors {
			if text, ok := item.(string); ok {
				parts = append(parts, text)
			} else {
				encoded, _ := json.Marshal(item)
				parts = append(parts, string(encoded))
			}
		}
		return strings.Join(parts, "; ")
	}
	if errors := apiSportsMap(payload["errors"]); errors != nil {
		parts := make([]string, 0, len(errors))
		for _, key := range apiSportsSortedKeys(errors) {
			value := errors[key]
			rendered := ""
			switch typed := value.(type) {
			case string:
				rendered = typed
			case float64:
				rendered = strconv.FormatFloat(typed, 'f', -1, 64)
			case bool:
				rendered = strconv.FormatBool(typed)
			default:
				encoded, _ := json.Marshal(typed)
				rendered = string(encoded)
			}
			parts = append(parts, key+": "+rendered)
		}
		if len(parts) > 0 {
			return strings.Join(parts, "; ")
		}
	}

	return "api_sports request failed with " + strconv.Itoa(status)
}

// apiSportsSortedKeys keeps the joined error message deterministic.
func apiSportsSortedKeys(values map[string]any) []string {
	keys := make([]string, 0, len(values))
	for key := range values {
		keys = append(keys, key)
	}
	for i := 1; i < len(keys); i++ {
		for j := i; j > 0 && keys[j] < keys[j-1]; j-- {
			keys[j], keys[j-1] = keys[j-1], keys[j]
		}
	}

	return keys
}

func apiSportsHasErrors(payload map[string]any) bool {
	switch errors := payload["errors"].(type) {
	case []any:
		return len(errors) > 0
	case map[string]any:
		return len(errors) > 0
	default:
		return false
	}
}

func apiSportsPagination(payload map[string]any) map[string]any {
	paging := apiSportsMap(payload["paging"])
	current := any(float64(1))
	total := any(float64(1))
	if number, ok := paging["current"].(float64); ok {
		current = number
	}
	if number, ok := paging["total"].(float64); ok {
		total = number
	}
	results := any(float64(0))
	if number, ok := payload["results"].(float64); ok {
		results = number
	}

	return map[string]any{"current": current, "total": total, "results": results}
}

func apiSportsFirstObject(payload map[string]any) map[string]any {
	items, _ := payload["response"].([]any)
	for _, item := range items {
		if record, ok := item.(map[string]any); ok {
			return record
		}
	}

	return nil
}

func apiSportsMapArray(value any, mapItem func(map[string]any) map[string]any) []any {
	items := apiSportsObjectArray(value)
	out := make([]any, 0, len(items))
	for _, item := range items {
		out = append(out, mapItem(item))
	}

	return out
}

func apiSportsObjectArray(value any) []map[string]any {
	items, ok := value.([]any)
	if !ok {
		return nil
	}
	out := make([]map[string]any, 0, len(items))
	for _, item := range items {
		if record, ok := item.(map[string]any); ok {
			out = append(out, record)
		}
	}

	return out
}

func apiSportsMap(value any) map[string]any {
	record, _ := value.(map[string]any)

	return record
}

func apiSportsNumberOrNil(value any) any {
	switch number := value.(type) {
	case float64:
		return number
	case int:
		return number
	default:
		return nil
	}
}

func apiSportsNumberOrZero(value any) any {
	if number := apiSportsNumberOrNil(value); number != nil {
		return number
	}

	return float64(0)
}

func apiSportsStringOrNil(value any) any {
	if text, ok := value.(string); ok {
		return text
	}

	return nil
}

func apiSportsStringOrEmpty(value any) any {
	if text, ok := value.(string); ok {
		return text
	}

	return ""
}

func apiSportsBoolOrNil(value any) any {
	if flag, ok := value.(bool); ok {
		return flag
	}

	return nil
}

func apiSportsCompact(values map[string]any) map[string]any {
	for key, value := range values {
		if value == nil {
			delete(values, key)
		}
	}

	return values
}

func apiSportsMapLeagueSummary(item map[string]any) map[string]any {
	league := apiSportsMap(item["league"])
	country := apiSportsMap(item["country"])
	seasons := apiSportsObjectArray(item["seasons"])
	var selected map[string]any
	for _, season := range seasons {
		if current, ok := season["current"].(bool); ok && current {
			selected = season
			break
		}
	}
	if selected == nil && len(seasons) > 0 {
		selected = seasons[0]
	}
	coverage := apiSportsMap(selected["coverage"])
	fixtures := apiSportsMap(coverage["fixtures"])

	return map[string]any{
		"leagueId":      apiSportsNumberOrZero(league["id"]),
		"name":          apiSportsStringOrEmpty(league["name"]),
		"type":          apiSportsStringOrEmpty(league["type"]),
		"country":       apiSportsStringOrNil(country["name"]),
		"countryCode":   apiSportsStringOrNil(country["code"]),
		"logoUrl":       apiSportsStringOrNil(league["logo"]),
		"currentSeason": apiSportsNumberOrNil(selected["year"]),
		"coverage": apiSportsCompact(map[string]any{
			"standings":          apiSportsBoolOrNil(coverage["standings"]),
			"players":            apiSportsBoolOrNil(coverage["players"]),
			"topScorers":         apiSportsBoolOrNil(coverage["top_scorers"]),
			"predictions":        apiSportsBoolOrNil(coverage["predictions"]),
			"odds":               apiSportsBoolOrNil(coverage["odds"]),
			"events":             apiSportsBoolOrNil(fixtures["events"]),
			"lineups":            apiSportsBoolOrNil(fixtures["lineups"]),
			"statisticsFixtures": apiSportsBoolOrNil(fixtures["statistics_fixtures"]),
			"statisticsPlayers":  apiSportsBoolOrNil(fixtures["statistics_players"]),
			"injuries":           apiSportsBoolOrNil(coverage["injuries"]),
		}),
	}
}

func apiSportsMapTeamSummary(item map[string]any) map[string]any {
	team := apiSportsMap(item["team"])
	venue := apiSportsMap(item["venue"])
	var venueOutput any
	if venueID := apiSportsNumberOrNil(venue["id"]); venueID != nil && venueID != float64(0) {
		venueOutput = map[string]any{
			"venueId": venueID,
			"name":    apiSportsStringOrNil(venue["name"]),
			"city":    apiSportsStringOrNil(venue["city"]),
		}
	}

	return map[string]any{
		"teamId":   apiSportsNumberOrZero(team["id"]),
		"name":     apiSportsStringOrEmpty(team["name"]),
		"code":     apiSportsStringOrNil(team["code"]),
		"country":  apiSportsStringOrNil(team["country"]),
		"national": apiSportsBoolOrNil(team["national"]),
		"logoUrl":  apiSportsStringOrNil(team["logo"]),
		"venue":    venueOutput,
	}
}

func apiSportsMapPlayerProfileResult(item map[string]any) map[string]any {
	player := apiSportsMap(item["player"])
	if player == nil {
		player = item
	}

	return map[string]any{
		"playerId":    apiSportsNumberOrZero(player["id"]),
		"name":        apiSportsStringOrEmpty(player["name"]),
		"firstName":   apiSportsStringOrNil(player["firstname"]),
		"lastName":    apiSportsStringOrNil(player["lastname"]),
		"age":         apiSportsNumberOrNil(player["age"]),
		"nationality": apiSportsStringOrNil(player["nationality"]),
		"position":    apiSportsStringOrNil(player["position"]),
		"number":      apiSportsNumberOrNil(player["number"]),
		"photoUrl":    apiSportsStringOrNil(player["photo"]),
	}
}

func apiSportsMapPlayerSummary(player map[string]any) map[string]any {
	return map[string]any{
		"playerId":    apiSportsNumberOrZero(player["id"]),
		"name":        apiSportsStringOrEmpty(player["name"]),
		"firstName":   apiSportsStringOrNil(player["firstname"]),
		"lastName":    apiSportsStringOrNil(player["lastname"]),
		"age":         apiSportsNumberOrNil(player["age"]),
		"nationality": apiSportsStringOrNil(player["nationality"]),
		"photoUrl":    apiSportsStringOrNil(player["photo"]),
	}
}

func apiSportsMapFixture(item map[string]any) map[string]any {
	fixture := apiSportsMap(item["fixture"])
	league := apiSportsMap(item["league"])
	teams := apiSportsMap(item["teams"])
	goals := apiSportsMap(item["goals"])
	score := apiSportsMap(item["score"])
	status := apiSportsMap(fixture["status"])

	return map[string]any{
		"fixtureId": apiSportsNumberOrZero(fixture["id"]),
		"date":      apiSportsStringOrEmpty(fixture["date"]),
		"timestamp": apiSportsNumberOrZero(fixture["timestamp"]),
		"status": map[string]any{
			"short":   apiSportsStringOrNil(status["short"]),
			"long":    apiSportsStringOrNil(status["long"]),
			"elapsed": apiSportsNumberOrNil(status["elapsed"]),
		},
		"league": apiSportsMapFixtureLeagueSummary(league),
		"teams": map[string]any{
			"home": apiSportsMapFixtureTeam(apiSportsMap(teams["home"])),
			"away": apiSportsMapFixtureTeam(apiSportsMap(teams["away"])),
		},
		"goals": map[string]any{
			"home": apiSportsNumberOrNil(goals["home"]),
			"away": apiSportsNumberOrNil(goals["away"]),
		},
		"score": map[string]any{
			"halftime":  apiSportsMapFixtureScore(apiSportsMap(score["halftime"])),
			"fulltime":  apiSportsMapFixtureScore(apiSportsMap(score["fulltime"])),
			"extratime": apiSportsMapFixtureScore(apiSportsMap(score["extratime"])),
			"penalty":   apiSportsMapFixtureScore(apiSportsMap(score["penalty"])),
		},
	}
}

func apiSportsMapFixtureLeagueSummary(league map[string]any) map[string]any {
	return map[string]any{
		"leagueId": apiSportsNumberOrZero(league["id"]),
		"name":     apiSportsStringOrEmpty(league["name"]),
		"country":  apiSportsStringOrNil(league["country"]),
		"season":   apiSportsNumberOrZero(league["season"]),
		"round":    apiSportsStringOrNil(league["round"]),
	}
}

func apiSportsMapFixtureTeam(team map[string]any) map[string]any {
	return map[string]any{
		"teamId":  apiSportsNumberOrZero(team["id"]),
		"name":    apiSportsStringOrEmpty(team["name"]),
		"logoUrl": apiSportsStringOrNil(team["logo"]),
		"winner":  apiSportsBoolOrNil(team["winner"]),
	}
}

func apiSportsMapFixtureScore(score map[string]any) map[string]any {
	return map[string]any{
		"home": apiSportsNumberOrNil(score["home"]),
		"away": apiSportsNumberOrNil(score["away"]),
	}
}

func apiSportsMapStandingRow(item map[string]any) map[string]any {
	team := apiSportsMap(item["team"])

	return map[string]any{
		"rank": apiSportsNumberOrZero(item["rank"]),
		"team": map[string]any{
			"teamId":  apiSportsNumberOrZero(team["id"]),
			"name":    apiSportsStringOrEmpty(team["name"]),
			"logoUrl": apiSportsStringOrNil(team["logo"]),
		},
		"points":      apiSportsNumberOrNil(item["points"]),
		"goalsDiff":   apiSportsNumberOrNil(item["goalsDiff"]),
		"group":       apiSportsStringOrNil(item["group"]),
		"form":        apiSportsStringOrNil(item["form"]),
		"status":      apiSportsStringOrNil(item["status"]),
		"description": apiSportsStringOrNil(item["description"]),
		"all":         apiSportsMapStandingTotals(apiSportsMap(item["all"])),
		"home":        apiSportsMapStandingTotals(apiSportsMap(item["home"])),
		"away":        apiSportsMapStandingTotals(apiSportsMap(item["away"])),
		"updatedAt":   apiSportsStringOrNil(item["update"]),
	}
}

func apiSportsMapStandingTotals(item map[string]any) map[string]any {
	goals := apiSportsMap(item["goals"])

	return map[string]any{
		"played":       apiSportsNumberOrNil(item["played"]),
		"win":          apiSportsNumberOrNil(item["win"]),
		"draw":         apiSportsNumberOrNil(item["draw"]),
		"lose":         apiSportsNumberOrNil(item["lose"]),
		"goalsFor":     apiSportsNumberOrNil(goals["for"]),
		"goalsAgainst": apiSportsNumberOrNil(goals["against"]),
	}
}

func apiSportsMapEvent(item map[string]any) map[string]any {
	clock := apiSportsMap(item["time"])
	team := apiSportsMap(item["team"])
	player := apiSportsMap(item["player"])
	assist := apiSportsMap(item["assist"])

	return map[string]any{
		"elapsed": apiSportsNumberOrNil(clock["elapsed"]),
		"extra":   apiSportsNumberOrNil(clock["extra"]),
		"team": map[string]any{
			"teamId":  apiSportsNumberOrZero(team["id"]),
			"name":    apiSportsStringOrEmpty(team["name"]),
			"logoUrl": apiSportsStringOrNil(team["logo"]),
		},
		"player": map[string]any{
			"id":   apiSportsNumberOrNil(player["id"]),
			"name": apiSportsStringOrNil(player["name"]),
		},
		"assist": map[string]any{
			"id":   apiSportsNumberOrNil(assist["id"]),
			"name": apiSportsStringOrNil(assist["name"]),
		},
		"type":     apiSportsStringOrNil(item["type"]),
		"detail":   apiSportsStringOrNil(item["detail"]),
		"comments": apiSportsStringOrNil(item["comments"]),
	}
}

func apiSportsMapLineup(item map[string]any) map[string]any {
	team := apiSportsMap(item["team"])
	coach := apiSportsMap(item["coach"])
	var coachOutput any
	if coach != nil {
		coachOutput = map[string]any{
			"id":       apiSportsNumberOrNil(coach["id"]),
			"name":     apiSportsStringOrNil(coach["name"]),
			"photoUrl": apiSportsStringOrNil(coach["photo"]),
		}
	}

	return map[string]any{
		"team": map[string]any{
			"teamId":  apiSportsNumberOrZero(team["id"]),
			"name":    apiSportsStringOrEmpty(team["name"]),
			"logoUrl": apiSportsStringOrNil(team["logo"]),
		},
		"formation":   apiSportsStringOrNil(item["formation"]),
		"startXI":     apiSportsMapArray(item["startXI"], apiSportsMapLineupPlayer),
		"substitutes": apiSportsMapArray(item["substitutes"], apiSportsMapLineupPlayer),
		"coach":       coachOutput,
	}
}

func apiSportsMapLineupPlayer(item map[string]any) map[string]any {
	player := apiSportsMap(item["player"])

	return map[string]any{
		"playerId": apiSportsNumberOrNil(player["id"]),
		"name":     apiSportsStringOrNil(player["name"]),
		"number":   apiSportsNumberOrNil(player["number"]),
		"position": apiSportsStringOrNil(player["pos"]),
		"grid":     apiSportsStringOrNil(player["grid"]),
	}
}

func apiSportsMapFixtureStatistics(item map[string]any) map[string]any {
	team := apiSportsMap(item["team"])

	return map[string]any{
		"team": map[string]any{
			"teamId":  apiSportsNumberOrZero(team["id"]),
			"name":    apiSportsStringOrEmpty(team["name"]),
			"logoUrl": apiSportsStringOrNil(team["logo"]),
		},
		"statistics":   apiSportsMapArray(item["statistics"], apiSportsMapStatisticEntry),
		"statistics1h": apiSportsMapArray(item["statistics_1h"], apiSportsMapStatisticEntry),
		"statistics2h": apiSportsMapArray(item["statistics_2h"], apiSportsMapStatisticEntry),
	}
}

func apiSportsMapStatisticEntry(item map[string]any) map[string]any {
	return map[string]any{
		"type":  apiSportsStringOrEmpty(item["type"]),
		"value": item["value"],
	}
}

func apiSportsMapSquadPlayer(item map[string]any) map[string]any {
	return map[string]any{
		"playerId": apiSportsNumberOrZero(item["id"]),
		"name":     apiSportsStringOrEmpty(item["name"]),
		"age":      apiSportsNumberOrNil(item["age"]),
		"number":   apiSportsNumberOrNil(item["number"]),
		"position": apiSportsStringOrNil(item["position"]),
		"photoUrl": apiSportsStringOrNil(item["photo"]),
	}
}

func apiSportsMapPlayerStatisticsResult(item map[string]any) map[string]any {
	player := apiSportsMap(item["player"])
	if player == nil {
		player = map[string]any{}
	}
	statistics := []any{}
	if items, ok := item["statistics"].([]any); ok {
		statistics = items
	}

	return map[string]any{
		"player":     apiSportsMapPlayerSummary(player),
		"statistics": statistics,
	}
}

func apiSportsMapInjury(item map[string]any) map[string]any {
	player := apiSportsMap(item["player"])
	team := apiSportsMap(item["team"])
	fixture := apiSportsMap(item["fixture"])

	return map[string]any{
		"player": map[string]any{
			"playerId": apiSportsNumberOrZero(player["id"]),
			"name":     apiSportsStringOrEmpty(player["name"]),
			"photoUrl": apiSportsStringOrNil(player["photo"]),
		},
		"team": map[string]any{
			"teamId":  apiSportsNumberOrZero(team["id"]),
			"name":    apiSportsStringOrEmpty(team["name"]),
			"logoUrl": apiSportsStringOrNil(team["logo"]),
		},
		"fixture": map[string]any{
			"fixtureId": apiSportsNumberOrZero(fixture["id"]),
			"date":      apiSportsStringOrEmpty(fixture["date"]),
		},
		"reason": apiSportsStringOrNil(player["reason"]),
		"type":   apiSportsStringOrNil(player["type"]),
	}
}

func apiSportsSetString(query url.Values, key string, value any) {
	text, ok := value.(string)
	if !ok {
		return
	}
	if trimmed := strings.TrimSpace(text); trimmed != "" {
		query.Set(key, trimmed)
	}
}

func apiSportsSetInt(query url.Values, key string, value any) {
	switch number := value.(type) {
	case float64:
		if !math.IsNaN(number) && number == math.Trunc(number) {
			query.Set(key, strconv.Itoa(int(number)))
		}
	case int:
		query.Set(key, strconv.Itoa(number))
	}
}

func apiSportsSetBool(query url.Values, key string, value any) {
	if flag, ok := value.(bool); ok {
		query.Set(key, strconv.FormatBool(flag))
	}
}

func apiSportsSetIntArray(query url.Values, key string, value any) {
	items, ok := value.([]any)
	if !ok {
		return
	}
	parts := make([]string, 0, len(items))
	for _, item := range items {
		switch number := item.(type) {
		case float64:
			if number == math.Trunc(number) {
				parts = append(parts, strconv.Itoa(int(number)))
			}
		case int:
			parts = append(parts, strconv.Itoa(number))
		}
	}
	if len(parts) > 0 {
		query.Set(key, strings.Join(parts, "-"))
	}
}

func apiSportsSetStringArray(query url.Values, key string, value any) {
	items, ok := value.([]any)
	if !ok {
		return
	}
	parts := make([]string, 0, len(items))
	for _, item := range items {
		if text, ok := item.(string); ok && strings.TrimSpace(text) != "" {
			parts = append(parts, text)
		}
	}
	if len(parts) > 0 {
		query.Set(key, strings.Join(parts, "-"))
	}
}

func apiSportsRequireAny(input map[string]any, fields ...string) error {
	for _, field := range fields {
		if value, ok := input[field]; ok && value != nil {
			return nil
		}
	}

	return contract.Errorf(contract.ErrInvalidInput, "Provide at least one filter.")
}

func apiSportsTruthy(value any) bool {
	switch typed := value.(type) {
	case nil:
		return false
	case string:
		return typed != ""
	case bool:
		return typed
	case float64:
		return typed != 0
	case int:
		return typed != 0
	case []any:
		return len(typed) > 0
	default:
		return true
	}
}

func apiSportsValidatePlayersStatistics(input map[string]any) error {
	if !apiSportsTruthy(input["id"]) && !apiSportsTruthy(input["team"]) && !apiSportsTruthy(input["league"]) {
		return contract.Errorf(contract.ErrInvalidInput, "Provide at least one of id, team and league.")
	}
	search, _ := input["search"].(string)
	if strings.TrimSpace(search) != "" && !apiSportsTruthy(input["team"]) && !apiSportsTruthy(input["league"]) {
		return contract.Errorf(contract.ErrInvalidInput, "search can only be used with team or league.")
	}
	if strings.TrimSpace(search) == "" && !apiSportsTruthy(input["season"]) {
		return contract.Errorf(contract.ErrInvalidInput, "season is required when querying without search.")
	}

	return nil
}

func apiSportsValidateInjuries(input map[string]any) error {
	if err := apiSportsRequireAny(input, "fixture", "ids", "date", "league", "team", "player"); err != nil {
		return contract.Errorf(contract.ErrInvalidInput, "Provide at least one injury query condition.")
	}
	if (apiSportsTruthy(input["league"]) || apiSportsTruthy(input["team"]) || apiSportsTruthy(input["player"])) &&
		!apiSportsTruthy(input["season"]) {
		return contract.Errorf(contract.ErrInvalidInput, "Season must be provided when querying using league, team, or player.")
	}

	return nil
}

// apiSportsProxy forwards caller requests to API-SPORTS with the connection's key.
type apiSportsProxy struct {
	forward *providers.HTTPProxyExecutor
}

func NewApiSportsProxy() *apiSportsProxy {
	return &apiSportsProxy{
		forward: &providers.HTTPProxyExecutor{
			MaxResponseBytes: contract.DefaultProxyMaxResponseBytes,
			Authorize: func(apiKey string) (string, string) {
				return "x-apisports-key", apiKey
			},
		},
	}
}

func (p *apiSportsProxy) Proxy(ctx context.Context, req contract.ProxyRequest) (*contract.ProxyResponse, error) {
	apiKey, err := providers.ParseAPIKeyCredential(req.Credentials, "API-SPORTS")
	if err != nil {
		return nil, err
	}
	forwarded, err := json.Marshal(map[string]string{"baseUrl": apiSportsBaseURL, "apiKey": apiKey})
	if err != nil {
		return nil, contract.Errorf(contract.ErrCredentialInvalid, "The API-SPORTS Connection credential is invalid.")
	}
	req.Credentials = string(forwarded)

	return p.forward.Proxy(ctx, req)
}
