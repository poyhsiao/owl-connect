package knowledge

import (
	"context"
	"net/http"
	"net/url"
	"strconv"
	"strings"

	"app/services/contract"
	"app/services/providers"
)

const qiuxiaoceAPIBaseURL = "https://www.qiuxiaoce.com/wp-json/abv2-creator/v1"

type qiuxiaoceExecutor struct {
	client  *http.Client
	baseURL string
}

func NewQiuxiaoceExecutor() *qiuxiaoceExecutor {
	return &qiuxiaoceExecutor{client: http.DefaultClient, baseURL: qiuxiaoceAPIBaseURL}
}

var qiuxiaoceRoutes = map[string]string{
	"qiuxiaoce.get_quota":               "/quota",
	"qiuxiaoce.get_daily_digest":        "/today/digest",
	"qiuxiaoce.list_fixtures":           "/fixtures",
	"qiuxiaoce.get_fixture":             "/fixtures/{id}",
	"qiuxiaoce.get_fixture_stats":       "/fixtures/{id}/stats",
	"qiuxiaoce.get_fixture_events":      "/fixtures/{id}/events",
	"qiuxiaoce.get_fixture_lineups":     "/fixtures/{id}/lineups",
	"qiuxiaoce.get_fixture_players":     "/fixtures/{id}/players",
	"qiuxiaoce.search_teams":            "/teams",
	"qiuxiaoce.get_team":                "/teams/{id}",
	"qiuxiaoce.list_leagues":            "/leagues",
	"qiuxiaoce.get_league":              "/leagues/{id}",
	"qiuxiaoce.get_standings":           "/standings",
	"qiuxiaoce.list_league_fixtures":    "/leagues/{id}/fixtures",
	"qiuxiaoce.list_league_teams":       "/leagues/{id}/teams",
	"qiuxiaoce.list_league_top_scorers": "/leagues/{id}/topscorers",
	"qiuxiaoce.list_league_top_assists": "/leagues/{id}/topassists",
	"qiuxiaoce.list_league_seasons":     "/leagues/{id}/seasons",
}

func qiuxiaoceString(value any) string {
	if text := providers.ProviderStringValue(value); text != "" {
		return text
	}
	if n, ok := value.(int); ok {
		return strconv.Itoa(n)
	}
	return ""
}

func (e *qiuxiaoceExecutor) Execute(ctx context.Context, req contract.ExecuteRequest) (any, error) {
	route, ok := qiuxiaoceRoutes[req.ActionID]
	if !ok {
		return nil, contract.Errorf(contract.ErrActionNotFound, "Action %s is not supported.", req.ActionID)
	}
	auth, secret, err := providers.ResolveAPIKeySecret(req.Credentials, "QiuXiaoCe", providers.APIKeyHeader("X-API-Key", ""))
	if err != nil {
		return nil, err
	}
	input := req.Input
	if input == nil {
		input = map[string]any{}
	}
	path := route
	pathID := strings.Contains(route, "{id}")
	if pathID {
		value, found := input["id"]
		if !found || value == nil {
			return nil, contract.Errorf(contract.ErrInvalidInput, "id is required.")
		}
		var id string
		switch typed := value.(type) {
		case string:
			id = strings.TrimSpace(typed)
		case float64:
			id = strconv.FormatFloat(typed, 'f', -1, 64)
		case int:
			id = strconv.Itoa(typed)
		default:
			return nil, contract.Errorf(contract.ErrInvalidInput, "id must be a string or number.")
		}
		if id == "" {
			return nil, contract.Errorf(contract.ErrInvalidInput, "id is required.")
		}
		path = strings.ReplaceAll(route, "{id}", providers.JSEncode(id))
	}
	query := url.Values{}
	for key, value := range input {
		if value == nil || (pathID && key == "id") {
			continue
		}
		query.Set(key, qiuxiaoceString(value))
	}
	target := e.baseURL + path
	if len(query) > 0 {
		target += "?" + query.Encode()
	}
	raw, status, err := providers.DoProviderCall(ctx, e.client, providers.ProviderCall{
		Method:  http.MethodGet,
		URL:     target,
		Headers: map[string]string{"X-API-Key": auth.HeaderValue, "accept": "application/json"},
	})
	if err != nil {
		return nil, providers.ProviderRedactAll(err, secret)
	}
	payload, _ := providers.ProviderJSONValue(raw)
	record, isObject := payload.(map[string]any)
	if status != http.StatusOK || (isObject && (record["success"] == false || (record["code"] != nil && record["success"] != true))) {
		message := ""
		if isObject {
			parts := make([]string, 0, 2)
			if code := providers.ProviderOptionalString(record, "code"); code != "" {
				parts = append(parts, code)
			}
			if text := providers.ProviderErrorMessage(record); text != "" {
				parts = append(parts, text)
			}
			message = strings.Join(parts, ": ")
		}
		if message == "" {
			message = "QiuXiaoCe request failed with HTTP " + strconv.Itoa(status) + "."
		}
		if status == http.StatusTooManyRequests {
			return nil, providers.ProviderRedactError(providers.ProviderStatusError(http.StatusTooManyRequests, message), secret)
		}
		return nil, providers.ProviderRedactError(providers.ProviderStatusError(http.StatusBadGateway, message), secret)
	}
	if !isObject {
		return nil, contract.Errorf(contract.ErrProviderRequest, "QiuXiaoCe returned an invalid response object.")
	}
	return record, nil
}
