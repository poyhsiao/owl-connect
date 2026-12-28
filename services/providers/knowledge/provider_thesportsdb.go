package knowledge

import (
	"context"
	"net/http"
	"strings"

	"app/services/contract"
	"app/services/providers"
)

const thesportsdbBaseURL = "https://www.thesportsdb.com/api/v2/json"

type thesportsdbExecutor struct {
	client  *http.Client
	baseURL string
}

func NewTheSportsDBExecutor() *thesportsdbExecutor {
	return &thesportsdbExecutor{client: http.DefaultClient, baseURL: thesportsdbBaseURL}
}

func (e *thesportsdbExecutor) Execute(ctx context.Context, req contract.ExecuteRequest) (any, error) {
	auth, secret, err := providers.ResolveAPIKeySecret(req.Credentials, "TheSportsDB", providers.APIKeyHeader("X-API-KEY", ""))
	if err != nil {
		return nil, err
	}
	input := req.Input
	if input == nil {
		input = map[string]any{}
	}
	path, envelope, err := thesportsdbRoute(req.ActionID, input)
	if err != nil {
		return nil, err
	}
	payload, err := providers.APIKeyCall(ctx, e.client, "TheSportsDB", auth, secret, providers.ProviderCall{
		Method: http.MethodGet, URL: strings.TrimRight(e.baseURL, "/") + path,
	})
	if err != nil {
		return nil, err
	}
	record, ok := payload.(map[string]any)
	if !ok {
		return nil, contract.Errorf(contract.ErrProviderRequest, "TheSportsDB response must be an object.")
	}
	items, ok := record[envelope].([]any)
	if !ok {
		if record[envelope] == nil {
			return map[string]any{"items": []any{}}, nil
		}
		return nil, contract.Errorf(contract.ErrProviderRequest, "TheSportsDB response is missing the %s collection.", envelope)
	}

	return map[string]any{"items": items}, nil
}

func thesportsdbRoute(action string, input map[string]any) (string, string, error) {
	segment := func(name string) (string, error) {
		value, err := providers.ProviderInputString(input, name)
		if err != nil {
			return "", err
		}
		value = strings.TrimSpace(value)
		if value == "" || value == "." || value == ".." {
			return "", contract.Errorf(contract.ErrInvalidInput, "%s must not be empty or a dot segment.", name)
		}

		return providers.JSEncode(value), nil
	}
	enum := func(name string, allowed ...string) (string, error) {
		value, err := providers.ProviderInputString(input, name)
		if err != nil {
			return "", err
		}
		value = strings.TrimSpace(value)
		for _, candidate := range allowed {
			if value == candidate {
				return providers.JSEncode(value), nil
			}
		}

		return "", contract.Errorf(contract.ErrInvalidInput, "%s must be one of %s.", name, strings.Join(allowed, ", "))
	}

	switch action {
	case "thesportsdb.search_entities":
		entity, err := enum("entity", "league", "team", "player", "event", "venue")
		if err != nil {
			return "", "", err
		}
		query, err := segment("query")
		if err != nil {
			return "", "", err
		}
		return "/search/" + entity + "/" + strings.ReplaceAll(query, "%20", "_"), "search", nil
	case "thesportsdb.lookup_entity":
		entity, err := enum("entity", "league", "team", "player", "event", "venue")
		if err != nil {
			return "", "", err
		}
		id, err := segment("id")
		if err != nil {
			return "", "", err
		}
		return "/lookup/" + entity + "/" + id, "lookup", nil
	case "thesportsdb.list_catalog":
		catalog, err := enum("catalog", "countries", "sports", "leagues")
		if err != nil {
			return "", "", err
		}
		return "/all/" + catalog, "all", nil
	case "thesportsdb.list_related":
		collection, err := enum("collection", "teams", "seasons", "players")
		if err != nil {
			return "", "", err
		}
		id, err := segment("id")
		if err != nil {
			return "", "", err
		}
		return "/list/" + collection + "/" + id, "list", nil
	case "thesportsdb.get_schedule":
		entity, err := enum("entity", "league", "team", "venue")
		if err != nil {
			return "", "", err
		}
		direction, err := enum("direction", "next", "previous")
		if err != nil {
			return "", "", err
		}
		id, err := segment("id")
		if err != nil {
			return "", "", err
		}
		return "/schedule/" + direction + "/" + entity + "/" + id, "schedule", nil
	case "thesportsdb.get_team_season_schedule":
		id, err := segment("id")
		if err != nil {
			return "", "", err
		}
		return "/schedule/full/team/" + id, "schedule", nil
	case "thesportsdb.get_league_season_schedule":
		id, err := segment("id")
		if err != nil {
			return "", "", err
		}
		season, err := segment("season")
		if err != nil {
			return "", "", err
		}
		return "/schedule/league/" + id + "/" + season, "schedule", nil
	case "thesportsdb.get_livescores":
		filter := "all"
		if value := strings.TrimSpace(providers.ProviderOptionalString(input, "filter")); value != "" {
			filter = value
		}
		if filter == "." || filter == ".." {
			return "", "", contract.Errorf(contract.ErrInvalidInput, "filter must not be empty or a dot segment.")
		}
		return "/livescore/" + providers.JSEncode(filter), "livescore", nil
	default:
		return "", "", contract.Errorf(contract.ErrActionNotFound, "Action %s is not supported.", action)
	}
}
