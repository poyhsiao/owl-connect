package knowledge

import (
	"context"
	"net/http"
	"net/url"
	"strings"

	"app/services/contract"
	"app/services/providers"
)

const listennotesAPIBaseURL = "https://listen-api.listennotes.com/api/v2"

type listennotesExecutor struct {
	client  *http.Client
	baseURL string
}

func NewListennotesExecutor() *listennotesExecutor {
	return &listennotesExecutor{client: http.DefaultClient, baseURL: listennotesAPIBaseURL}
}

func (e *listennotesExecutor) Execute(ctx context.Context, req contract.ExecuteRequest) (any, error) {
	switch req.ActionID {
	case "listennotes.search", "listennotes.typeahead", "listennotes.get_podcast",
		"listennotes.get_episode", "listennotes.get_best_podcasts", "listennotes.get_genres",
		"listennotes.get_regions", "listennotes.get_languages", "listennotes.get_related_podcasts":
	default:
		return nil, contract.Errorf(contract.ErrActionNotFound, "Action %s is not supported.", req.ActionID)
	}

	auth, secret, err := providers.ResolveAPIKeySecret(req.Credentials, "Listen Notes", providers.APIKeyHeader("X-ListenAPI-Key", ""))
	if err != nil {
		return nil, err
	}

	var path, resultKey string
	query := url.Values{}
	switch req.ActionID {
	case "listennotes.search":
		q, err := providers.ProviderInputString(req.Input, "q")
		if err != nil {
			return nil, err
		}
		resultType := providers.ProviderOptionalString(req.Input, "type")
		if resultType == "" {
			resultType = "podcast"
		}
		if resultType != "podcast" && resultType != "episode" {
			return nil, contract.Errorf(contract.ErrInvalidInput, "type must be podcast or episode.")
		}
		path = "/search"
		query.Set("q", q)
		query.Set("type", resultType)
		listennotesQuery(query, req.Input, map[string]string{
			"offset": "offset", "region": "region", "language": "language",
			"genreIds": "genre_ids", "pageSize": "page_size", "onlyIn": "only_in",
			"safeMode": "safe_mode", "sortByDate": "sort_by_date", "uniquePodcasts": "unique_podcasts",
		})
	case "listennotes.typeahead":
		q, err := providers.ProviderInputString(req.Input, "q")
		if err != nil {
			return nil, err
		}
		path, query = "/typeahead", url.Values{"q": {q}}
		listennotesQuery(query, req.Input, map[string]string{
			"safeMode": "safe_mode", "showGenres": "show_genres", "showPodcasts": "show_podcasts",
		})
	case "listennotes.get_podcast":
		id, err := providers.ProviderInputString(req.Input, "id")
		if err != nil {
			return nil, err
		}
		path = "/podcasts/" + providers.JSEncode(id)
		listennotesQuery(query, req.Input, map[string]string{"sort": "sort", "nextEpisodePubDate": "next_episode_pub_date"})
	case "listennotes.get_episode":
		id, err := providers.ProviderInputString(req.Input, "id")
		if err != nil {
			return nil, err
		}
		path, resultKey = "/episodes/"+providers.JSEncode(id), "episode"
	case "listennotes.get_best_podcasts":
		path = "/best_podcasts"
		listennotesQuery(query, req.Input, map[string]string{
			"page": "page", "sort": "sort", "region": "region", "genreId": "genre_id",
			"language": "language", "safeMode": "safe_mode", "publisherRegion": "publisher_region",
		})
	case "listennotes.get_genres":
		path = "/genres"
		listennotesQuery(query, req.Input, map[string]string{"topLevelOnly": "top_level_only"})
	case "listennotes.get_regions":
		path = "/regions"
	case "listennotes.get_languages":
		path = "/languages"
	case "listennotes.get_related_podcasts":
		id, err := providers.ProviderInputString(req.Input, "id")
		if err != nil {
			return nil, err
		}
		path = "/podcasts/" + providers.JSEncode(id) + "/recommendations"
		listennotesQuery(query, req.Input, map[string]string{"safeMode": "safe_mode"})
	}

	target := strings.TrimRight(e.baseURL, "/") + path
	if len(query) > 0 {
		target += "?" + query.Encode()
	}
	raw, status, err := providers.DoProviderCall(ctx, e.client, providers.ProviderCall{
		Method: http.MethodGet, URL: target, Headers: map[string]string{auth.HeaderName: auth.HeaderValue},
	})
	if err != nil {
		return nil, providers.ProviderRedactError(err, secret)
	}
	payload, parseErr := providers.ProviderJSONObject(raw, "Listen Notes response")
	if parseErr != nil {
		if status < 200 || status >= 300 {
			payload = map[string]any{"error": strings.TrimSpace(string(raw))}
		} else {
			return nil, contract.Errorf(contract.ErrProviderRequest, "Listen Notes response must be a JSON object.")
		}
	}
	if status < 200 || status >= 300 {
		message := providers.ProviderRedactKey(listennotesErrorMessage(payload, status), secret)
		return nil, providers.ProviderRedactError(providers.ProviderStatusError(status, message), secret)
	}
	if resultKey != "" {
		return map[string]any{resultKey: payload}, nil
	}
	if req.ActionID == "listennotes.search" {
		resultType := query.Get("type")
		result := map[string]any{
			"resultType": resultType, "took": payload["took"], "count": payload["count"],
			"total": payload["total"], "nextOffset": providers.ProviderNullableNumber(payload["next_offset"]),
		}
		results, _ := payload["results"].([]any)
		if results == nil {
			results = []any{}
		}
		result["results"] = results
		return result, nil
	}
	if req.ActionID == "listennotes.get_best_podcasts" {
		result := map[string]any{
			"id":       providers.ProviderNullableNumber(payload["id"]),
			"name":     providers.ProviderNullableString(payload["name"]),
			"parentId": providers.ProviderNullableNumber(payload["parent_id"]),
			"total":    payload["total"], "pageNumber": payload["page_number"],
			"hasNext": payload["has_next"] == true, "hasPrevious": payload["has_previous"] == true,
			"nextPageNumber":     providers.ProviderNullableNumber(payload["next_page_number"]),
			"previousPageNumber": providers.ProviderNullableNumber(payload["previous_page_number"]),
		}
		podcasts, _ := payload["podcasts"].([]any)
		if podcasts == nil {
			podcasts = []any{}
		}
		result["podcasts"] = podcasts
		return result, nil
	}
	switch req.ActionID {
	case "listennotes.typeahead":
		return map[string]any{
			"terms":    listennotesArray(payload["terms"]),
			"genres":   listennotesArray(payload["genres"]),
			"podcasts": listennotesArray(payload["podcasts"]),
		}, nil
	case "listennotes.get_genres":
		return map[string]any{"genres": listennotesArray(payload["genres"])}, nil
	case "listennotes.get_regions":
		return map[string]any{"regions": listennotesArray(payload["regions"])}, nil
	case "listennotes.get_languages":
		return map[string]any{"languages": listennotesArray(payload["languages"])}, nil
	case "listennotes.get_related_podcasts":
		return map[string]any{"recommendations": listennotesArray(payload["recommendations"])}, nil
	default:
		return map[string]any{
			"podcast":            payload,
			"episodes":           listennotesArray(payload["episodes"]),
			"nextEpisodePubDate": providers.ProviderNullableNumber(payload["next_episode_pub_date"]),
		}, nil
	}
}

func listennotesArray(value any) []any {
	items, _ := value.([]any)
	if items == nil {
		return []any{}
	}
	return items
}

func listennotesQuery(query url.Values, input map[string]any, fields map[string]string) {
	for inputKey, queryKey := range fields {
		value, ok := input[inputKey]
		if !ok || value == nil {
			continue
		}
		switch typed := value.(type) {
		case bool:
			if typed {
				query.Set(queryKey, "1")
			} else {
				query.Set(queryKey, "0")
			}
		case []any:
			parts := make([]string, 0, len(typed))
			for _, item := range typed {
				parts = append(parts, providers.ProviderStringValue(item))
			}
			if len(parts) > 0 {
				query.Set(queryKey, strings.Join(parts, ","))
			}
		default:
			if text := providers.ProviderStringValue(value); text != "" {
				query.Set(queryKey, text)
			}
		}
	}
}

func listennotesErrorMessage(payload map[string]any, status int) string {
	for _, key := range []string{"error", "message", "detail"} {
		if value := providers.ProviderOptionalString(payload, key); value != "" {
			return value
		}
	}
	return ""
}
