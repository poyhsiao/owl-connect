package marketing

import (
	"context"
	"net/http"
	"net/url"
	"strings"

	"app/services/contract"
	"app/services/providers"
)

const productFruitsAPIBaseURL = "https://api.productfruits.com"

type productFruitsExecutor struct {
	client  *http.Client
	baseURL string
}

func NewProductFruitsExecutor() *productFruitsExecutor {
	return &productFruitsExecutor{client: http.DefaultClient, baseURL: productFruitsAPIBaseURL}
}

var productFruitsActionNames = map[string]bool{
	"product_fruits.list_knowledge_base_categories":     true,
	"product_fruits.get_knowledge_base_category":        true,
	"product_fruits.list_knowledge_base_articles":       true,
	"product_fruits.get_knowledge_base_article_content": true,
}

func (e *productFruitsExecutor) Execute(ctx context.Context, req contract.ExecuteRequest) (any, error) {
	if !productFruitsActionNames[req.ActionID] {
		return nil, contract.Errorf(contract.ErrActionNotFound, "Action %s is not supported.", req.ActionID)
	}
	auth, secret, err := providers.ResolveAPIKeySecret(req.Credentials, "Product Fruits", providers.APIKeyHeader("Authorization", "Bearer "))
	if err != nil {
		return nil, err
	}

	path := ""
	query := url.Values{}
	switch req.ActionID {
	case "product_fruits.list_knowledge_base_categories":
		path = "/v1/knowledgebase/categories"
	case "product_fruits.get_knowledge_base_category":
		id, err := providers.ProviderInputString(req.Input, "correlationId")
		if err != nil {
			return nil, err
		}
		path = "/v1/knowledgebase/categories/" + providers.JSEncode(id)
	case "product_fruits.list_knowledge_base_articles":
		path = "/v1/knowledgebase/articles"
		if category, exists := req.Input["correlationCategoryId"]; exists && category != nil {
			if category == "null" {
				query.Set("correlationCategoryId", "null")
			} else if text, ok := category.(string); ok && text != "" {
				query.Set("correlationCategoryId", text)
			}
		}
	case "product_fruits.get_knowledge_base_article_content":
		id, err := providers.ProviderInputString(req.Input, "correlationId")
		if err != nil {
			return nil, err
		}
		lang, err := providers.ProviderInputString(req.Input, "lang")
		if err != nil {
			return nil, err
		}
		path = "/v1/knowledge-base/articles/" + providers.JSEncode(id) + "/content/" + providers.JSEncode(lang)
		if format := providers.ProviderOptionalString(req.Input, "format"); format != "" {
			query.Set("format", format)
		}
	}

	target := strings.TrimRight(e.baseURL, "/") + path
	if len(query) > 0 {
		target += "?" + query.Encode()
	}
	raw, status, err := providers.DoProviderCall(ctx, e.client, providers.ProviderCall{
		Method:  http.MethodGet,
		URL:     target,
		Headers: map[string]string{"accept": "application/json", "Authorization": auth.HeaderValue},
	})
	if err != nil {
		return nil, providers.ProviderRedactError(err, secret)
	}
	payload, parseErr := providers.ProviderJSONValue(raw)
	if status < 200 || status >= 300 {
		message := providers.ProviderExtractErrorMessage(raw)
		if status == http.StatusBadRequest || status == http.StatusNotFound {
			return nil, contract.Errorf(contract.ErrInvalidInput, "%s", providers.ProviderRedactKey(message, secret))
		}
		return nil, providers.ProviderRedactError(providers.ProviderStatusError(status, message), secret)
	}
	if parseErr != nil {
		return nil, providers.ProviderRedactError(parseErr, secret)
	}
	if _, ok := payload.(map[string]any); !ok {
		return nil, contract.Errorf(contract.ErrProviderRequest, "Product Fruits response must be a JSON object.")
	}
	return payload, nil
}
