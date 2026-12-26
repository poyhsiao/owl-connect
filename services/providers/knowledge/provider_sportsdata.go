package knowledge

import (
	"context"
	"net/http"
	"net/url"

	"app/services/contract"
	"app/services/providers"
)

const (
	sportsdataAPIBaseURL   = "https://api.sportsdata.io"
	sportsdataAPIKeyHeader = "Ocp-Apim-Subscription-Key"
)

type sportsdataExecutor struct {
	client  *http.Client
	baseURL string
}

func NewSportsdataExecutor() *sportsdataExecutor {
	return &sportsdataExecutor{client: http.DefaultClient, baseURL: sportsdataAPIBaseURL}
}

func (e *sportsdataExecutor) Execute(ctx context.Context, req contract.ExecuteRequest) (any, error) {
	apiKey, err := providers.ProviderAPIKey(req.Credentials, "SportsDataIO", true)
	if err != nil {
		return nil, err
	}
	input := req.Input
	if input == nil {
		input = map[string]any{}
	}
	var path, field string
	switch req.ActionID {
	case "sportsdata.list_sports":
		path, field = "/sports", "sports"
	case "sportsdata.list_competitions":
		sport, err := providers.ProviderInputString(input, "sport")
		if err != nil {
			return nil, err
		}
		path, field = "/"+url.PathEscape(sport)+"/competitions", "competitions"
	case "sportsdata.list_seasons":
		sport, err := providers.ProviderInputString(input, "sport")
		if err != nil {
			return nil, err
		}
		competition, err := providers.ProviderInputString(input, "competition")
		if err != nil {
			return nil, err
		}
		path, field = "/"+url.PathEscape(sport)+"/"+url.PathEscape(competition)+"/seasons", "seasons"
	case "sportsdata.list_phases":
		sport, competition, seasonID, err := sportsdataSeasonInput(input)
		if err != nil {
			return nil, err
		}
		path, field = "/"+url.PathEscape(sport)+"/"+url.PathEscape(competition)+"/phases/"+url.PathEscape(seasonID), "phases"
	case "sportsdata.list_teams":
		sport, competition, seasonID, err := sportsdataSeasonInput(input)
		if err != nil {
			return nil, err
		}
		path, field = "/"+url.PathEscape(sport)+"/"+url.PathEscape(competition)+"/teams/"+url.PathEscape(seasonID), "teams"
	case "sportsdata.list_athletes":
		sport, competition, err := sportsdataCompetitionInput(input)
		if err != nil {
			return nil, err
		}
		path, field = "/"+url.PathEscape(sport)+"/"+url.PathEscape(competition)+"/athletes", "athletes"
	case "sportsdata.list_venues":
		sport, competition, err := sportsdataCompetitionInput(input)
		if err != nil {
			return nil, err
		}
		path, field = "/"+url.PathEscape(sport)+"/"+url.PathEscape(competition)+"/venues", "venues"
	case "sportsdata.list_event_schedule_by_date":
		sport, competition, err := sportsdataCompetitionInput(input)
		if err != nil {
			return nil, err
		}
		date, err := providers.ProviderInputString(input, "date")
		if err != nil {
			return nil, err
		}
		path, field = "/"+url.PathEscape(sport)+"/"+url.PathEscape(competition)+"/event-schedules/by-date/"+url.PathEscape(date), "events"
	case "sportsdata.list_event_schedule_by_phase":
		sport, competition, err := sportsdataCompetitionInput(input)
		if err != nil {
			return nil, err
		}
		phaseID, err := providers.ProviderInputString(input, "phaseId")
		if err != nil {
			return nil, err
		}
		path, field = "/"+url.PathEscape(sport)+"/"+url.PathEscape(competition)+"/event-schedules/by-phase/"+url.PathEscape(phaseID), "events"
	case "sportsdata.list_event_results_by_date":
		sport, competition, err := sportsdataCompetitionInput(input)
		if err != nil {
			return nil, err
		}
		date, err := providers.ProviderInputString(input, "date")
		if err != nil {
			return nil, err
		}
		path, field = "/"+url.PathEscape(sport)+"/"+url.PathEscape(competition)+"/event-results/by-date/"+url.PathEscape(date), "events"
	case "sportsdata.list_live_event_results_by_date":
		sport, competition, err := sportsdataCompetitionInput(input)
		if err != nil {
			return nil, err
		}
		date, err := providers.ProviderInputString(input, "date")
		if err != nil {
			return nil, err
		}
		path, field = "/"+url.PathEscape(sport)+"/"+url.PathEscape(competition)+"/event-results-live/by-date/"+url.PathEscape(date), "events"
	default:
		return nil, contract.Errorf(contract.ErrActionNotFound, "Action %s is not supported.", req.ActionID)
	}

	raw, status, err := providers.DoProviderCall(ctx, e.client, providers.ProviderCall{
		Method: http.MethodGet,
		URL:    e.baseURL + path,
		Headers: map[string]string{
			"accept":               "application/json",
			sportsdataAPIKeyHeader: apiKey,
		},
	})
	if err != nil {
		return nil, providers.ProviderRedactError(err, apiKey)
	}
	if status < 200 || status >= 300 {
		message := providers.ProviderJSONErrorMessage(raw, "message", "Message", "error", "Error")
		if message == "" {
			message = "SportsDataIO request failed"
		}
		return nil, providers.ProviderRedactError(providers.ProviderStatusError(status, message), apiKey)
	}
	items, err := providers.ProviderJSONArray(raw, "SportsDataIO response")
	if err != nil {
		return nil, err
	}

	return map[string]any{field: items}, nil
}

func sportsdataCompetitionInput(input map[string]any) (string, string, error) {
	sport, err := providers.ProviderInputString(input, "sport")
	if err != nil {
		return "", "", err
	}
	competition, err := providers.ProviderInputString(input, "competition")
	if err != nil {
		return "", "", err
	}
	return sport, competition, nil
}

func sportsdataSeasonInput(input map[string]any) (string, string, string, error) {
	sport, competition, err := sportsdataCompetitionInput(input)
	if err != nil {
		return "", "", "", err
	}
	seasonID, err := providers.ProviderInputString(input, "seasonId")
	if err != nil {
		return "", "", "", err
	}
	return sport, competition, seasonID, nil
}
