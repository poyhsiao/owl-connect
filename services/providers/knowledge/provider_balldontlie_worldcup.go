package knowledge

import (
	"context"
	"encoding/json"
	"fmt"
	"math"
	"net/http"
	"net/url"
	"strconv"
	"strings"

	"app/services/contract"
	"app/services/providers"
)

const balldontlieWorldCupBaseURL = "https://api.balldontlie.io/fifa/worldcup/v1"

type balldontlieListEndpoint struct {
	path  string
	field string
}

var balldontlieListEndpoints = map[string]balldontlieListEndpoint{
	"balldontlie_worldcup.list_stadiums":            {"/stadiums", "stadiums"},
	"balldontlie_worldcup.list_odds":                {"/odds", "odds"},
	"balldontlie_worldcup.list_player_props":        {"/odds/player_props", "playerProps"},
	"balldontlie_worldcup.list_futures_odds":        {"/odds/futures", "futuresOdds"},
	"balldontlie_worldcup.list_players":             {"/players", "players"},
	"balldontlie_worldcup.list_player_injuries":     {"/player_injuries", "playerInjuries"},
	"balldontlie_worldcup.list_rosters":             {"/rosters", "rosters"},
	"balldontlie_worldcup.list_match_lineups":       {"/match_lineups", "lineups"},
	"balldontlie_worldcup.list_match_events":        {"/match_events", "events"},
	"balldontlie_worldcup.list_player_match_stats":  {"/player_match_stats", "playerMatchStats"},
	"balldontlie_worldcup.list_team_match_stats":    {"/team_match_stats", "teamMatchStats"},
	"balldontlie_worldcup.list_match_shots":         {"/match_shots", "shots"},
	"balldontlie_worldcup.list_match_momentum":      {"/match_momentum", "momentum"},
	"balldontlie_worldcup.list_match_best_players":  {"/match_best_players", "bestPlayers"},
	"balldontlie_worldcup.list_match_avg_positions": {"/match_avg_positions", "avgPositions"},
	"balldontlie_worldcup.list_match_team_form":     {"/match_team_form", "teamForm"},
}

// balldontlieWorldCupExecutor implements the BALLDONTLIE FIFA World Cup data
// actions.
type balldontlieWorldCupExecutor struct {
	client  *http.Client
	baseURL string
}

func NewBalldontlieWorldCupExecutor() *balldontlieWorldCupExecutor {
	return &balldontlieWorldCupExecutor{client: http.DefaultClient, baseURL: balldontlieWorldCupBaseURL}
}

func (e *balldontlieWorldCupExecutor) Execute(ctx context.Context, req contract.ExecuteRequest) (any, error) {
	_, listed := balldontlieListEndpoints[req.ActionID]
	switch req.ActionID {
	case "balldontlie_worldcup.list_teams", "balldontlie_worldcup.list_matches", "balldontlie_worldcup.get_match", "balldontlie_worldcup.list_standings":
	default:
		if !listed {
			return nil, contract.Errorf(contract.ErrActionNotFound, "Action %s is not supported.", req.ActionID)
		}
	}

	auth, err := providers.ResolveAPIKey(req.Credentials, "BALLDONTLIE World Cup", providers.APIKeyHeader("Authorization", ""))
	if err != nil {
		return nil, err
	}

	var path, field string
	query := url.Values{}
	switch req.ActionID {
	case "balldontlie_worldcup.list_teams":
		path, field = "/teams", "teams"
		balldontliePagedQuery(query, req.Input)
	case "balldontlie_worldcup.list_matches":
		path, field = "/matches", "matches"
		balldontliePagedQuery(query, req.Input)
		balldontlieSetNumber(query, "team_id", req.Input["teamId"])
	case "balldontlie_worldcup.get_match":
		matchID, err := balldontlieRequiredID(req.Input, "matchId")
		if err != nil {
			return nil, err
		}
		payload, err := e.request(ctx, fmt.Sprintf("/matches/%d", matchID), query, auth)
		if err != nil {
			return nil, err
		}
		match, err := balldontlieDataObject(payload)
		if err != nil {
			return nil, err
		}

		return map[string]any{"match": match}, nil
	case "balldontlie_worldcup.list_standings":
		path, field = "/group_standings", "standings"
		balldontliePagedQuery(query, req.Input)
	default:
		endpoint, ok := balldontlieListEndpoints[req.ActionID]
		if !ok {
			return nil, contract.Errorf(contract.ErrActionNotFound, "Action %s is not supported.", req.ActionID)
		}
		path, field = endpoint.path, endpoint.field
		balldontlieFilteredQuery(query, req.Input)
	}

	payload, err := e.request(ctx, path, query, auth)
	if err != nil {
		return nil, err
	}

	return map[string]any{field: balldontlieDataArray(payload), "meta": balldontlieMeta(payload)}, nil
}

