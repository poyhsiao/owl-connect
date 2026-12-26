package knowledge

import (
	"context"
	"net/http"
	"net/url"

	"app/services/contract"
	"app/services/providers"
)

const collegeFootballDataAPIBaseURL = "https://api.collegefootballdata.com"

// CollegeFootballDataExecutor implements CollegeFootballData info, conference, team, venue and game actions.
type CollegeFootballDataExecutor struct {
	client  *http.Client
	baseURL string
}

func NewCollegeFootballDataExecutor() *CollegeFootballDataExecutor {
	return &CollegeFootballDataExecutor{client: http.DefaultClient, baseURL: collegeFootballDataAPIBaseURL}
}

func (e *CollegeFootballDataExecutor) Execute(ctx context.Context, req contract.ExecuteRequest) (any, error) {
	var path, key string
	var query url.Values
	switch req.ActionID {
	case "college_football_data.get_info":
		path, key = "/info", "info"
	case "college_football_data.list_conferences":
		path, key = "/conferences", "conferences"
	case "college_football_data.list_teams":
		path, key = "/teams", "teams"
		query = collegeFootballDataQuery(req.Input, []string{"conference"}, []string{"year"})
	case "college_football_data.list_venues":
		path, key = "/venues", "venues"
	case "college_football_data.list_games":
		_, hasYear := req.Input["year"]
		_, hasID := req.Input["id"]
		if !hasYear && !hasID {
			return nil, contract.Errorf(contract.ErrInvalidInput, "Either year or id is required when listing CollegeFootballData games.")
		}
		path, key = "/games", "games"
		query = collegeFootballDataQuery(req.Input,
			[]string{"seasonType", "classification", "team", "home", "away", "conference"},
			[]string{"year", "week", "id"},
		)
	default:
		return nil, contract.Errorf(contract.ErrActionNotFound, "Action %s is not supported.", req.ActionID)
	}

	auth, secret, err := providers.ResolveAPIKeySecret(req.Credentials, "CollegeFootballData", providers.APIKeyHeader("authorization", "Bearer "))
	if err != nil {
		return nil, err
	}
	payload, err := providers.DoJSONAPIRequest(ctx, e.client, auth, secret, "CollegeFootballData", providers.JSONAPIRequest{
		Method:             http.MethodGet,
		BaseURL:            e.baseURL,
		Path:               path,
		Query:              query,
		ErrorMessageFields: []string{"message", "error", "title"},
	})
	if err != nil {
		return nil, err
	}
	if key == "info" {
		if payload == nil {
			return map[string]any{"info": nil}, nil
		}
		record, ok := payload.(map[string]any)
		if !ok {
			return nil, contract.Errorf(contract.ErrProviderRequest, "CollegeFootballData returned invalid info.")
		}
		return map[string]any{"info": map[string]any{
			"patronLevel":    providers.ProviderNullableNumber(record["patronLevel"]),
			"remainingCalls": providers.ProviderNullableNumber(record["remainingCalls"]),
		}}, nil
	}
	items, ok := payload.([]any)
	if !ok {
		return nil, contract.Errorf(contract.ErrProviderRequest, "CollegeFootballData returned an invalid list.")
	}
	objects := make([]any, 0, len(items))
	for _, item := range items {
		if record, ok := item.(map[string]any); ok {
			objects = append(objects, record)
		}
	}

	return map[string]any{key: objects}, nil
}

func collegeFootballDataQuery(input map[string]any, strings, numbers []string) url.Values {
	query := url.Values{}
	for _, name := range strings {
		if value := providers.ProviderOptionalString(input, name); value != "" {
			query.Set(name, value)
		}
	}
	for _, name := range numbers {
		if value := providers.ProviderStringValue(input[name]); value != "" {
			query.Set(name, value)
		}
	}

	return query
}
