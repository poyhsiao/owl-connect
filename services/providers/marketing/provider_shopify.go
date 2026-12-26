package marketing

import (
	"context"
	"encoding/json"
	"net/http"
	"net/url"
	"strings"

	"app/services/contract"
	"app/services/providers"
)

const shopifyAPIBaseURL = "https://shop.myshopify.com/admin/api/2025-01"

type ShopifyRoute struct {
	Method        string
	Path          string
	PathKeys      []string
	PathMap       map[string]string
	Query         []string
	QueryMap      map[string]string
	FixedQuery    map[string]string
	Body          []string
	BodyMap       map[string]string
	FixedBody     map[string]any
	BodyObject    string
	ExtraRequired []string
	OutputKey     string
	QueryJSON     []string
	QueryCSV      []string
	BodyCSV       []string
}

var shopifyRequiredFields = map[string][]string{
	"shopify.add_collection_products":       []string{"id", "productIds"},
	"shopify.add_tags":                      []string{"id", "tags"},
	"shopify.adjust_inventory_quantities":   []string{"idempotencyKey", "name", "reason", "changes"},
	"shopify.cancel_bulk_operation":         []string{"id"},
	"shopify.cancel_order":                  []string{"orderId", "restock", "reason"},
	"shopify.close_order":                   []string{"input"},
	"shopify.complete_draft_order":          []string{"id"},
	"shopify.count_articles":                []string{"blog_id"},
	"shopify.count_blogs":                   nil,
	"shopify.count_pages":                   nil,
	"shopify.create_article":                []string{"article"},
	"shopify.create_blog":                   []string{"blog"},
	"shopify.create_collection":             nil,
	"shopify.create_customer":               []string{"input"},
	"shopify.create_customer_address":       []string{"customerId", "address"},
	"shopify.create_draft_order":            []string{"input"},
	"shopify.create_files":                  []string{"files"},
	"shopify.create_fulfillment":            []string{"fulfillment"},
	"shopify.create_metaobject":             []string{"metaobject"},
	"shopify.create_page":                   []string{"page"},
	"shopify.create_product":                []string{"product"},
	"shopify.create_product_variants":       []string{"productId", "variants"},
	"shopify.create_refund":                 []string{"input", "idempotencyKey"},
	"shopify.delete_article":                []string{"id"},
	"shopify.delete_blog":                   []string{"id"},
	"shopify.delete_collection":             []string{"input"},
	"shopify.delete_customer":               []string{"input"},
	"shopify.delete_customer_address":       []string{"customerId", "addressId"},
	"shopify.delete_draft_order":            []string{"input"},
	"shopify.delete_files":                  []string{"fileIds"},
	"shopify.delete_metafields":             []string{"metafields"},
	"shopify.delete_metaobject":             []string{"id"},
	"shopify.delete_page":                   []string{"id"},
	"shopify.delete_product":                []string{"input"},
	"shopify.delete_product_variants":       []string{"productId", "variantsIds"},
	"shopify.download_bulk_result":          []string{"url"},
	"shopify.duplicate_product":             []string{"productId", "newTitle"},
	"shopify.execute_graphql":               []string{"query"},
	"shopify.get_article":                   []string{"blog_id", "article_id"},
	"shopify.get_blog":                      []string{"blog_id"},
	"shopify.get_bulk_operation":            []string{"id"},
	"shopify.get_collection":                []string{"id"},
	"shopify.get_customer":                  []string{"id"},
	"shopify.get_draft_order":               []string{"id"},
	"shopify.get_file":                      []string{"id"},
	"shopify.get_fulfillment_order":         []string{"id"},
	"shopify.get_inventory_item":            []string{"id"},
	"shopify.get_inventory_quantities":      []string{"inventoryItemId", "locationId"},
	"shopify.get_job":                       []string{"id"},
	"shopify.get_location":                  []string{"id"},
	"shopify.get_metaobject":                []string{"id"},
	"shopify.get_order":                     []string{"id"},
	"shopify.get_order_cancel_result":       []string{"id"},
	"shopify.get_page":                      []string{"page_id"},
	"shopify.get_product":                   []string{"id"},
	"shopify.get_product_operation":         []string{"id"},
	"shopify.get_shop":                      nil,
	"shopify.list_article_authors":          nil,
	"shopify.list_article_tags":             nil,
	"shopify.list_articles":                 []string{"blog_id"},
	"shopify.list_blog_article_tags":        []string{"blog_id"},
	"shopify.list_blogs":                    nil,
	"shopify.list_bulk_operations":          nil,
	"shopify.list_collections":              nil,
	"shopify.list_customers":                nil,
	"shopify.list_draft_orders":             nil,
	"shopify.list_files":                    nil,
	"shopify.list_inventory_items":          nil,
	"shopify.list_locations":                nil,
	"shopify.list_metaobjects":              []string{"type"},
	"shopify.list_order_fulfillment_orders": []string{"orderId"},
	"shopify.list_orders":                   nil,
	"shopify.list_pages":                    nil,
	"shopify.list_product_variants":         nil,
	"shopify.list_products":                 nil,
	"shopify.list_publications":             nil,
	"shopify.mark_order_paid":               []string{"input"},
	"shopify.open_order":                    []string{"input"},
	"shopify.publish_resource":              []string{"id", "input"},
	"shopify.remove_collection_products":    []string{"id", "productIds"},
	"shopify.remove_tags":                   []string{"id", "tags"},
	"shopify.send_draft_order_invoice":      []string{"id"},
	"shopify.send_order_invoice":            []string{"id"},
	"shopify.set_default_customer_address":  []string{"customerId", "addressId"},
	"shopify.set_inventory_quantities":      []string{"idempotencyKey", "name", "reason", "quantities"},
	"shopify.set_metafields":                []string{"metafields"},
	"shopify.submit_bulk_query":             []string{"query"},
	"shopify.unpublish_resource":            []string{"id", "input"},
	"shopify.update_article":                []string{"id", "article"},
	"shopify.update_blog":                   []string{"id", "blog"},
	"shopify.update_collection":             nil,
	"shopify.update_customer":               []string{"input"},
	"shopify.update_customer_address":       []string{"customerId", "addressId", "address"},
	"shopify.update_draft_order":            []string{"id", "input"},
	"shopify.update_metaobject":             []string{"id", "metaobject"},
	"shopify.update_page":                   []string{"id", "page"},
	"shopify.update_product":                []string{"product"},
	"shopify.update_product_variants":       []string{"productId", "variants"},
}

