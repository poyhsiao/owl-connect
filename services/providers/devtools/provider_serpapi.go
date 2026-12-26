package devtools

import (
	"context"
	"net/http"
	"net/url"
	"strings"

	"app/services/contract"
	"app/services/providers"
)

const serpapiAPIBaseURL = "https://serpapi.com"

type serpapiExecutor struct {
	client  *http.Client
	baseURL string
}

func NewSerpapiExecutor() *serpapiExecutor {
	return &serpapiExecutor{client: http.DefaultClient, baseURL: serpapiAPIBaseURL}
}

func (e *serpapiExecutor) Execute(ctx context.Context, req contract.ExecuteRequest) (any, error) {
	action := strings.TrimPrefix(req.ActionID, "serpapi.")
	switch action {
	case "google_search", "google_news_search", "google_maps_search":
	default:
		return nil, contract.Errorf(contract.ErrActionNotFound, "Action %s is not supported.", req.ActionID)
	}
	secret, err := providers.ProviderAPIKey(req.Credentials, "SerpApi", true)
	if err != nil {
		return nil, err
	}
	input := req.Input
	if input == nil {
		input = map[string]any{}
	}
	query, err := providers.ProviderInputString(input, "q")
	if err != nil {
		return nil, err
	}
	params := url.Values{}
	params.Set("api_key", secret)
	params.Set("q", query)
	var resultKeys []string
	switch action {
	case "google_search":
		params.Set("engine", "google")
		for _, key := range []string{"location", "hl", "gl", "start", "num", "safe"} {
			if value, ok := input[key]; ok && value != nil {
				params.Set(key, providers.ProviderStringValue(value))
			}
		}
		resultKeys = []string{"organic_results", "knowledge_graph", "related_questions", "related_searches", "top_stories"}
	case "google_news_search":
		params.Set("engine", "google_news")
		for _, key := range []string{"hl", "gl", "start", "so"} {
			if value, ok := input[key]; ok && value != nil {
				params.Set(key, providers.ProviderStringValue(value))
			}
		}
		resultKeys = []string{"news_results", "stories", "pagination"}
	case "google_maps_search":
		params.Set("engine", "google_maps")
		for _, key := range []string{"ll", "hl", "gl", "start"} {
			if value, ok := input[key]; ok && value != nil {
				params.Set(key, providers.ProviderStringValue(value))
			}
		}
		resultKeys = []string{"local_results", "place_results", "pagination"}
	default:
		return nil, contract.Errorf(contract.ErrActionNotFound, "Action %s is not supported.", req.ActionID)
	}
	raw, status, err := providers.DoProviderCall(ctx, e.client, providers.ProviderCall{
		Method:  http.MethodGet,
		URL:     strings.TrimRight(e.baseURL, "/") + "/search.json?" + params.Encode(),
		Headers: map[string]string{"accept": "application/json"},
	})
	if err != nil {
		return nil, providers.ProviderRedactError(err, secret)
	}
	payload, parseErr := providers.ProviderJSONValue(raw)
	record, ok := payload.(map[string]any)
	meta, _ := record["search_metadata"].(map[string]any)
	message := providers.ProviderStringOrEmpty(record["error"])
	if message == "" {
		message = providers.ProviderStringOrEmpty(record["message"])
	}
	if status < 200 || status >= 300 || parseErr != nil || !ok || meta["status"] == "Error" || message != "" {
		if message == "" {
			message = "SerpApi request failed."
		}
		return nil, providers.ProviderRedactError(serpapiStatusError(status, message), secret)
	}
	out := map[string]any{
		"search_metadata":    serpapiObject(meta),
		"search_parameters":  serpapiObject(record["search_parameters"]),
		"search_information": serpapiObject(record["search_information"]),
	}
	for _, key := range resultKeys {
		if strings.HasSuffix(key, "_results") || key == "stories" || key == "related_questions" || key == "related_searches" || key == "top_stories" {
			out[key] = serpapiArray(record[key])
		} else {
			out[key] = providers.ProviderNullableObject(record[key])
		}
	}
	return out, nil
}

func serpapiObject(value any) map[string]any {
	record, ok := value.(map[string]any)
	if !ok {
		return map[string]any{}
	}
	return record
}

func serpapiArray(value any) []any {
	items, ok := value.([]any)
	if !ok {
		return []any{}
	}
	return items
}

func serpapiStatusError(status int, message string) error {
	if status == http.StatusBadRequest || status == http.StatusForbidden || status == http.StatusUnauthorized {
		return contract.Errorf(contract.ErrInvalidInput, "%s", message)
	}
	if status == http.StatusTooManyRequests {
		return &contract.RuntimeError{Code: "rate_limited", Status: status, Message: message}
	}
	return providers.ProviderStatusError(status, message)
}