func (e *balldontlieWorldCupExecutor) request(ctx context.Context, path string, query url.Values, auth providers.APIKeyAuth) (any, error) {
	target := strings.TrimRight(e.baseURL, "/") + path
	if len(query) > 0 {
		target += "?" + query.Encode()
	}
	raw, status, err := providers.DoProviderCall(ctx, e.client, providers.ProviderCall{
		Method:  http.MethodGet,
		URL:     target,
		Headers: map[string]string{"authorization": auth.HeaderValue, "accept": "application/json"},
	})
	if err != nil {
		return nil, providers.ProviderRedactError(err, auth.HeaderValue)
	}

	var payload any
	text := strings.TrimSpace(string(raw))
	if text != "" {
		if err := json.Unmarshal(raw, &payload); err != nil {
			if status >= 200 && status < 300 {
				return nil, contract.Errorf(contract.ErrProviderRequest, "BALLDONTLIE returned invalid JSON.")
			}
			payload = map[string]any{"error": balldontlieErrorText(text)}
		}
	}
	if status < 200 || status >= 300 {
		return nil, balldontlieHTTPError(status, payload, auth.HeaderValue)
	}

	return payload, nil
}

func balldontliePagedQuery(query url.Values, input map[string]any) {
	balldontlieSetNumber(query, "seasons[]", input["season"])
	balldontlieSetNumber(query, "page", input["page"])
	balldontlieSetNumber(query, "per_page", input["perPage"])
}

func balldontlieFilteredQuery(query url.Values, input map[string]any) {
	balldontliePagedQuery(query, input)
	balldontlieSetNumber(query, "match_id", input["matchId"])
	balldontlieSetNumber(query, "team_id", input["teamId"])
	balldontlieSetNumber(query, "player_id", input["playerId"])
	balldontlieSetString(query, "search", input["search"])
	balldontlieSetString(query, "prop_type", input["propType"])
	balldontlieSetNumberArray(query, "match_ids[]", input["matchIds"])
	balldontlieSetNumberArray(query, "team_ids[]", input["teamIds"])
	balldontlieSetNumberArray(query, "player_ids[]", input["playerIds"])
	balldontlieSetStringArray(query, "statuses[]", input["statuses"])
	balldontlieSetStringArray(query, "vendors[]", input["vendors"])
}

func balldontlieSetNumber(query url.Values, name string, value any) {
	switch typed := value.(type) {
	case int:
		query.Set(name, strconv.Itoa(typed))
	case float64:
		if !math.IsInf(typed, 0) && !math.IsNaN(typed) {
			query.Set(name, strconv.FormatFloat(typed, 'f', -1, 64))
		}
	}
}

func balldontlieSetString(query url.Values, name string, value any) {
	if text, ok := value.(string); ok && strings.TrimSpace(text) != "" {
		query.Set(name, strings.TrimSpace(text))
	}
}

func balldontlieSetNumberArray(query url.Values, name string, value any) {
	items, ok := value.([]any)
	if !ok {
		return
	}
	values := make([]string, 0, len(items))
	for _, item := range items {
		switch typed := item.(type) {
		case int:
			values = append(values, strconv.Itoa(typed))
		case float64:
			if math.IsInf(typed, 0) || math.IsNaN(typed) {
				return
			}
			values = append(values, strconv.FormatFloat(typed, 'f', -1, 64))
		default:
			return
		}
	}
	for _, item := range values {
		query.Add(name, item)
	}
}