var shopifyRoutes = map[string]ShopifyRoute{
	"shopify.add_collection_products": {
		Method: "POST",
		Path:   "/add-collection-products",
		Body:   []string{"id", "productIds"},
	},
	"shopify.add_tags": {
		Method: "POST",
		Path:   "/add-tags",
		Body:   []string{"id", "tags"},
	},
	"shopify.adjust_inventory_quantities": {
		Method: "POST",
		Path:   "/adjust-inventory-quantities",
		Body:   []string{"idempotencyKey", "name", "reason", "changes", "referenceDocumentUri"},
	},
	"shopify.cancel_bulk_operation": {
		Method: "POST",
		Path:   "/cancel-bulk-operation",
		Body:   []string{"id"},
	},
	"shopify.cancel_order": {
		Method: "POST",
		Path:   "/cancel-order",
		Body:   []string{"orderId", "restock", "reason", "refund", "refundMethod", "notifyCustomer", "staffNote"},
	},
	"shopify.close_order": {
		Method: "POST",
		Path:   "/close-order",
		Body:   []string{"input"},
	},
	"shopify.complete_draft_order": {
		Method: "POST",
		Path:   "/complete-draft-order",
		Body:   []string{"id", "paymentPending", "paymentGatewayId", "sourceName"},
	},
	"shopify.count_articles": {
		Method: "GET",
		Path:   "/blogs/articles/count.json",
	},
	"shopify.count_blogs": {
		Method: "GET",
		Path:   "/blogs/count.json",
	},
	"shopify.count_pages": {
		Method: "GET",
		Path:   "/pages/count.json",
	},
	"shopify.create_article": {
		Method: "POST",
		Path:   "/create-article",
		Body:   []string{"article", "blog"},
	},
	"shopify.create_blog": {
		Method: "POST",
		Path:   "/create-blog",
		Body:   []string{"blog"},
	},
	"shopify.create_collection": {
		Method: "POST",
		Path:   "/create-collection",
		Body:   []string{"collection", "input"},
	},
	"shopify.create_customer": {
		Method: "POST",
		Path:   "/create-customer",
		Body:   []string{"input"},
	},
	"shopify.create_customer_address": {
		Method: "POST",
		Path:   "/create-customer-address",
		Body:   []string{"customerId", "address", "setAsDefault"},
	},
	"shopify.create_draft_order": {
		Method: "POST",
		Path:   "/create-draft-order",
		Body:   []string{"input"},
	},
	"shopify.create_files": {
		Method: "POST",
		Path:   "/create-files",
		Body:   []string{"files"},
	},
	"shopify.create_fulfillment": {
		Method: "POST",
		Path:   "/create-fulfillment",
		Body:   []string{"fulfillment", "message"},
	},
	"shopify.create_metaobject": {
		Method: "POST",
		Path:   "/create-metaobject",
		Body:   []string{"metaobject"},
	},
	"shopify.create_page": {
		Method: "POST",
		Path:   "/create-page",
		Body:   []string{"page"},
	},
	"shopify.create_product": {
		Method: "POST",
		Path:   "/create-product",
		Body:   []string{"product", "media"},
	},
	"shopify.create_product_variants": {
		Method: "POST",
		Path:   "/create-product-variants",
		Body:   []string{"productId", "variants", "media", "strategy"},
	},
	"shopify.create_refund": {
		Method: "POST",
		Path:   "/create-refund",
		Body:   []string{"input", "idempotencyKey"},
	},
	"shopify.delete_article": {
		Method: "DELETE",
		Path:   "/delete-article",
		Body:   []string{"id"},
	},
	"shopify.delete_blog": {
		Method: "DELETE",
		Path:   "/delete-blog",
		Body:   []string{"id"},
	},
	"shopify.delete_collection": {
		Method: "DELETE",
		Path:   "/delete-collection",
		Body:   []string{"input"},
	},
	"shopify.delete_customer": {
		Method: "DELETE",
		Path:   "/delete-customer",
		Body:   []string{"input"},
	},
	"shopify.delete_customer_address": {
		Method: "DELETE",
		Path:   "/delete-customer-address",
		Body:   []string{"customerId", "addressId"},
	},
	"shopify.delete_draft_order": {
		Method: "DELETE",
		Path:   "/delete-draft-order",
		Body:   []string{"input"},
	},
	"shopify.delete_files": {
		Method: "DELETE",
		Path:   "/delete-files",
		Body:   []string{"fileIds"},
	},
	"shopify.delete_metafields": {
		Method: "DELETE",
		Path:   "/delete-metafields",
		Body:   []string{"metafields"},
	},
	"shopify.delete_metaobject": {
		Method: "DELETE",
		Path:   "/delete-metaobject",
		Body:   []string{"id"},
	},
	"shopify.delete_page": {
		Method: "DELETE",
		Path:   "/delete-page",
		Body:   []string{"id"},
	},
	"shopify.delete_product": {
		Method: "DELETE",
		Path:   "/delete-product",
		Body:   []string{"input", "synchronous"},
	},
	"shopify.delete_product_variants": {
		Method: "DELETE",
		Path:   "/delete-product-variants",
		Body:   []string{"productId", "variantsIds"},
	},
	"shopify.download_bulk_result": {
		Method: "GET",
		Path:   "/download-bulk-result",
		Query:  []string{"url"},
	},
	"shopify.duplicate_product": {
		Method: "POST",
		Path:   "/duplicate-product",
		Body:   []string{"productId", "newTitle", "newStatus", "includeImages", "includeTranslations", "synchronous"},
	},
	"shopify.execute_graphql": {
		Method: "POST",
		Path:   "/execute-graphql",
		Body:   []string{"query", "variables"},
	},
	"shopify.get_article": {
		Method: "GET",
		Path:   "/get-article",
		Query:  []string{"blog_id", "article_id"},
	},
	"shopify.get_blog": {
		Method: "GET",
		Path:   "/get-blog",
		Query:  []string{"blog_id"},
	},
	"shopify.get_bulk_operation": {
		Method: "GET",
		Path:   "/get-bulk-operation",
		Query:  []string{"id"},
	},
	"shopify.get_collection": {
		Method: "GET",
		Path:   "/get-collection",
		Query:  []string{"id"},
	},
	"shopify.get_customer": {
		Method: "GET",
		Path:   "/get-customer",
		Query:  []string{"id"},
	},
	"shopify.get_draft_order": {
		Method: "GET",
		Path:   "/get-draft-order",
		Query:  []string{"id"},
	},
	"shopify.get_file": {
		Method: "GET",
		Path:   "/get-file",
		Query:  []string{"id"},
	},
	"shopify.get_fulfillment_order": {
		Method: "GET",
		Path:   "/get-fulfillment-order",
		Query:  []string{"id"},
	},
	"shopify.get_inventory_item": {
		Method: "GET",
		Path:   "/get-inventory-item",
		Query:  []string{"id"},
	},
	"shopify.get_inventory_quantities": {
		Method: "GET",
		Path:   "/get-inventory-quantities",
		Query:  []string{"inventoryItemId", "locationId"},
	},
	"shopify.get_job": {
		Method: "GET",
		Path:   "/get-job",
		Query:  []string{"id"},
	},
	"shopify.get_location": {
		Method: "GET",
		Path:   "/get-location",
		Query:  []string{"id"},
	},
	"shopify.get_metaobject": {
		Method: "GET",
		Path:   "/get-metaobject",
		Query:  []string{"id"},
	},
	"shopify.get_order": {
		Method: "GET",
		Path:   "/get-order",
		Query:  []string{"id"},
	},
	"shopify.get_order_cancel_result": {
		Method: "GET",
		Path:   "/get-order-cancel-result",
		Query:  []string{"id"},
	},
	"shopify.get_page": {
		Method: "GET",
		Path:   "/get-page",
		Query:  []string{"page_id"},
	},
	"shopify.get_product": {
		Method: "GET",
		Path:   "/get-product",
		Query:  []string{"id"},
	},
	"shopify.get_product_operation": {
		Method: "GET",
		Path:   "/get-product-operation",
		Query:  []string{"id"},
	},
	"shopify.get_shop": {
		Method: "GET",
		Path:   "/get-shop",
	},
	"shopify.list_article_authors": {
		Method: "GET",
		Path:   "/articles/authors.json",
	},
	"shopify.list_article_tags": {
		Method: "GET",
		Path:   "/articles/tags.json",
	},
	"shopify.list_articles": {
		Method: "GET",
		Path:   "/blogs/articles.json",
	},
	"shopify.list_blog_article_tags": {
		Method: "GET",
		Path:   "/blogs/articles/tags.json",
	},
	"shopify.list_blogs": {
		Method: "GET",
		Path:   "/blogs.json",
	},
	"shopify.list_bulk_operations": {
		Method: "GET",
		Path:   "/list-bulk-operations",
		Query:  []string{"query"},
	},
	"shopify.list_collections": {
		Method: "GET",
		Path:   "/list-collections",
		Query:  []string{"query"},
	},
	"shopify.list_customers": {
		Method: "GET",
		Path:   "/list-customers",
		Query:  []string{"query"},
	},
	"shopify.list_draft_orders": {
		Method: "GET",
		Path:   "/list-draft-orders",
		Query:  []string{"query"},
	},
	"shopify.list_files": {
		Method: "GET",
		Path:   "/list-files",
		Query:  []string{"query"},
	},
	"shopify.list_inventory_items": {
		Method: "GET",
		Path:   "/list-inventory-items",
		Query:  []string{"query"},
	},
	"shopify.list_locations": {
		Method: "GET",
		Path:   "/list-locations",
		Query:  []string{"query"},
	},
	"shopify.list_metaobjects": {
		Method: "GET",
		Path:   "/list-metaobjects",
		Query:  []string{"type", "query"},
	},
	"shopify.list_order_fulfillment_orders": {
		Method: "GET",
		Path:   "/list-order-fulfillment-orders",
		Query:  []string{"orderId"},
	},
	"shopify.list_orders": {
		Method: "GET",
		Path:   "/list-orders",
		Query:  []string{"query"},
	},
	"shopify.list_pages": {
		Method: "GET",
		Path:   "/pages.json",
	},
	"shopify.list_product_variants": {
		Method: "GET",
		Path:   "/list-product-variants",
		Query:  []string{"query"},
	},
	"shopify.list_products": {
		Method: "GET",
		Path:   "/list-products",
		Query:  []string{"query"},
	},
	"shopify.list_publications": {
		Method: "GET",
		Path:   "/list-publications",
	},
	"shopify.mark_order_paid": {
		Method: "POST",
		Path:   "/mark-order-paid",
		Body:   []string{"input"},
	},
	"shopify.open_order": {
		Method: "POST",
		Path:   "/open-order",
		Body:   []string{"input"},
	},
	"shopify.publish_resource": {
		Method: "POST",
		Path:   "/publish-resource",
		Body:   []string{"id", "input"},
	},
	"shopify.remove_collection_products": {
		Method: "POST",
		Path:   "/remove-collection-products",
		Body:   []string{"id", "productIds"},
	},
	"shopify.remove_tags": {
		Method: "POST",
		Path:   "/remove-tags",
		Body:   []string{"id", "tags"},
	},
	"shopify.send_draft_order_invoice": {
		Method: "POST",
		Path:   "/send-draft-order-invoice",
		Body:   []string{"id", "email"},
	},
	"shopify.send_order_invoice": {
		Method: "POST",
		Path:   "/send-order-invoice",
		Body:   []string{"id", "email"},
	},
	"shopify.set_default_customer_address": {
		Method: "PATCH",
		Path:   "/set-default-customer-address",
		Body:   []string{"customerId", "addressId"},
	},
	"shopify.set_inventory_quantities": {
		Method: "PATCH",
		Path:   "/set-inventory-quantities",
		Body:   []string{"idempotencyKey", "name", "reason", "quantities", "referenceDocumentUri"},
	},
	"shopify.set_metafields": {
		Method: "PATCH",
		Path:   "/set-metafields",
		Body:   []string{"metafields"},
	},
	"shopify.submit_bulk_query": {
		Method: "POST",
		Path:   "/submit-bulk-query",
		Body:   []string{"query", "groupObjects"},
	},
	"shopify.unpublish_resource": {
		Method: "POST",
		Path:   "/unpublish-resource",
		Body:   []string{"id", "input"},
	},
	"shopify.update_article": {
		Method: "PATCH",
		Path:   "/update-article",
		Body:   []string{"id", "article", "blog"},
	},
	"shopify.update_blog": {
		Method: "PATCH",
		Path:   "/update-blog",
		Body:   []string{"id", "blog"},
	},
	"shopify.update_collection": {
		Method: "PATCH",
		Path:   "/update-collection",
		Body:   []string{"collection", "input"},
	},
	"shopify.update_customer": {
		Method: "PATCH",
		Path:   "/update-customer",
		Body:   []string{"input"},
	},
	"shopify.update_customer_address": {
		Method: "PATCH",
		Path:   "/update-customer-address",
		Body:   []string{"customerId", "addressId", "address", "setAsDefault"},
	},
	"shopify.update_draft_order": {
		Method: "PATCH",
		Path:   "/update-draft-order",
		Body:   []string{"id", "input"},
	},
	"shopify.update_metaobject": {
		Method: "PATCH",
		Path:   "/update-metaobject",
		Body:   []string{"id", "metaobject"},
	},
	"shopify.update_page": {
		Method: "PATCH",
		Path:   "/update-page",
		Body:   []string{"id", "page"},
	},
	"shopify.update_product": {
		Method: "PATCH",
		Path:   "/update-product",
		Body:   []string{"product", "media"},
	},
	"shopify.update_product_variants": {
		Method: "PATCH",
		Path:   "/update-product-variants",
		Body:   []string{"productId", "variants", "media", "allowPartialUpdates"},
	},
}

