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

const perigonBaseURL = "https://api.perigon.io"

type perigonExecutor struct {
	client  *http.Client
	baseURL string
}

func NewPerigonExecutor() *perigonExecutor {
	return &perigonExecutor{client: http.DefaultClient, baseURL: perigonBaseURL}
}

var (
	perigonArticleQueryKeys = []string{
		"q", "title", "desc", "content", "summary", "from", "to", "addDateFrom", "addDateTo",
		"category", "topic", "source", "sourceGroup", "language", "country", "label", "medium",
		"personName", "personWikidataId", "companyName", "companyDomain", "companyId", "companySymbol",
		"journalistId", "author", "clusterId", "showReprints", "sortBy", "page", "size", "showNumResults",
	}
	perigonStoryQueryKeys = append(append([]string{}, perigonArticleQueryKeys...),
		"name", "initializedFrom", "initializedTo", "updatedFrom", "updatedTo", "minUniqueSources", "minSourceDiversity")
	perigonSourceQueryKeys = []string{
		"q", "name", "sourceGroup", "domain", "paywall", "minMonthlyPosts", "maxMonthlyPosts",
		"minMonthlyVisits", "maxMonthlyVisits", "showSubdomains", "sourceLat", "sourceLon",
		"sourceMaxDistance", "sortBy", "page", "size", "showNumResults",
	}
	perigonTopicQueryKeys      = []string{"name", "category", "subcategory", "page", "size"}
	perigonJournalistQueryKeys = []string{
		"q", "name", "twitter", "minMonthlyPosts", "maxMonthlyPosts", "updatedAtFrom", "updatedAtTo",
		"page", "size", "showNumResults",
	}
	perigonPeopleQueryKeys  = []string{"q", "name", "wikidataId", "page", "size", "showNumResults"}
	perigonCompanyQueryKeys = []string{
		"q", "name", "domain", "symbol", "id", "industry", "sector", "country", "exchange",
		"page", "size", "showNumResults",
	}
	perigonWikipediaQueryKeys = []string{
		"q", "title", "summary", "text", "reference", "scrapedAtFrom", "scrapedAtTo",
		"wikiRevisionFrom", "wikiRevisionTo", "pageviewsFrom", "pageviewsTo", "withPageviews",
		"id", "sectionId", "category", "wikiCode", "wikidataId", "wikidataInstanceOfId",
		"wikidataInstanceOfLabel", "wikiNamespace", "wikiPageId", "wikiRevisionId",
		"sortBy", "page", "size", "showNumResults",
	}
	perigonSummarizeBodyKeys = []string{
		"prompt", "maxArticleCount", "returnedArticleCount", "maxTokens", "temperature", "topP",
		"model", "method", "summarizeFields",
	}
	perigonVectorNewsBodyKeys      = []string{"prompt", "page", "size", "pubDateFrom", "pubDateTo", "showReprints", "filter"}
	perigonVectorWikipediaBodyKeys = []string{
		"prompt", "page", "size", "pageviewsFrom", "pageviewsTo", "wikiRevisionFrom", "wikiRevisionTo", "filter",
	}
)

type perigonRoute struct {
	method    string
	path      string
	pathKey   string
	queryKeys []string
	bodyKeys  []string
	shape     string
	required  []string
}

var perigonRoutes = map[string]perigonRoute{
	"perigon.search_articles":         {path: "/v1/articles/all", queryKeys: perigonArticleQueryKeys, shape: "list:articles"},
	"perigon.search_stories":          {path: "/v1/stories/all", queryKeys: perigonStoryQueryKeys, shape: "list:stories"},
	"perigon.search_sources":          {path: "/v1/sources/all", queryKeys: perigonSourceQueryKeys, shape: "results"},
	"perigon.search_topics":           {path: "/v1/topics/all", queryKeys: perigonTopicQueryKeys, shape: "topics"},
	"perigon.search_journalists":      {path: "/v1/journalists/all", queryKeys: perigonJournalistQueryKeys, shape: "results"},
	"perigon.get_journalist":          {path: "/v1/journalists/", pathKey: "id", required: []string{"id"}, shape: "journalist"},
	"perigon.search_people":           {path: "/v1/people/all", queryKeys: perigonPeopleQueryKeys, shape: "results"},
	"perigon.search_companies":        {path: "/v1/companies/all", queryKeys: perigonCompanyQueryKeys, shape: "results"},
	"perigon.search_wikipedia":        {path: "/v1/wikipedia/all", queryKeys: perigonWikipediaQueryKeys, shape: "results"},
	"perigon.summarize_news":          {method: http.MethodPost, path: "/v1/summarize", queryKeys: perigonArticleQueryKeys, bodyKeys: perigonSummarizeBodyKeys, shape: "summary"},
	"perigon.vector_search_news":      {method: http.MethodPost, path: "/v1/vector/news/all", bodyKeys: perigonVectorNewsBodyKeys, required: []string{"prompt"}, shape: "vector"},
	"perigon.vector_search_wikipedia": {method: http.MethodPost, path: "/v1/vector/wikipedia/all", bodyKeys: perigonVectorWikipediaBodyKeys, required: []string{"prompt"}, shape: "vector"},
}