func balldontlieSetStringArray(query url.Values, name string, value any) {
	items, ok := value.([]any)
	if !ok {
		return
	}
	values := make([]string, 0, len(items))
	for _, item := range items {
		text, ok := item.(string)
		if !ok || strings.TrimSpace(text) == "" {
			return
		}
		values = append(values, strings.TrimSpace(text))
	}
	for _, item := range values {
		query.Add(name, item)
	}
}

func balldontlieRequiredID(input map[string]any, field string) (int, error) {
	value, ok, err := providers.ProviderOptionalInt(input, field)
	if err != nil {
		return 0, err
	}
	if !ok {
		return 0, contract.Errorf(contract.ErrInvalidInput, "%s is required.", field)
	}
	if value <= 0 {
		return 0, contract.Errorf(contract.ErrInvalidInput, "%s must be a positive integer.", field)
	}

	return value, nil
}

func balldontlieDataArray(payload any) []any {
	if record, ok := payload.(map[string]any); ok {
		if items, ok := record["data"].([]any); ok {
			return items
		}
	}

	return []any{}
}

func balldontlieDataObject(payload any) (map[string]any, error) {
	record, ok := payload.(map[string]any)
	if !ok {
		return nil, contract.Errorf(contract.ErrProviderRequest, "BALLDONTLIE data was not an object.")
	}
	data, ok := record["data"].(map[string]any)
	if !ok {
		return nil, contract.Errorf(contract.ErrProviderRequest, "BALLDONTLIE data was not an object.")
	}

	return data, nil
}

func balldontlieMeta(payload any) map[string]any {
	if record, ok := payload.(map[string]any); ok {
		if meta, ok := record["meta"].(map[string]any); ok {
			return meta
		}
	}

	return map[string]any{}
}

func balldontlieErrorText(text string) string {
	trimmed := strings.TrimSpace(text)
	if trimmed == "" || strings.HasPrefix(trimmed, "<") {
		return "Upstream request failed"
	}
	if len(trimmed) > 300 {
		return trimmed[:300]
	}

	return trimmed
}

func balldontlieHTTPError(status int, payload any, secret string) error {
	message := balldontlieMessage(payload)
	if message == "" {
		message = fmt.Sprintf("BALLDONTLIE request failed with %d", status)
	}
	message = providers.ProviderRedactKey(message, secret)

	switch {
	case status == http.StatusTooManyRequests || status == http.StatusUnauthorized || status == http.StatusForbidden:
		return providers.ProviderStatusError(status, message)
	case status >= 400 && status < 500:
		return contract.Errorf(contract.ErrInvalidInput, "%s", message)
	default:
		return providers.ProviderStatusError(status, message)
	}
}

func balldontlieMessage(payload any) string {
	record, ok := payload.(map[string]any)
	if !ok {
		return ""
	}
	for _, name := range []string{"message", "error"} {
		if text, ok := record[name].(string); ok && strings.TrimSpace(text) != "" {
			return strings.TrimSpace(text)
		}
	}

	return ""
}

type balldontlieWorldCupProxy struct{}

func NewBalldontlieWorldCupProxy() *balldontlieWorldCupProxy {
	return &balldontlieWorldCupProxy{}
}

// Proxy forwards a caller request to the BALLDONTLIE World Cup API with the
// API key as the raw Authorization header.
func (p *balldontlieWorldCupProxy) Proxy(ctx context.Context, req contract.ProxyRequest) (*contract.ProxyResponse, error) {
	apiKey, err := providers.ParseAPIKeyCredential(req.Credentials, "BALLDONTLIE World Cup")
	if err != nil {
		return nil, err
	}
	forwarded, err := json.Marshal(map[string]string{"baseUrl": balldontlieWorldCupBaseURL, "apiKey": apiKey})
	if err != nil {
		return nil, contract.Errorf(contract.ErrCredentialInvalid, "The BALLDONTLIE World Cup Connection credential is invalid.")
	}
	req.Credentials = string(forwarded)
	forward := &providers.HTTPProxyExecutor{
		MaxResponseBytes: contract.DefaultProxyMaxResponseBytes,
		Headers: func(apiKey string) map[string]string {
			return map[string]string{"Authorization": apiKey, "accept": "application/json"}
		},
	}

	return forward.Proxy(ctx, req)
}
