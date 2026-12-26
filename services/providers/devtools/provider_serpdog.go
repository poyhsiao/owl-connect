package devtools

import (
	"context"
	"net/http"
	"net/url"
	"strings"

	"app/services/contract"
	"app/services/providers"
)

const serpdogAPIBaseURL = "https://api.serpdog.io"

type serpdogExecutor struct {
	client  *http.Client
	baseURL string
}

func NewSerpdogExecutor() *serpdogExecutor {
	return &serpdogExecutor{client: http.DefaultClient, baseURL: serpdogAPIBaseURL}
}

func (e *serpdogExecutor) Execute(ctx context.Context, req contract.ExecuteRequest) (any, error) {
	action := strings.TrimPrefix(req.ActionID, "serpdog.")
	secret, err := providers.ProviderAPIKey(req.Credentials, "Serpdog", true)
	if err != nil {
		return nil, err
	}
	input := req.Input
	if input == nil {
		input = map[string]any{}
	}
	endpoint := ""
	var query url.Values
	switch action {
	case "get_account_info":
		endpoint = "account_info"
		query = url.Values{}
	case "google_search", "google_news_search", "google_videos_search", "google_autocomplete":
		switch action {
		case "google_search":
			endpoint = "search"
			if providers.ProviderOptionalString(input, "mode") == "lite" {
				endpoint = "lite_search"
			}
		case "google_news_search":
			endpoint = "news"
		case "google_videos_search":
			endpoint = "videos"
		case "google_autocomplete":
			endpoint = "autocomplete"
		}
		query, err = serpdogQuery(input)
		if err != nil {
			return nil, err
		}
	default:
		return nil, contract.Errorf(contract.ErrActionNotFound, "Action %s is not supported.", req.ActionID)
	}
	query.Set("api_key", secret)
	raw, status, err := providers.DoProviderCall(ctx, e.client, providers.ProviderCall{
		Method:  http.MethodGet,
		URL:     strings.TrimRight(e.baseURL, "/") + "/" + endpoint + "?" + query.Encode(),
		Headers: map[string]string{"accept": "application/json"},
	})
	if err != nil {
		return nil, providers.ProviderRedactError(err, secret)
	}
	payload, parseErr := providers.ProviderJSONValue(raw)
	record, ok := payload.(map[string]any)
	if status < 200 || status >= 300 {
		message := providers.ProviderJSONErrorMessage(raw, "error", "message", "detail")
		if message == "" {
			message = "Serpdog request failed."
		}
		return nil, providers.ProviderRedactError(serpdogStatusError(status, message), secret)
	}
	if parseErr != nil || !ok {
		return nil, providers.ProviderRedactError(providers.ProviderStatusError(http.StatusBadGateway, "Serpdog returned an invalid JSON response."), secret)
	}
	switch action {
	case "get_account_info":
		for _, key := range []string{"user_name", "api_key", "email", "plan"} {
			if providers.ProviderStringOrEmpty(record[key]) == "" {
				return nil, providers.ProviderRedactError(providers.ProviderStatusError(http.StatusBadGateway, "Serpdog response missing "+key+"."), secret)
			}
		}
		for _, key := range []string{"quota", "requests", "requests_left"} {
			if _, ok := providers.ProviderInteger(record[key]); !ok {
				return nil, providers.ProviderRedactError(providers.ProviderStatusError(http.StatusBadGateway, "Serpdog response missing "+key+"."), secret)
			}
		}
		return record, nil
	case "google_search":
		out := map[string]any{
			"meta":            serpapiObject(record["meta"]),
			"organic_results": serpapiArray(record["organic_results"]),
		}
		for _, key := range []string{"knowledge_graph", "pagination", "serpdog_pagination"} {
			out[key] = providers.ProviderNullableObject(record[key])
		}
		for _, key := range []string{"inline_videos", "local_results", "recipes_results", "peopleAlsoAskedFor", "relatedSearches"} {
			out[key] = providers.ProviderNullableArray(record[key])
		}
		return out, nil
	case "google_news_search":
		return map[string]any{
			"meta":               serpapiObject(record["meta"]),
			"news_results":       serpapiArray(record["news_results"]),
			"subArticles":        providers.ProviderNullableArray(record["subArticles"]),
			"pagination":         providers.ProviderNullableObject(record["pagination"]),
			"serpdog_pagination": providers.ProviderNullableObject(record["serpdog_pagination"]),
		}, nil
	case "google_videos_search":
		return map[string]any{
			"meta":               serpapiObject(record["meta"]),
			"video_results":      serpapiArray(record["video_results"]),
			"pagination":         providers.ProviderNullableObject(record["pagination"]),
			"serpdog_pagination": providers.ProviderNullableObject(record["serpdog_pagination"]),
		}, nil
	default:
		verbatim, ok := providers.ProviderInteger(record["verbatim_relevance"])
		if !ok {
			return nil, providers.ProviderRedactError(providers.ProviderStatusError(http.StatusBadGateway, "Serpdog response missing verbatim_relevance."), secret)
		}
		return map[string]any{
			"meta":               serpapiObject(record["meta"]),
			"suggestions":        serpapiArray(record["suggestions"]),
			"verbatim_relevance": verbatim,
		}, nil
	}
}

func serpdogQuery(input map[string]any) (url.Values, error) {
	query := url.Values{}
	q := strings.TrimSpace(providers.ProviderOptionalString(input, "q"))
	if q == "" {
		return nil, contract.Errorf(contract.ErrInvalidInput, "q is required.")
	}
	query.Set("q", q)
	keys := []string{"num", "gl", "hl", "page", "lr", "uule", "duration", "tbs", "safe", "domain"}
	if providers.ProviderOptionalString(input, "mode") != "lite" {
		keys = append(keys, "domain")
	}
	for _, key := range keys {
		if value, ok := input[key]; ok && value != nil {
			query.Set(key, providers.ProviderStringValue(value))
		}
	}
	if flag, ok := input["nfpr"].(bool); ok {
		if flag {
			query.Set("nfpr", "1")
		} else {
			query.Set("nfpr", "0")
		}
	}
	return query, nil
}

func serpdogStatusError(status int, message string) error {
	if status == http.StatusBadRequest || status == http.StatusNotFound {
		return contract.Errorf(contract.ErrInvalidInput, "%s", message)
	}
	if status == http.StatusTooManyRequests {
		return &contract.RuntimeError{Code: "rate_limited", Status: status, Message: message}
	}
	return providers.ProviderStatusError(status, message)
}