func (e *perigonExecutor) Execute(ctx context.Context, req contract.ExecuteRequest) (any, error) {
	route, ok := perigonRoutes[req.ActionID]
	if !ok {
		return nil, contract.Errorf(contract.ErrActionNotFound, "Action %s is not supported.", req.ActionID)
	}
	auth, secret, err := providers.ResolveAPIKeySecret(req.Credentials, "Perigon", providers.APIKeyHeader("x-api-key", ""))
	if err != nil {
		return nil, err
	}
	input := req.Input
	if input == nil {
		input = map[string]any{}
	}
	for _, name := range route.required {
		if _, err := providers.ProviderInputString(input, name); err != nil {
			return nil, err
		}
	}
	path := route.path
	if route.pathKey != "" {
		id, _ := providers.ProviderInputString(input, route.pathKey)
		path += providers.JSEncode(id)
	}
	query := url.Values{}
	for _, key := range route.queryKeys {
		perigonAppendQuery(query, key, input[key])
	}
	target := e.baseURL + path
	if len(query) > 0 {
		target += "?" + query.Encode()
	}
	method := route.method
	if method == "" {
		method = http.MethodGet
	}
	var body any
	if len(route.bodyKeys) > 0 {
		fields := map[string]any{}
		for _, key := range route.bodyKeys {
			value := input[key]
			if text, ok := value.(string); ok {
				value = strings.TrimSpace(text)
			}
			if value != nil {
				fields[key] = value
			}
		}
		body = fields
	}
	raw, status, err := providers.DoProviderCall(ctx, e.client, providers.ProviderCall{
		Method:  method,
		URL:     target,
		Body:    body,
		Headers: map[string]string{"x-api-key": auth.HeaderValue},
	})
	if err != nil {
		return nil, providers.ProviderRedactAll(err, secret)
	}
	payload, _ := providers.ProviderJSONValue(raw)
	if status < 200 || status >= 300 {
		message := providers.ProviderRedactKey(perigonErrorMessage(payload, status), secret)
		if status == http.StatusBadRequest || status == http.StatusNotFound || status == http.StatusUnauthorized || status == http.StatusForbidden {
			return nil, contract.Errorf(contract.ErrInvalidInput, "%s", message)
		}
		return nil, providers.ProviderStatusError(status, message)
	}
	record, ok := payload.(map[string]any)
	if !ok {
		return nil, contract.Errorf(contract.ErrProviderRequest, "Perigon response must be an object.")
	}
	switch route.shape {
	case "journalist":
		return map[string]any{"journalist": record, "raw": record}, nil
	case "topics":
		return map[string]any{"total": providers.ProviderNullableNumber(record["total"]), "data": providers.ProviderNullableArray(record["data"]), "raw": record}, nil
	case "vector":
		return map[string]any{"status": providers.ProviderNullableNumber(record["status"]), "results": providers.ProviderNullableArray(record["results"]), "raw": record}, nil
	case "summary":
		return map[string]any{
			"status":     providers.ProviderNullableNumber(record["status"]),
			"numResults": providers.ProviderNullableNumber(record["numResults"]),
			"summary":    providers.ProviderNullableString(record["summary"]),
			"results":    providers.ProviderNullableArray(record["results"]),
			"raw":        record,
		}, nil
	case "results":
		return map[string]any{
			"status":     providers.ProviderNullableNumber(record["status"]),
			"numResults": providers.ProviderNullableNumber(record["numResults"]),
			"results":    providers.ProviderNullableArray(record["results"]),
			"raw":        record,
		}, nil
	default:
		key := strings.TrimPrefix(route.shape, "list:")
		return map[string]any{
			"status":     providers.ProviderNullableNumber(record["status"]),
			"numResults": providers.ProviderNullableNumber(record["numResults"]),
			key:          providers.ProviderNullableArray(record[key]),
			"raw":        record,
		}, nil
	}
}

func perigonAppendQuery(query url.Values, key string, value any) {
	switch typed := value.(type) {
	case nil:
		return
	case string:
		if trimmed := strings.TrimSpace(typed); trimmed != "" {
			query.Set(key, trimmed)
		}
	case bool:
		query.Set(key, strconv.FormatBool(typed))
	case int, int64, float64:
		query.Set(key, providers.ProviderStringValue(typed))
	case []any:
		for _, item := range typed {
			if text := strings.TrimSpace(providers.ProviderStringValue(item)); text != "" {
				query.Add(key, text)
			}
		}
	}
}

func perigonErrorMessage(payload any, status int) string {
	if message := providers.ProviderErrorMessage(payload); message != "" {
		return message
	}
	return "Perigon request failed with HTTP " + strconv.Itoa(status) + "."
}
