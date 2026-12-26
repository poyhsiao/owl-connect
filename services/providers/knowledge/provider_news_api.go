package knowledge

import (
	"context"
	"net/http"
	"net/url"
	"strconv"

	"app/services/contract"
	"app/services/providers"
)

const newsAPIAPIBaseURL = "https://newsapi.org"

type newsAPIExecutor struct {
	client  *http.Client
	baseURL string
}

func NewNewsAPIExecutor() *newsAPIExecutor {
	return &newsAPIExecutor{client: http.DefaultClient, baseURL: newsAPIAPIBaseURL}
}

var newsAPIActionNames = map[string]bool{
	"news_api.get_everything":    true,
	"news_api.get_sources":       true,
	"news_api.get_top_headlines": true,
	"news_api.get_v1_articles":   true,
}

func (e *newsAPIExecutor) Execute(ctx context.Context, req contract.ExecuteRequest) (any, error) {
	if !newsAPIActionNames[req.ActionID] {
		return nil, contract.Errorf(contract.ErrActionNotFound, "Action %s is not supported.", req.ActionID)
	}
	auth, secret, err := providers.ResolveAPIKeySecret(req.Credentials, "News API", providers.APIKeyHeader("x-api-key", ""))
	if err != nil {
		return nil, err
	}

	query := url.Values{}
	var path string
	switch req.ActionID {
	case "news_api.get_everything":
		path = "/v2/everything"
		newsAPIStrings(query, req.Input, "q", "from", "to", "sortBy", "sources", "domains", "excludeDomains", "language", "qInTitle")
		if err := newsAPIInts(query, req.Input, "pageSize", "page"); err != nil {
			return nil, err
		}
	case "news_api.get_top_headlines":
		sources := providers.ProviderOptionalString(req.Input, "sources")
		country := providers.ProviderOptionalString(req.Input, "country")
		category := providers.ProviderOptionalString(req.Input, "category")
		if sources != "" && (country != "" || category != "") {
			return nil, contract.Errorf(contract.ErrInvalidInput, "sources cannot be combined with country or category.")
		}
		path = "/v2/top-headlines"
		newsAPIStrings(query, req.Input, "q", "country", "category", "sources")
		if err := newsAPIInts(query, req.Input, "pageSize", "page"); err != nil {
			return nil, err
		}
	case "news_api.get_sources":
		path = "/v2/top-headlines/sources"
		newsAPIStrings(query, req.Input, "category", "language", "country")
	case "news_api.get_v1_articles":
		sortBy := providers.ProviderOptionalString(req.Input, "sortBy")
		if sortBy != "" && sortBy != "top" {
			return nil, contract.Errorf(contract.ErrInvalidInput, "legacy sortBy latest/popular is not supported; use get_top_headlines or get_everything instead.")
		}
		path = "/v2/top-headlines"
		newsAPIStrings(query, req.Input, "source")
	}

	target := e.baseURL + path
	if len(query) > 0 {
		target += "?" + query.Encode()
	}
	call := providers.ProviderCall{
		Method:  http.MethodGet,
		URL:     target,
		Headers: map[string]string{auth.HeaderName: auth.HeaderValue, "accept": "application/json"},
	}

	return providers.ProviderRequestJSON(ctx, e.client, call, secret)
}

func newsAPIStrings(query url.Values, input map[string]any, keys ...string) {
	for _, key := range keys {
		if value := providers.ProviderOptionalString(input, key); value != "" {
			query.Set(key, value)
		}
	}
}

func newsAPIInts(query url.Values, input map[string]any, keys ...string) error {
	for _, key := range keys {
		value, ok, err := providers.ProviderOptionalInt(input, key)
		if err != nil {
			return err
		}
		if ok {
			query.Set(key, strconv.Itoa(value))
		}
	}

	return nil
}