type ShopifyExecutor struct {
	client  *http.Client
	baseURL string
}

func NewShopifyExecutor() *ShopifyExecutor {
	return &ShopifyExecutor{client: http.DefaultClient, baseURL: shopifyAPIBaseURL}
}

func (e *ShopifyExecutor) Execute(ctx context.Context, req contract.ExecuteRequest) (any, error) {
	route, ok := shopifyRoutes[req.ActionID]
	if !ok {
		return nil, contract.Errorf(contract.ErrActionNotFound, "Action %s is not supported.", req.ActionID)
	}
	credential, err := providers.ReadOAuth2Credential(req.Credentials, "Shopify")
	if err != nil {
		return nil, err
	}
	secrets := credential.Secrets()
	tokenEndpoint := ""
	if credential.TokenURL != "" {
		tokenEndpoint = credential.TokenURL
	}
	token, err := providers.OAuth2AccessToken(ctx, e.client, "Shopify", providers.OAuth2TokenExchange{
		URL: tokenEndpoint,
	}, credential)
	if err != nil {
		return nil, err
	}

	input := req.Input
	if input == nil {
		input = map[string]any{}
	}
	for _, field := range shopifyRequiredFields[req.ActionID] {
		if err := shopifyRequireField(input, field); err != nil {
			return nil, err
		}
	}
	for _, field := range route.ExtraRequired {
		if err := shopifyRequireField(input, field); err != nil {
			return nil, err
		}
	}

	path := route.Path

	for _, key := range route.PathKeys {
		value, err := shopifyPathValue(input, key)
		if err != nil {
			return nil, err
		}
		path = strings.ReplaceAll(path, "{"+key+"}", value)
	}
	for segment, key := range route.PathMap {
		value, err := shopifyPathValue(input, key)
		if err != nil {
			return nil, err
		}
		path = strings.ReplaceAll(path, "{"+segment+"}", value)
	}
	query := url.Values{}
	for key, value := range route.FixedQuery {
		query.Set(key, value)
	}
	for _, key := range route.Query {
		if value, ok := input[key]; ok && value != nil {
			query.Set(key, providers.ProviderStringValue(value))
		}
	}
	for key, field := range route.QueryMap {
		if value, ok := input[field]; ok && value != nil {
			query.Set(key, providers.ProviderStringValue(value))
		}
	}
	for _, key := range route.QueryJSON {
		if value, ok := input[key]; ok && value != nil {
			encoded, err := json.Marshal(value)
			if err != nil {
				return nil, contract.Errorf(contract.ErrInvalidInput, "%s must be JSON-serializable.", key)
			}
			query.Set(key, string(encoded))
		}
	}

	for _, key := range route.QueryCSV {
		if value, ok := input[key]; ok && value != nil {
			if items, ok := value.([]any); ok {
				parts := make([]string, 0, len(items))
				for _, item := range items {
					parts = append(parts, providers.ProviderStringValue(item))
				}
				query.Set(key, strings.Join(parts, ","))
			} else {
				query.Set(key, providers.ProviderStringValue(value))
			}
		}
	}
	target := strings.TrimRight(e.baseURL, "/") + path
	if len(query) > 0 {
		target += "?" + query.Encode()
	}
	method := route.Method
	if method == "" {
		method = http.MethodGet
	}
	headers := map[string]string{"accept": "application/json", "authorization": "Bearer " + token}

	body, err := shopifyBuildBody(input, route)
	if err != nil {
		return nil, providers.ProviderRedactAll(err, secrets...)
	}

	if body != nil {
		headers["content-type"] = "application/json"
	}
	raw, status, err := providers.DoProviderCall(ctx, e.client, providers.ProviderCall{
		Method: method, URL: target, Headers: headers, Body: body,
	})
	if err != nil {
		return nil, providers.ProviderRedactAll(err, secrets...)
	}
	payload, parseErr := providers.ProviderJSONValue(raw)
	if status < 200 || status >= 300 {
		return nil, providers.ProviderRedactAll(providers.ProviderUpstreamError(raw, status, "", "Shopify"), secrets...)
	}
	if parseErr != nil {
		if len(strings.TrimSpace(string(raw))) == 0 {
			return map[string]any{}, nil
		}
		return nil, providers.ProviderRedactAll(contract.Errorf(contract.ErrProviderRequest, "Shopify"+" returned invalid JSON."), secrets...)
	}
	if route.OutputKey != "" {
		record, ok := payload.(map[string]any)
		if !ok {
			return nil, providers.ProviderRedactAll(providers.ProviderStatusError(http.StatusBadGateway, "Shopify"+" returned invalid JSON."), secrets...)
		}
		payload = record[route.OutputKey]
	}

	return payload, nil
}

