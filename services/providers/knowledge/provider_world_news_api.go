package knowledge

import (
	"context"
	"net/http"
	"strconv"
	"strings"

	"app/services/contract"
	"app/services/providers"
)

const worldNewsAPIAPIBaseURL = "https://api.worldnewsapi.com"

type worldNewsAPIExecutor struct {
	client  *http.Client
	baseURL string
}

func NewWorldNewsApiExecutor() *worldNewsAPIExecutor {
	return &worldNewsAPIExecutor{client: http.DefaultClient, baseURL: worldNewsAPIAPIBaseURL}
}

var worldNewsAPIQueryMap = map[string]string{
	"sourceCountries":     "source-countries",
	"earliestPublishDate": "earliest-publish-date",
	"latestPublishDate":   "latest-publish-date",
	"newsSources":         "news-sources",
	"locationFilter":      "location-filter",
	"sortDirection":       "sort-direction",
	"minSentiment":        "min-sentiment",
	"maxSentiment":        "max-sentiment",
	"sourceCountry":       "source-country",
}

var worldNewsAPIRoutes = map[string]providers.RESTRoute{
	"world_news_api.search_news": {
		Method: http.MethodGet, Path: "/search-news",
		Query: []string{
			"text", "language", "source-countries", "categories", "earliest-publish-date",
			"latest-publish-date", "news-sources", "authors", "location-filter", "entities",
			"sort", "sort-direction", "min-sentiment", "max-sentiment", "offset", "number",
		},
	},
	"world_news_api.get_top_news": {
		Method: http.MethodGet, Path: "/top-news",
		Required: []string{"sourceCountry"},
		Query:    []string{"source-country", "language", "date"},
	},
	"world_news_api.retrieve_news": {
		Method: http.MethodGet, Path: "/retrieve-news",
		Required: []string{"ids"},
	},
	"world_news_api.search_news_sources": {
		Method: http.MethodGet, Path: "/search-news-sources",
		Query: []string{"name", "language", "source-country"},
	},
	"world_news_api.get_geo_coordinates": {
		Method: http.MethodGet, Path: "/geo-coordinates",
		Required: []string{"location"},
		Query:    []string{"location", "language"},
	},
}

func (e *worldNewsAPIExecutor) Execute(ctx context.Context, req contract.ExecuteRequest) (any, error) {
	return providers.ExecuteREST(ctx, e.client, providers.RESTSpec{
		Label:   "World News API",
		BaseURL: e.baseURL,
		Auth:    providers.APIKeyHeader("x-api-key", ""),
		Routes:  worldNewsAPIRoutes,
		Validate: func(action string, input map[string]any) error {
			switch action {
			case "world_news_api.search_news":
				for _, key := range []string{
					"text", "language", "sourceCountries", "categories", "earliestPublishDate",
					"latestPublishDate", "newsSources", "authors", "locationFilter", "entities",
					"minSentiment", "maxSentiment",
				} {
					if providers.ProviderOptionalString(input, key) != "" || input[key] != nil {
						return nil
					}
				}
				return contract.Errorf(contract.ErrInvalidInput, "search_news requires at least one search filter.")
			case "world_news_api.search_news_sources":
				for _, key := range []string{"name", "language", "sourceCountry"} {
					if providers.ProviderOptionalString(input, key) != "" {
						return nil
					}
				}
				return contract.Errorf(contract.ErrInvalidInput, "search_news_sources requires name, language, or sourceCountry.")
			case "world_news_api.retrieve_news":
				items, ok := input["ids"].([]any)
				if !ok || len(items) == 0 {
					return contract.Errorf(contract.ErrInvalidInput, "ids must contain at least one integer.")
				}
				for _, item := range items {
					if _, ok := providers.ProviderInteger(item); !ok {
						return contract.Errorf(contract.ErrInvalidInput, "ids must contain integers.")
					}
				}
			}
			return nil
		},
		ExtraQuery: func(action string, input map[string]any) map[string]string {
			extra := map[string]string{}
			if action == "world_news_api.retrieve_news" {
				items, _ := input["ids"].([]any)
				ids := make([]string, 0, len(items))
				for _, item := range items {
					if value, ok := providers.ProviderInteger(item); ok {
						ids = append(ids, strconv.Itoa(value))
					}
				}
				extra["ids"] = strings.Join(ids, ",")
				return extra
			}
			for inputKey, queryKey := range worldNewsAPIQueryMap {
				if value, ok := input[inputKey]; ok && value != nil {
					extra[queryKey] = providers.ProviderStringValue(value)
				}
			}
			return extra
		},
		Message: func(payload any, _ int) string {
			return providers.ProviderErrorMessage(payload)
		},
	}, req)
}
