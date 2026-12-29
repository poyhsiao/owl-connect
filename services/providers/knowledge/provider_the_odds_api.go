package knowledge

import (
	"context"
	"net/http"
	"strings"

	"app/services/contract"
	"app/services/providers"
)

const theOddsAPIBaseURL = "https://api.the-odds-api.com/v4"

type theOddsAPIExecutor struct {
	client  *http.Client
	baseURL string
}

func NewTheOddsAPIExecutor() *theOddsAPIExecutor {
	return &theOddsAPIExecutor{client: http.DefaultClient, baseURL: theOddsAPIBaseURL}
}

func (e *theOddsAPIExecutor) Execute(ctx context.Context, req contract.ExecuteRequest) (any, error) {
	spec := providers.RESTSpec{
		Label:   "The Odds API",
		BaseURL: e.baseURL,
		Auth:    providers.APIKeyQuery("apiKey"),
		Headers: map[string]string{"accept": "application/json"},
		Message: func(payload any, _ int) string { return providers.ProviderRESTPayloadMessage(payload) },
		Validate: func(action string, input map[string]any) error {
			if action == "the_odds_api.get_event_odds" || action == "the_odds_api.list_event_markets" {
				for _, key := range []string{"sport", "eventId"} {
					if _, err := providers.ProviderInputString(input, key); err != nil {
						return err
					}
				}
			} else if action != "the_odds_api.list_sports" {
				if _, err := providers.ProviderInputString(input, "sport"); err != nil {
					return err
				}
			}
			return nil
		},
		ExtraQuery: func(action string, input map[string]any) map[string]string {
			query := map[string]string{}
			sets := map[string][]string{
				"the_odds_api.list_sports":        {"all"},
				"the_odds_api.get_odds":           {"regions", "markets", "dateFormat", "oddsFormat", "eventIds", "bookmakers", "commenceTimeFrom", "commenceTimeTo", "includeLinks", "includeSids", "includeBetLimits", "includeRotationNumbers"},
				"the_odds_api.get_scores":         {"daysFrom", "dateFormat", "eventIds"},
				"the_odds_api.list_events":        {"dateFormat", "eventIds", "commenceTimeFrom", "commenceTimeTo", "includeRotationNumbers"},
				"the_odds_api.get_event_odds":     {"regions", "markets", "dateFormat", "oddsFormat", "bookmakers", "includeLinks", "includeSids", "includeBetLimits", "includeMultipliers"},
				"the_odds_api.list_event_markets": {"regions", "bookmakers", "dateFormat"},
			}
			for _, key := range sets[action] {
				if value, ok := input[key]; ok && value != nil {
					if list, ok := value.([]any); ok {
						parts := make([]string, 0, len(list))
						for _, item := range list {
							parts = append(parts, providers.ProviderQueryString(item))
						}
						query[key] = strings.Join(parts, ",")
					} else {
						query[key] = providers.ProviderQueryString(value)
					}
				}
			}
			return query
		},
		ResolvePath: func(_, path string, input map[string]any) (string, error) {
			if !strings.Contains(path, "__SPORT__") && !strings.Contains(path, "__EVENT__") {
				return path, nil
			}
			sport, err := providers.ProviderInputString(input, "sport")
			if err != nil {
				return "", err
			}
			path = strings.ReplaceAll(path, "__SPORT__", providers.JSEncode(sport))
			if strings.Contains(path, "__EVENT__") {
				event, err := providers.ProviderInputString(input, "eventId")
				if err != nil {
					return "", err
				}
				path = strings.ReplaceAll(path, "__EVENT__", providers.JSEncode(event))
			}
			return path, nil
		},
		Transform: func(action string, payload any, headers http.Header, _ map[string]any) (any, error) {
			quota := map[string]any{}
			for src, dst := range map[string]string{
				"x-requests-remaining": "requestsRemaining", "x-requests-used": "requestsUsed", "x-requests-last": "requestsLast",
			} {
				if value := headers.Get(src); value != "" {
					quota[dst] = value
				}
			}
			key := map[string]string{
				"the_odds_api.list_sports": "sports", "the_odds_api.get_odds": "odds",
				"the_odds_api.get_scores": "scores", "the_odds_api.list_events": "events",
				"the_odds_api.get_event_odds": "eventOdds", "the_odds_api.list_event_markets": "eventMarkets",
				"the_odds_api.list_participants": "participants",
			}[action]
			return map[string]any{key: payload, "quota": quota}, nil
		},
		Routes: map[string]providers.RESTRoute{
			"the_odds_api.list_sports":        {Path: "/sports"},
			"the_odds_api.get_odds":           {Path: "/sports/__SPORT__/odds"},
			"the_odds_api.get_scores":         {Path: "/sports/__SPORT__/scores"},
			"the_odds_api.list_events":        {Path: "/sports/__SPORT__/events"},
			"the_odds_api.get_event_odds":     {Path: "/sports/__SPORT__/events/__EVENT__/odds"},
			"the_odds_api.list_event_markets": {Path: "/sports/__SPORT__/events/__EVENT__/markets"},
			"the_odds_api.list_participants":  {Path: "/sports/__SPORT__/participants"},
		},
	}

	return providers.ExecuteREST(ctx, e.client, spec, req)
}
