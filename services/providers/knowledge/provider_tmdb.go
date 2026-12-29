package knowledge

import (
	"context"
	"net/http"

	"app/services/contract"
	"app/services/providers"
)

const tmdbBaseURL = "https://api.themoviedb.org"

type tmdbExecutor struct {
	client  *http.Client
	baseURL string
}

func NewTmdbExecutor() *tmdbExecutor {
	return &tmdbExecutor{client: http.DefaultClient, baseURL: tmdbBaseURL}
}

func (e *tmdbExecutor) Execute(ctx context.Context, req contract.ExecuteRequest) (any, error) {
	spec := providers.RESTSpec{
		Label:   "TMDB",
		BaseURL: e.baseURL,
		Auth:    providers.APIKeyHeader("Authorization", "Bearer "),
		Headers: map[string]string{"accept": "application/json"},
		Message: func(payload any, _ int) string {
			record, ok := payload.(map[string]any)
			if ok {
				if message, ok := record["status_message"].(string); ok && message != "" {
					return message
				}
			}
			return providers.ProviderRESTPayloadMessage(payload)
		},
		StatusError: func(status int, message string) error {
			if status == http.StatusTooManyRequests {
				return providers.ProviderStatusError(http.StatusTooManyRequests, message)
			}
			if status >= 400 && status < 500 {
				return contract.Errorf(contract.ErrInvalidInput, "%s", message)
			}
			return providers.ProviderStatusError(http.StatusBadGateway, message)
		},
		Prepare: func(_ string, input map[string]any) (map[string]any, error) {
			out := map[string]any{}
			for key, value := range input {
				out[key] = value
			}
			if value, ok := input["includeAdult"]; ok {
				out["include_adult"] = value
			}
			if value, ok := input["primaryReleaseYear"]; ok {
				out["primary_release_year"] = value
			}
			if value, ok := input["firstAirDateYear"]; ok {
				out["first_air_date_year"] = value
			}
			return out, nil
		},
		Validate: func(action string, input map[string]any) error {
			switch action {
			case "tmdb.get_movie", "tmdb.get_tv", "tmdb.get_person":
				key := "movieId"
				if action == "tmdb.get_tv" {
					key = "tvId"
				} else if action == "tmdb.get_person" {
					key = "personId"
				}
				id, ok, err := providers.ProviderOptionalInt(input, key)
				if err != nil || !ok || id <= 0 {
					return contract.Errorf(contract.ErrInvalidInput, "%s must be a positive integer.", key)
				}
			case "tmdb.search_movie", "tmdb.search_tv":
				if _, err := providers.ProviderInputString(input, "query"); err != nil {
					return err
				}
			case "tmdb.list_trending":
				if mediaType := providers.ProviderOptionalString(input, "mediaType"); mediaType != "" {
					switch mediaType {
					case "all", "movie", "tv", "person":
					default:
						return contract.Errorf(contract.ErrInvalidInput, "mediaType must be one of: all, movie, tv, person.")
					}
				}
				if timeWindow := providers.ProviderOptionalString(input, "timeWindow"); timeWindow != "" {
					if timeWindow != "day" && timeWindow != "week" {
						return contract.Errorf(contract.ErrInvalidInput, "timeWindow must be one of: day, week.")
					}
				}
			}
			return nil
		},
		ResolvePath: func(action, path string, input map[string]any) (string, error) {
			if action == "tmdb.list_trending" {
				mediaType := providers.ProviderOptionalString(input, "mediaType")
				if mediaType == "" {
					mediaType = "all"
				}
				timeWindow := providers.ProviderOptionalString(input, "timeWindow")
				if timeWindow == "" {
					timeWindow = "day"
				}
				return "/3/trending/" + providers.JSEncode(mediaType) + "/" + providers.JSEncode(timeWindow), nil
			}
			return path, nil
		},
		Routes: map[string]providers.RESTRoute{
			"tmdb.get_configuration": {Path: "/3/configuration"},
			"tmdb.get_movie":         {Path: "/3/movie/{movieId}", PathParams: map[string]string{"movieId": "movieId"}, Query: []string{"language"}},
			"tmdb.get_tv":            {Path: "/3/tv/{tvId}", PathParams: map[string]string{"tvId": "tvId"}, Query: []string{"language"}},
			"tmdb.get_person":        {Path: "/3/person/{personId}", PathParams: map[string]string{"personId": "personId"}, Query: []string{"language"}},
			"tmdb.list_trending":     {Path: "/3/trending/all/day", Query: []string{"language"}},
			"tmdb.search_movie": {
				Path: "/3/search/movie",
				Query: []string{
					"query", "language", "page", "include_adult", "year", "primary_release_year", "region",
				},
			},
			"tmdb.search_tv": {
				Path: "/3/search/tv",
				Query: []string{
					"query", "language", "page", "include_adult", "year", "first_air_date_year",
				},
			},
		},
	}

	return providers.ExecuteREST(ctx, e.client, spec, req)
}
