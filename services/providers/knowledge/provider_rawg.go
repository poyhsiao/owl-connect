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

const rawgAPIBaseURL = "https://api.rawg.io/api"

type rawgExecutor struct {
	client  *http.Client
	baseURL string
}

func NewRawgExecutor() *rawgExecutor {
	return &rawgExecutor{client: http.DefaultClient, baseURL: rawgAPIBaseURL}
}

type rawgRoute struct {
	path      string
	suffix    string
	outputKey string
	list      bool
	pathParam string
	query     map[string]string
}

var rawgRoutes = map[string]rawgRoute{
	"rawg.list_games": {
		path: "/games", outputKey: "games", list: true,
		query: map[string]string{"search": "search", "page": "page", "pageSize": "page_size", "platforms": "platforms", "genres": "genres", "stores": "stores", "developers": "developers", "publishers": "publishers", "tags": "tags", "dates": "dates", "ordering": "ordering", "metacritic": "metacritic", "parentPlatforms": "parent_platforms", "searchExact": "search_exact", "searchPrecise": "search_precise", "excludeAdditions": "exclude_additions", "excludeParents": "exclude_parents", "excludeGameSeries": "exclude_game_series"},
	},
	"rawg.get_game":               {path: "/games/", pathParam: "gameId", outputKey: "game"},
	"rawg.list_platforms":         {path: "/platforms", outputKey: "platforms", list: true, query: rawgPagedQuery("ordering")},
	"rawg.get_platform":           {path: "/platforms/", pathParam: "platformId", outputKey: "platform"},
	"rawg.list_genres":            {path: "/genres", outputKey: "genres", list: true, query: rawgPagedQuery("ordering")},
	"rawg.get_genre":              {path: "/genres/", pathParam: "genreId", outputKey: "genre"},
	"rawg.list_stores":            {path: "/stores", outputKey: "stores", list: true, query: rawgPagedQuery("ordering")},
	"rawg.get_store":              {path: "/stores/", pathParam: "storeId", outputKey: "store"},
	"rawg.list_developers":        {path: "/developers", outputKey: "developers", list: true, query: rawgPagedQuery("")},
	"rawg.get_developer":          {path: "/developers/", pathParam: "developerId", outputKey: "developer"},
	"rawg.list_publishers":        {path: "/publishers", outputKey: "publishers", list: true, query: rawgPagedQuery("")},
	"rawg.get_publisher":          {path: "/publishers/", pathParam: "publisherId", outputKey: "publisher"},
	"rawg.list_tags":              {path: "/tags", outputKey: "tags", list: true, query: rawgPagedQuery("")},
	"rawg.get_tag":                {path: "/tags/", pathParam: "tagId", outputKey: "tag"},
	"rawg.list_parent_platforms":  {path: "/platforms/lists/parents", outputKey: "parentPlatforms", list: true, query: rawgPagedQuery("")},
	"rawg.list_game_screenshots":  {path: "/games/", suffix: "/screenshots", pathParam: "gameId", outputKey: "screenshots", list: true, query: rawgPagedQuery("")},
	"rawg.list_game_stores":       {path: "/games/", suffix: "/stores", pathParam: "gameId", outputKey: "stores", list: true, query: rawgPagedQuery("")},
	"rawg.list_game_additions":    {path: "/games/", suffix: "/additions", pathParam: "gameId", outputKey: "additions", list: true, query: rawgPagedQuery("")},
	"rawg.list_game_series":       {path: "/games/", suffix: "/game-series", pathParam: "gameId", outputKey: "seriesGames", list: true, query: rawgPagedQuery("")},
	"rawg.list_game_movies":       {path: "/games/", suffix: "/movies", pathParam: "gameId", outputKey: "movie"},
	"rawg.list_game_reddit_posts": {path: "/games/", suffix: "/reddit", pathParam: "gameId", outputKey: "post"},
}

func rawgPagedQuery(ordering string) map[string]string {
	out := map[string]string{"page": "page", "pageSize": "page_size"}
	if ordering != "" {
		out["ordering"] = ordering
	}

	return out
}

func (e *rawgExecutor) Execute(ctx context.Context, req contract.ExecuteRequest) (any, error) {
	route, ok := rawgRoutes[req.ActionID]
	if !ok {
		return nil, contract.Errorf(contract.ErrActionNotFound, "Action %s is not supported.", req.ActionID)
	}
	secret, err := providers.ParseAPIKeyCredential(req.Credentials, "RAWG")
	if err != nil {
		return nil, err
	}
	input := req.Input
	if input == nil {
		input = map[string]any{}
	}
	path := route.path
	if route.pathParam != "" {
		segment, err := rawgPathSegment(input, route.pathParam)
		if err != nil {
			return nil, err
		}
		path += segment + route.suffix
	}
	query := url.Values{}
	for inputKey, queryKey := range route.query {
		if value, ok := input[inputKey]; ok && value != nil {
			query.Set(queryKey, providers.ProviderStringValue(value))
		}
	}
	target := e.baseURL + path + "?key=" + providers.JSEncode(secret)
	if len(query) > 0 {
		target += "&" + query.Encode()
	}
	raw, status, err := providers.DoProviderCall(ctx, e.client, providers.ProviderCall{
		Method: http.MethodGet,
		URL:    target,
	})
	if err != nil {
		return nil, providers.ProviderRedactAll(err, secret)
	}
	payload, parseErr := providers.ProviderJSONValue(raw)
	if status < 200 || status >= 300 {
		return nil, providers.ProviderRedactError(rawgStatusError(status, payload), secret)
	}
	if parseErr != nil {
		return nil, providers.ProviderRedactError(parseErr, secret)
	}
	record, ok := payload.(map[string]any)
	if !ok {
		return nil, contract.Errorf(contract.ErrProviderRequest, "RAWG returned an invalid payload.")
	}
	if route.list {
		results, ok := record["results"].([]any)
		if !ok {
			return nil, contract.Errorf(contract.ErrProviderRequest, "RAWG response is missing results.")
		}
		return map[string]any{
			"count":         providers.ProviderNullableNumber(record["count"]),
			"next":          providers.ProviderNullableString(record["next"]),
			"previous":      providers.ProviderNullableString(record["previous"]),
			route.outputKey: results,
		}, nil
	}

	return map[string]any{route.outputKey: record}, nil
}

func rawgPathSegment(input map[string]any, name string) (string, error) {
	if name == "gameId" {
		if text, ok := input[name].(string); ok && strings.TrimSpace(text) != "" {
			return providers.JSEncode(strings.TrimSpace(text)), nil
		}
	}
	value, ok, err := providers.ProviderOptionalNumber(input, name)
	if err != nil || !ok || value < 1 || value != float64(int(value)) {
		return "", contract.Errorf(contract.ErrInvalidInput, "%s must be a non-empty string or positive integer.", name)
	}

	return strconv.Itoa(int(value)), nil
}

func rawgStatusError(status int, payload any) error {
	message := ""
	if record, ok := payload.(map[string]any); ok {
		message, _ = record["error"].(string)
	}
	if message == "" {
		message = "RAWG request failed with HTTP " + strconv.Itoa(status) + "."
	}

	return providers.ProviderStatusError(status, message)
}
