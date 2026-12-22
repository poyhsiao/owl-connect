package knowledge

import (
	"context"
	"encoding/json"
	"net/http"
	"net/url"
	"strconv"
	"strings"

	"app/services/contract"
	"app/services/providers"
)

const mediastackBaseURL = "https://api.mediastack.com/v1"

type mediastackExecutor struct {
	client  *http.Client
	baseURL string
}

func NewMediastackExecutor() *mediastackExecutor {
	return &mediastackExecutor{client: http.DefaultClient, baseURL: mediastackBaseURL}
}

func (e *mediastackExecutor) Execute(ctx context.Context, req contract.ExecuteRequest) (any, error) {
	switch req.ActionID {
	case "mediastack.search_news_sources", "mediastack.search_live_news":
	default:
		return nil, contract.Errorf(contract.ErrActionNotFound, "Action %s is not supported.", req.ActionID)
	}

	auth, err := providers.ResolveAPIKey(req.Credentials, "Mediastack", providers.APIKeyQuery("access_key"))
	if err != nil {
		return nil, err
	}

	query := url.Values{}
	query.Set(auth.QueryName, auth.QueryValue)
	path := "/news"
	switch req.ActionID {
	case "mediastack.search_news_sources":
		search, err := providers.ProviderInputString(req.Input, "search")
		if err != nil {
			return nil, err
		}
		path = "/sources"
		query.Set("search", search)
		for _, field := range []string{"countries", "languages", "categories"} {
			if value := strings.TrimSpace(providers.ProviderOptionalString(req.Input, field)); value != "" {
				query.Set(field, value)
			}
		}
		if limit, ok, err := providers.ProviderOptionalInt(req.Input, "limit"); err != nil {
			return nil, err
		} else if ok {
			query.Set("limit", strconv.Itoa(limit))
		}
		if offset, ok, err := providers.ProviderOptionalInt(req.Input, "offset"); err != nil {
			return nil, err
		} else if ok {
			query.Set("offset", strconv.Itoa(offset))
		}
	case "mediastack.search_live_news":
		for _, field := range []string{"keywords", "sources", "countries", "languages", "categories", "sort"} {
			if value := strings.TrimSpace(providers.ProviderOptionalString(req.Input, field)); value != "" {
				query.Set(field, value)
			}
		}
		if limit, ok, err := providers.ProviderOptionalInt(req.Input, "limit"); err != nil {
			return nil, err
		} else if ok {
			query.Set("limit", strconv.Itoa(limit))
		}
		if offset, ok, err := providers.ProviderOptionalInt(req.Input, "offset"); err != nil {
			return nil, err
		} else if ok {
			query.Set("offset", strconv.Itoa(offset))
		}
	}

	raw, status, err := providers.DoProviderCall(ctx, e.client, providers.ProviderCall{
		Method: http.MethodGet,
		URL:    e.baseURL + path + "?" + query.Encode(),
	})
	if err != nil {
		return nil, providers.ProviderRedactError(err, auth.QueryValue)
	}

	payload, err := mediastackPayload(raw)
	if err != nil {
		return nil, err
	}
	if _, isError := payload["error"].(map[string]any); status < 200 || status >= 300 || isError {
		message := mediastackErrorMessage(payload)
		if message == "" {
			message = "Mediastack request failed with status " + strconv.Itoa(status)
		}
		effectiveStatus := status
		if effectiveStatus >= 200 && effectiveStatus < 300 {
			effectiveStatus = http.StatusBadGateway
		}

		return nil, providers.ProviderStatusError(effectiveStatus, providers.ProviderRedactKey(message, auth.QueryValue))
	}

	pagination, err := mediastackPagination(payload)
	if err != nil {
		return nil, err
	}
	data, ok := payload["data"].([]any)
	if !ok {
		return nil, contract.Errorf(contract.ErrProviderRequest, "Mediastack response is missing data.")
	}

	if req.ActionID == "mediastack.search_news_sources" {
		sources := make([]any, 0, len(data))
		for _, item := range data {
			record, ok := item.(map[string]any)
			if !ok {
				return nil, contract.Errorf(contract.ErrProviderRequest, "Mediastack response is missing data.")
			}
			sources = append(sources, map[string]any{
				"id":          mediastackNullableString(record["id"]),
				"name":        mediastackNullableString(record["name"]),
				"description": mediastackNullableString(record["description"]),
				"category":    mediastackNullableString(record["category"]),
				"country":     mediastackNullableString(record["country"]),
				"language":    mediastackNullableString(record["language"]),
				"url":         mediastackNullableString(record["url"]),
			})
		}

		return map[string]any{"sources": sources, "pagination": pagination}, nil
	}

	articles := make([]any, 0, len(data))
	for _, item := range data {
		record, ok := item.(map[string]any)
		if !ok {
			return nil, contract.Errorf(contract.ErrProviderRequest, "Mediastack response is missing data.")
		}
		articles = append(articles, mediastackArticle(record))
	}

	return map[string]any{"articles": articles, "pagination": pagination}, nil
}

func mediastackPayload(raw []byte) (map[string]any, error) {
	if len(strings.TrimSpace(string(raw))) == 0 {
		return nil, contract.Errorf(contract.ErrProviderRequest, "Mediastack returned an empty response.")
	}
	var payload any
	if err := json.Unmarshal(raw, &payload); err != nil {
		return nil, contract.Errorf(contract.ErrProviderRequest, "Mediastack returned invalid JSON.")
	}
	object, ok := payload.(map[string]any)
	if !ok {
		return nil, contract.Errorf(contract.ErrProviderRequest, "Mediastack returned an invalid payload.")
	}

	return object, nil
}

func mediastackErrorMessage(payload map[string]any) string {
	if errorObject, ok := payload["error"].(map[string]any); ok {
		if message, ok := errorObject["message"].(string); ok && strings.TrimSpace(message) != "" {
			return message
		}
	}
	if message, ok := payload["message"].(string); ok && strings.TrimSpace(message) != "" {
		return message
	}

	return ""
}

func mediastackPagination(payload map[string]any) (map[string]any, error) {
	object, ok := payload["pagination"].(map[string]any)
	if !ok {
		return nil, contract.Errorf(contract.ErrProviderRequest, "Mediastack response is missing pagination.")
	}
	pagination := make(map[string]any, 4)
	for _, field := range []string{"limit", "offset", "count", "total"} {
		value, ok := object[field].(float64)
		if !ok || value != float64(int(value)) {
			return nil, contract.Errorf(contract.ErrProviderRequest, "Mediastack response is missing pagination.%s.", field)
		}
		pagination[field] = int(value)
	}

	return pagination, nil
}

func mediastackNullableString(value any) any {
	text, ok := value.(string)
	if !ok {
		return nil
	}
	text = strings.TrimSpace(text)
	if text == "" {
		return nil
	}

	return text
}

func mediastackArticle(record map[string]any) map[string]any {
	return map[string]any{
		"author":      mediastackNullableString(record["author"]),
		"title":       mediastackNullableString(record["title"]),
		"description": mediastackNullableString(record["description"]),
		"url":         mediastackNullableString(record["url"]),
		"source":      mediastackNullableString(record["source"]),
		"image":       mediastackNullableString(record["image"]),
		"category":    mediastackNullableString(record["category"]),
		"language":    mediastackNullableString(record["language"]),
		"country":     mediastackNullableString(record["country"]),
		"publishedAt": mediastackNullableString(record["published_at"]),
	}
}