func shopifyBuildBody(input map[string]any, route ShopifyRoute) (any, error) {
	var payload map[string]any
	if route.BodyObject != "" {
		value, ok := input[route.BodyObject].(map[string]any)
		if !ok {
			return nil, contract.Errorf(contract.ErrInvalidInput, "%s must be an object.", route.BodyObject)
		}
		payload = map[string]any{}
		for k, v := range value {
			payload[k] = v
		}
	} else {
		payload = map[string]any{}
	}
	for key, value := range route.FixedBody {
		payload[key] = value
	}
	for _, key := range route.Body {
		if value, ok := input[key]; ok && value != nil {
			payload[key] = value
		}
	}
	for key, field := range route.BodyMap {
		if value, ok := input[field]; ok && value != nil {
			payload[key] = value
		}
	}
	for _, key := range route.BodyCSV {
		if value, ok := payload[key].([]any); ok {
			parts := make([]string, 0, len(value))
			for _, item := range value {
				parts = append(parts, providers.ProviderStringValue(item))
			}
			payload[key] = strings.Join(parts, ",")
		}
	}
	if len(payload) == 0 {
		return nil, nil
	}
	return payload, nil
}

func shopifyRequireField(input map[string]any, name string) error {
	value, ok := input[name]
	if !ok || value == nil {
		return contract.Errorf(contract.ErrInvalidInput, "%s is required.", name)
	}
	switch typed := value.(type) {
	case string:
		if strings.TrimSpace(typed) == "" {
			return contract.Errorf(contract.ErrInvalidInput, "%s is required.", name)
		}
	case []any:
		if len(typed) == 0 {
			return contract.Errorf(contract.ErrInvalidInput, "%s must not be empty.", name)
		}
	case map[string]any:
		if len(typed) == 0 {
			return contract.Errorf(contract.ErrInvalidInput, "%s must not be empty.", name)
		}
	}
	return nil
}

func shopifyPathValue(input map[string]any, name string) (string, error) {
	if err := shopifyRequireField(input, name); err != nil {
		return "", err
	}
	return strings.ReplaceAll(url.QueryEscape(providers.ProviderStringValue(input[name])), "+", "%20"), nil
}
