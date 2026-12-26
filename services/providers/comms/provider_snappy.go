package comms

import (
	"context"
	"net/http"
	"net/url"
	"strconv"
	"strings"

	"app/services/contract"
	"app/services/providers"
)

const snappyAPIBaseURL = "https://api.snappy.com/public-api"

type snappyExecutor struct {
	client  *http.Client
	baseURL string
}

func NewSnappyExecutor() *snappyExecutor {
	return &snappyExecutor{client: http.DefaultClient, baseURL: snappyAPIBaseURL}
}

var snappyEndpoints = map[string]string{
	"list_accounts":            "/v3/accounts",
	"list_collections":         "/v3/collections",
	"get_collection":           "/v3/collections/{collectionId}",
	"list_collection_products": "/v3/collections/{collectionId}/products",
	"list_products":            "/v3/products",
	"get_product":              "/v3/products/{productId}",
	"list_product_variants":    "/v3/products/{productId}/variants",
	"get_variant":              "/v3/variants/{variantId}",
	"get_variant_availability": "/v3/variants/{variantId}/availability",
	"list_product_tags":        "/v3/product-tags",
}

func (e *snappyExecutor) Execute(ctx context.Context, req contract.ExecuteRequest) (any, error) {
	_, secret, err := providers.ResolveAPIKeySecret(req.Credentials, "Snappy", providers.APIKeyHeader("X-Api-Key", ""))
	if err != nil {
		return nil, err
	}
	action := strings.TrimPrefix(req.ActionID, "snappy.")
	template, ok := snappyEndpoints[action]
	if !ok {
		return nil, contract.Errorf(contract.ErrActionNotFound, "Action %s is not supported.", req.ActionID)
	}
	input := req.Input
	if input == nil {
		input = map[string]any{}
	}
	path := template
	for key := range map[string]bool{"productId": true, "collectionId": true, "variantId": true} {
		if placeholder := "{" + key + "}"; strings.Contains(path, placeholder) {
			value, err := providers.ProviderInputString(input, key)
			if err != nil {
				return nil, err
			}
			path = strings.ReplaceAll(path, placeholder, providers.JSEncode(value))
		}
	}
	query := url.Values{}
	headers := map[string]string{"X-Api-Key": secret}
	for key, value := range input {
		if value == nil {
			continue
		}
		switch key {
		case "productId", "collectionId", "variantId":
			continue
		case "accountId":
			headers["Snappy-Account-Id"] = providers.ProviderStringValue(value)
		default:
			if items, ok := value.([]any); ok {
				parts := make([]string, 0, len(items))
				for _, item := range items {
					parts = append(parts, providers.ProviderStringValue(item))
				}
				query.Set(key, strings.Join(parts, ","))
			} else if text := providers.ProviderStringValue(value); text != "" {
				query.Set(key, text)
			} else if flag, ok := value.(bool); ok {
				query.Set(key, strconv.FormatBool(flag))
			}
		}
	}

	payload, err := providers.DoJSONAPIRequest(ctx, e.client, providers.APIKeyAuth{}, secret, "Snappy", providers.JSONAPIRequest{
		Method:             http.MethodGet,
		BaseURL:            e.baseURL,
		Path:               path,
		Query:              query,
		Headers:            headers,
		ErrorMessageFields: []string{"message", "errorCode"},
	})
	if err != nil {
		return nil, err
	}
	record, ok := payload.(map[string]any)
	if !ok {
		return nil, contract.Errorf(contract.ErrProviderRequest, "Snappy returned a non-object JSON response")
	}
	return record, nil
}
