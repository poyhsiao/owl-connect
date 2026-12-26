package knowledge

import (
	"context"
	"fmt"
	"net/http"
	"net/url"
	"strconv"
	"strings"

	"app/services/contract"
	"app/services/providers"
)

const footballDataBaseURL = "https://api.football-data.org/v4"

var footballDataStatuses = map[string]bool{
	"SCHEDULED": true, "LIVE": true, "IN_PLAY": true, "PAUSED": true,
	"FINISHED": true, "POSTPONED": true, "SUSPENDED": true, "CANCELED": true,
}

type footballDataExecutor struct {
	client  *http.Client
	baseURL string
}

func NewFootballDataExecutor() *footballDataExecutor {
	return &footballDataExecutor{client: http.DefaultClient, baseURL: footballDataBaseURL}
}

func (e *footballDataExecutor) Execute(ctx context.Context, req contract.ExecuteRequest) (any, error) {
	auth, secret, err := providers.ResolveAPIKeySecret(req.Credentials, "football-data.org", providers.APIKeyHeader("X-Auth-Token", ""))
	if err != nil {
		return nil, err
	}

	path, query, err := footballDataRoute(req.ActionID, req.Input)
	if err != nil {
		return nil, err
	}
	target := strings.TrimRight(e.baseURL, "/") + path
	if encoded := query.Encode(); encoded != "" {
		target += "?" + encoded
	}
	raw, status, err := providers.DoProviderCall(ctx, e.client, providers.ProviderCall{
		Method:  http.MethodGet,
		URL:     target,
		Headers: map[string]string{"X-Auth-Token": auth.HeaderValue},
	})
	if err != nil {
		return nil, providers.ProviderRedactError(err, secret)
	}
	payload, decodeErr := providers.ProviderJSONValue(raw)
	if status < 200 || status >= 300 {
		message := footballDataErrorMessage(payload)
		if message == "" {
			message = "football-data.org request failed with " + strconv.Itoa(status)
		}
		return nil, providers.ProviderStatusError(status, providers.ProviderRedactKey(message, secret))
	}
	if decodeErr != nil {
		return nil, providers.ProviderRedactError(decodeErr, secret)
	}
	record, ok := payload.(map[string]any)
	if !ok {
		return nil, contract.Errorf(contract.ErrProviderRequest, "football-data.org returned a non-object JSON response.")
	}

	switch req.ActionID {
	case "football_data.list_competitions":
		return footballDataWithCount(record, record["competitions"], "competitions"), nil
	case "football_data.list_all_matches":
		out := footballDataWithCount(record, record["matches"], "matches")
		out["filters"] = footballDataObjectOrEmpty(record["filters"])
		out["resultSet"] = footballDataObjectOrEmpty(record["resultSet"])
		return out, nil
	case "football_data.get_match":
		return map[string]any{"match": record, "raw": record}, nil
	case "football_data.list_matches":
		out := footballDataWithCount(record, record["matches"], "matches")
		out["filters"] = footballDataObjectOrEmpty(record["filters"])
		out["competition"] = footballDataObjectOrEmpty(record["competition"])
		return out, nil
	case "football_data.get_standings":
		standings, _ := record["standings"].([]any)
		if standings == nil {
			standings = []any{}
		}
		return map[string]any{
			"filters":     footballDataObjectOrEmpty(record["filters"]),
			"competition": footballDataObjectOrEmpty(record["competition"]),
			"season":      footballDataObjectOrEmpty(record["season"]),
			"standings":   standings,
			"raw":         record,
		}, nil
	case "football_data.list_teams":
		out := footballDataWithCount(record, record["teams"], "teams")
		out["competition"] = footballDataObjectOrEmpty(record["competition"])
		out["season"] = footballDataObjectOrEmpty(record["season"])
		return out, nil
	default:
		return record, nil
	}
}

func footballDataRoute(action string, input map[string]any) (string, url.Values, error) {
	query := url.Values{}
	switch action {
	case "football_data.list_competitions":
		return "/competitions", query, nil
	case "football_data.list_all_matches":
		footballDataOptional(query, input, "dateFrom", "dateTo", "status")
		if err := footballDataStatus(input); err != nil {
			return "", nil, err
		}
		if list, ok := input["competitions"].([]any); ok {
			codes := make([]string, 0, len(list))
			for _, item := range list {
				code, ok := item.(string)
				if !ok || strings.TrimSpace(code) == "" {
					return "", nil, contract.Errorf(contract.ErrInvalidInput, "competitions must be an array of non-empty strings.")
				}
				codes = append(codes, strings.ToUpper(strings.TrimSpace(code)))
			}
			query.Set("competitions", strings.Join(codes, ","))
		}
		return "/matches", query, nil
	case "football_data.get_match":
		id, ok, err := providers.ProviderOptionalInt(input, "matchId")
		if err != nil || !ok || id < 1 {
			return "", nil, contract.Errorf(contract.ErrInvalidInput, "matchId must be a positive integer.")
		}
		return "/matches/" + strconv.Itoa(id), query, nil
	case "football_data.list_matches", "football_data.get_standings", "football_data.list_teams":
		competition, err := footballDataCompetition(input)
		if err != nil {
			return "", nil, err
		}
		if season, ok, err := providers.ProviderOptionalInt(input, "season"); err != nil || (ok && season < 1930) {
			return "", nil, contract.Errorf(contract.ErrInvalidInput, "season must be an integer of at least 1930.")
		}
		footballDataOptional(query, input, "season")
		path := "/competitions/" + providers.JSEncode(competition)
		switch action {
		case "football_data.list_matches":
			if err := footballDataStatus(input); err != nil {
				return "", nil, err
			}
			footballDataOptional(query, input, "dateFrom", "dateTo", "status", "stage", "group")
			return path + "/matches", query, nil
		case "football_data.get_standings":
			return path + "/standings", query, nil
		default:
			return path + "/teams", query, nil
		}
	default:
		return "", nil, contract.Errorf(contract.ErrActionNotFound, "Action %s is not supported.", action)
	}
}

func footballDataCompetition(input map[string]any) (string, error) {
	value, err := providers.ProviderInputString(input, "competition")
	if err != nil {
		return "", err
	}

	return strings.ToUpper(value), nil
}

func footballDataStatus(input map[string]any) error {
	value := providers.ProviderOptionalString(input, "status")
	if value != "" && !footballDataStatuses[value] {
		return contract.Errorf(contract.ErrInvalidInput, "status is not a supported match status.")
	}

	return nil
}

func footballDataOptional(query url.Values, input map[string]any, keys ...string) {
	for _, key := range keys {
		if value := input[key]; value != nil {
			query.Set(key, fmt.Sprint(value))
		}
	}
}

func footballDataWithCount(record map[string]any, list any, key string) map[string]any {
	items, ok := list.([]any)
	if !ok {
		items = []any{}
	}
	out := map[string]any{"count": len(items), key: items, "raw": record}
	if resultSet, ok := record["resultSet"].(map[string]any); ok {
		if count, ok := resultSet["count"].(float64); ok {
			out["count"] = int(count)
		}
	}

	return out
}

func footballDataObjectOrEmpty(value any) map[string]any {
	if object, ok := value.(map[string]any); ok {
		return object
	}

	return map[string]any{}
}

func footballDataErrorMessage(payload any) string {
	object, ok := payload.(map[string]any)
	if !ok {
		return ""
	}
	for _, key := range []string{"message", "error"} {
		if value, ok := object[key].(string); ok && value != "" {
			return value
		}
	}

	return ""
}
