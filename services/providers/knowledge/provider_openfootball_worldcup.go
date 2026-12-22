package knowledge

import (
	"context"
	"fmt"
	"net/http"
	"strconv"
	"strings"

	"app/services/contract"
	"app/services/providers"
)

var openFootballWorldCupBaseURLs = []string{
	"https://cdn.jsdelivr.net/gh/openfootball/worldcup.json@master",
	"https://esm.sh/gh/openfootball/worldcup.json@master",
	"https://raw.githubusercontent.com/openfootball/worldcup.json/master",
}

// openFootballWorldCupExecutor implements the static OpenFootball World Cup
// JSON dataset actions across its ordered mirrors.
type openFootballWorldCupExecutor struct {
	client   *http.Client
	baseURLs []string
}

func NewOpenFootballWorldCupExecutor() *openFootballWorldCupExecutor {
	return &openFootballWorldCupExecutor{client: http.DefaultClient, baseURLs: openFootballWorldCupBaseURLs}
}

func (e *openFootballWorldCupExecutor) Execute(ctx context.Context, req contract.ExecuteRequest) (any, error) {
	var fileName, kind, label string
	switch req.ActionID {
	case "openfootball_worldcup.list_matches":
		fileName, kind, label = "worldcup.json", "matches", "matches"
	case "openfootball_worldcup.list_groups":
		fileName, kind, label = "worldcup.groups.json", "groups", "groups"
	case "openfootball_worldcup.list_teams":
		fileName, kind, label = "worldcup.teams.json", "teams", "teams"
	case "openfootball_worldcup.list_stadiums":
		fileName, kind, label = "worldcup.stadiums.json", "stadiums", "stadiums"
	case "openfootball_worldcup.list_squads":
		fileName, kind, label = "worldcup.squads.json", "squads", "squads"
	case "openfootball_worldcup.list_qualification_playoffs":
		fileName, kind, label = "worldcup.quali_playoffs.json", "qualiPlayoffs", "qualification playoffs"
	default:
		return nil, contract.Errorf(contract.ErrActionNotFound, "Action %s is not supported.", req.ActionID)
	}

	season, ok, err := providers.ProviderOptionalInt(req.Input, "season")
	if err != nil {
		return nil, err
	}
	if !ok {
		return nil, contract.Errorf(contract.ErrInvalidInput, "season is required.")
	}

	payload, sourceURL, err := e.requestDataset(ctx, season, fileName, kind)
	if err != nil {
		return nil, err
	}

	return openFootballWorldCupResult(kind, label, season, payload, sourceURL)
}

// requestDataset tries each mirror in order. A 404 is remapped to 400 and
// stops the fallback, matching the upstream executor.
func (e *openFootballWorldCupExecutor) requestDataset(ctx context.Context, season int, fileName, kind string) (any, string, error) {
	label := "OpenFootball " + kind
	var lastErr error
	for _, base := range e.baseURLs {
		sourceURL := strings.TrimRight(base, "/") + "/" + strconv.Itoa(season) + "/" + fileName
		raw, status, err := providers.DoProviderCall(ctx, e.client, providers.ProviderCall{Method: http.MethodGet, URL: sourceURL})
		if err != nil {
			lastErr = err
			continue
		}
		if status == http.StatusNotFound || status == http.StatusBadRequest {
			return nil, "", providers.ProviderStatusError(http.StatusBadRequest, fmt.Sprintf("%s request failed with %d", label, status))
		}
		if status < 200 || status >= 300 {
			lastErr = providers.ProviderStatusError(status, fmt.Sprintf("%s request failed with %d", label, status))
			continue
		}
		payload, err := providers.ProviderJSONValue(raw)
		if err != nil {
			lastErr = err
			continue
		}
		if payload == nil {
			lastErr = contract.Errorf(contract.ErrProviderRequest, "%s returned invalid JSON.", label)
			continue
		}

		return payload, sourceURL, nil
	}
	if lastErr != nil {
		return nil, "", lastErr
	}

	return nil, "", contract.Errorf(contract.ErrProviderRequest, "%s request failed.", label)
}

func openFootballWorldCupResult(kind, label string, season int, payload any, sourceURL string) (any, error) {
	switch kind {
	case "teams", "squads":
		list := []any{}
		if values, ok := payload.([]any); ok {
			list = values
		}

		return map[string]any{kind: list, "sourceUrl": sourceURL}, nil
	}

	record, ok := payload.(map[string]any)
	if !ok {
		return nil, contract.Errorf(contract.ErrProviderRequest, "OpenFootball %s response was not an object.", label)
	}
	field := kind
	if kind == "qualiPlayoffs" {
		field = "matches"
	}
	name, _ := record["name"].(string)
	if name == "" {
		name = "World Cup " + strconv.Itoa(season)
		if kind == "qualiPlayoffs" {
			name += " Qualifying"
		}
	}
	list := []any{}
	if values, ok := record[field].([]any); ok {
		list = values
	}

	return map[string]any{
		"tournament": map[string]any{"name": name},
		field:        list,
		"sourceUrl":  sourceURL,
	}, nil
}
