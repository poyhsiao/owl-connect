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

const shopifyStorefrontAPIVersion = "2026-04"

const shopifyStorefrontCurrentShopQuery = `query ShopifyStorefrontCurrentShop {
  shop {
    id
    name
    description
    moneyFormat
    primaryDomain { url }
  }
}`

const shopifyStorefrontListProductsQuery = `query ShopifyStorefrontListProducts($first: Int, $after: String, $query: String) {
  products(first: $first, after: $after, query: $query) {
    edges {
      cursor
      node {
        id
        title
        handle
        description
        vendor
        productType
        onlineStoreUrl
        featuredImage { url altText }
        priceRange {
          minVariantPrice { amount currencyCode }
          maxVariantPrice { amount currencyCode }
        }
      }
    }
    pageInfo { hasNextPage hasPreviousPage startCursor endCursor }
  }
}`

const shopifyStorefrontProductDetailFragment = `fragment ShopifyStorefrontProductDetail on Product {
  id
  title
  handle
  description
  descriptionHtml
  vendor
  productType
  onlineStoreUrl
  featuredImage { url altText }
  priceRange {
    minVariantPrice { amount currencyCode }
    maxVariantPrice { amount currencyCode }
  }
}`

const shopifyStorefrontListCollectionsQuery = `query ShopifyStorefrontListCollections($first: Int, $after: String, $query: String) {
  collections(first: $first, after: $after, query: $query) {
    edges {
      cursor
      node {
        id
        title
        handle
        description
        onlineStoreUrl
        image { url altText }
      }
    }
    pageInfo { hasNextPage hasPreviousPage startCursor endCursor }
  }
}`

const shopifyStorefrontCollectionDetailFragment = `fragment ShopifyStorefrontCollectionDetail on Collection {
  id
  title
  handle
  description
  descriptionHtml
  onlineStoreUrl
  image { url altText }
}`

const shopifyStorefrontCartFieldsFragment = `fragment ShopifyStorefrontCartFields on Cart {
  id
  checkoutUrl
  createdAt
  updatedAt
  totalQuantity
  cost {
    subtotalAmount { amount currencyCode }
    totalAmount { amount currencyCode }
  }
  lines(first: 100) {
    edges {
      cursor
      node {
        id
        quantity
        merchandise {
          ... on ProductVariant {
            id
            title
            sku
          }
        }
      }
    }
    pageInfo { hasNextPage hasPreviousPage startCursor endCursor }
  }
}`

type shopifyStorefrontExecutor struct {
	client          *http.Client
	baseURL         string
	overrideBaseURL bool
}

func NewShopifyStorefrontExecutor() *shopifyStorefrontExecutor {
	return &shopifyStorefrontExecutor{client: http.DefaultClient, baseURL: "https://example.myshopify.com"}
}

type shopifyStorefrontCredential struct {
	APIKey     string `json:"apiKey"`
	ShopDomain string `json:"shopDomain"`
}

func (e *shopifyStorefrontExecutor) Execute(ctx context.Context, req contract.ExecuteRequest) (any, error) {
	var credential shopifyStorefrontCredential
	if err := json.Unmarshal([]byte(req.Credentials), &credential); err != nil || strings.TrimSpace(credential.APIKey) == "" {
		return nil, contract.Errorf(contract.ErrCredentialInvalid, "The Shopify Storefront Connection credential needs an apiKey.")
	}
	shopDomain, err := shopifyStorefrontDomain(credential.ShopDomain)
	if err != nil {
		return nil, contract.Errorf(contract.ErrCredentialInvalid, "The Shopify Storefront Connection credential needs a valid shopDomain.")
	}
	input := req.Input
	if input == nil {
		input = map[string]any{}
	}
	var query string
	var variables map[string]any
	switch req.ActionID {
	case "shopify_storefront.get_shop":
		query = shopifyStorefrontCurrentShopQuery
	case "shopify_storefront.list_products":
		query = shopifyStorefrontListProductsQuery
		variables = shopifyStorefrontConnectionVariables(input)
	case "shopify_storefront.get_product":
		query, variables, err = shopifyStorefrontIDOrHandle(input,
			"query ShopifyStorefrontGetProductById($id: ID!) { product(id: $id) { ...ShopifyStorefrontProductDetail } }\n\n"+shopifyStorefrontProductDetailFragment,
			"query ShopifyStorefrontGetProductByHandle($handle: String!) { product(handle: $handle) { ...ShopifyStorefrontProductDetail } }\n\n"+shopifyStorefrontProductDetailFragment,
			"product")
		if err != nil {
			return nil, err
		}
	case "shopify_storefront.list_collections":
		query = shopifyStorefrontListCollectionsQuery
		variables = shopifyStorefrontConnectionVariables(input)
	case "shopify_storefront.get_collection":
		query, variables, err = shopifyStorefrontIDOrHandle(input,
			"query ShopifyStorefrontGetCollectionById($id: ID!) { collection(id: $id) { ...ShopifyStorefrontCollectionDetail } }\n\n"+shopifyStorefrontCollectionDetailFragment,
			"query ShopifyStorefrontGetCollectionByHandle($handle: String!) { collection(handle: $handle) { ...ShopifyStorefrontCollectionDetail } }\n\n"+shopifyStorefrontCollectionDetailFragment,
			"collection")
		if err != nil {
			return nil, err
		}
	case "shopify_storefront.create_cart":
		query = "mutation ShopifyStorefrontCreateCart($input: CartInput!) { cartCreate(input: $input) { cart { ...ShopifyStorefrontCartFields } userErrors { field message } } }\n\n" + shopifyStorefrontCartFieldsFragment
		variables = map[string]any{"input": providers.ProviderCompactMap(providers.ProviderPickMap(input, "lines", "buyerIdentity", "attributes"))}
	case "shopify_storefront.get_cart":
		cartID, err := providers.ProviderInputString(input, "cartId")
		if err != nil {
			return nil, err
		}
		query = "query ShopifyStorefrontGetCart($cartId: ID!) { cart(id: $cartId) { ...ShopifyStorefrontCartFields } }\n\n" + shopifyStorefrontCartFieldsFragment
		variables = map[string]any{"cartId": cartID}
	case "shopify_storefront.add_cart_lines":
		cartID, err := providers.ProviderInputString(input, "cartId")
		if err != nil {
			return nil, err
		}
		lines, ok := input["lines"].([]any)
		if !ok || len(lines) == 0 {
			return nil, contract.Errorf(contract.ErrInvalidInput, "lines must be a non-empty array.")
		}
		query = "mutation ShopifyStorefrontAddCartLines($cartId: ID!, $lines: [CartLineInput!]!) { cartLinesAdd(cartId: $cartId, lines: $lines) { cart { ...ShopifyStorefrontCartFields } userErrors { field message } } }\n\n" + shopifyStorefrontCartFieldsFragment
		variables = map[string]any{"cartId": cartID, "lines": lines}
	default:
		return nil, contract.Errorf(contract.ErrActionNotFound, "Action %s is not supported.", req.ActionID)
	}
	body := map[string]any{"query": query}
	if len(variables) > 0 {
		body["variables"] = variables
	}
	target := "https://" + shopDomain + "/api/" + shopifyStorefrontAPIVersion + "/graphql.json"
	if e.overrideBaseURL {
		target = strings.TrimRight(e.baseURL, "/") + "/graphql.json"
	}
	secret := strings.TrimSpace(credential.APIKey)
	raw, status, err := providers.DoProviderCall(ctx, e.client, providers.ProviderCall{
		Method: http.MethodPost,
		URL:    target,
		Headers: map[string]string{
			"x-shopify-storefront-access-token": secret,
			"accept":                            "application/json",
			"content-type":                      "application/json",
		},
		Body: body,
	})
	if err != nil {
		return nil, providers.ProviderRedactError(err, secret)
	}
	payload, _ := providers.ProviderJSONValue(raw)
	if status < 200 || status >= 300 {
		return nil, providers.ProviderRedactError(shopifyStorefrontStatusError(status, payload), secret)
	}
	record, ok := payload.(map[string]any)
	if !ok {
		return nil, providers.ProviderRedactError(contract.Errorf(contract.ErrProviderRequest, "Shopify Storefront returned an invalid JSON payload."), secret)
	}
	if messages := shopifyPartnerGraphQLErrors(record["errors"]); len(messages) > 0 {
		return nil, providers.ProviderRedactError(contract.Errorf(contract.ErrProviderRequest, "Shopify Storefront GraphQL error: %s", strings.Join(messages, "; ")), secret)
	}
	data, ok := record["data"].(map[string]any)
	if !ok {
		return nil, providers.ProviderRedactError(contract.Errorf(contract.ErrProviderRequest, "Shopify Storefront returned an invalid data payload."), secret)
	}
	out, err := shopifyStorefrontResult(req.ActionID, data)
	if err != nil {
		return nil, providers.ProviderRedactError(err, secret)
	}
	return out, nil
}

func shopifyStorefrontDomain(value string) (string, error) {
	host := strings.TrimSpace(value)
	if host == "" {
		return "", contract.Errorf(contract.ErrInvalidInput, "shopDomain is required.")
	}
	if strings.Contains(host, "://") {
		parsed, err := url.Parse(host)
		if err != nil {
			return "", contract.Errorf(contract.ErrInvalidInput, "shopDomain is invalid.")
		}
		host = parsed.Hostname()
	} else {
		host = strings.Split(host, "/")[0]
	}
	host = strings.ToLower(host)
	const suffix = ".myshopify.com"
	if !strings.HasSuffix(host, suffix) || len(host) <= len(suffix) {
		return "", contract.Errorf(contract.ErrInvalidInput, "shopDomain must be a myshopify.com domain.")
	}
	label := strings.TrimSuffix(host, suffix)
	for _, segment := range strings.Split(label, ".") {
		if segment == "" || segment[0] == '-' || segment[len(segment)-1] == '-' || len(segment) > 63 {
			return "", contract.Errorf(contract.ErrInvalidInput, "shopDomain must be a myshopify.com domain.")
		}
		for _, c := range segment {
			if !((c >= 'a' && c <= 'z') || (c >= '0' && c <= '9') || c == '-') {
				return "", contract.Errorf(contract.ErrInvalidInput, "shopDomain must be a myshopify.com domain.")
			}
		}
	}
	return host, nil
}

func shopifyStorefrontConnectionVariables(input map[string]any) map[string]any {
	out := map[string]any{}
	for key, want := range map[string]string{"first": "first", "after": "after", "query": "query"} {
		if value, present := input[key]; present && value != nil {
			out[want] = value
		}
	}
	return out
}

func shopifyStorefrontIDOrHandle(input map[string]any, byID, byHandle, resource string) (string, map[string]any, error) {
	if id, ok := input["id"].(string); ok && id != "" {
		return byID, map[string]any{"id": id}, nil
	}
	if handle, ok := input["handle"].(string); ok && handle != "" {
		return byHandle, map[string]any{"handle": handle}, nil
	}
	return "", nil, contract.Errorf(contract.ErrInvalidInput, "%s id or handle is required.", resource)
}

func shopifyStorefrontStatusError(status int, payload any) error {
	message := providers.ProviderErrorMessage(payload)
	if status == http.StatusTooManyRequests {
		return &contract.RuntimeError{Code: "rate_limited", Status: http.StatusTooManyRequests, Message: message}
	}
	return providers.ProviderStatusError(status, message)
}

func shopifyStorefrontRequireString(value any, field string) (string, error) {
	text, ok := value.(string)
	if !ok || text == "" {
		return "", contract.Errorf(contract.ErrProviderRequest, "Shopify Storefront returned an invalid %s value.", field)
	}
	return text, nil
}

func shopifyStorefrontRequireInt(value any, field string) (int, error) {
	n, ok := providers.ProviderInteger(value)
	if !ok {
		return 0, contract.Errorf(contract.ErrProviderRequest, "Shopify Storefront returned an invalid %s value.", field)
	}
	return n, nil
}

func shopifyStorefrontOptionalImage(value any) (any, error) {
	image, ok := value.(map[string]any)
	if !ok {
		return nil, nil
	}
	text, err := shopifyStorefrontRequireString(image["url"], "image.url")
	if err != nil {
		return nil, err
	}
	return map[string]any{"url": text, "altText": image["altText"]}, nil
}

func shopifyStorefrontMoney(value any) (any, error) {
	money, ok := value.(map[string]any)
	if !ok {
		return nil, nil
	}
	amount, err := shopifyStorefrontRequireString(money["amount"], "amount")
	if err != nil {
		return nil, err
	}
	currency, err := shopifyStorefrontRequireString(money["currencyCode"], "currencyCode")
	if err != nil {
		return nil, err
	}
	return map[string]any{"amount": amount, "currencyCode": currency}, nil
}

func shopifyStorefrontPriceRange(value any) (any, error) {
	rangeObj, ok := value.(map[string]any)
	if !ok {
		return nil, contract.Errorf(contract.ErrProviderRequest, "Shopify Storefront returned an invalid priceRange.")
	}
	minPrice, err := shopifyStorefrontMoney(rangeObj["minVariantPrice"])
	if err != nil {
		return nil, err
	}
	maxPrice, err := shopifyStorefrontMoney(rangeObj["maxVariantPrice"])
	if err != nil {
		return nil, err
	}
	return map[string]any{"minVariantPrice": minPrice, "maxVariantPrice": maxPrice}, nil
}

func shopifyStorefrontProduct(raw map[string]any, detail bool) (any, error) {
	for _, key := range []string{"id", "title", "handle"} {
		if _, err := shopifyStorefrontRequireString(raw[key], key); err != nil {
			return nil, err
		}
	}
	image, err := shopifyStorefrontOptionalImage(raw["featuredImage"])
	if err != nil {
		return nil, err
	}
	priceRange, err := shopifyStorefrontPriceRange(raw["priceRange"])
	if err != nil {
		return nil, err
	}
	out := map[string]any{
		"id": raw["id"], "title": raw["title"], "handle": raw["handle"], "description": raw["description"],
		"vendor": raw["vendor"], "productType": raw["productType"], "onlineStoreUrl": raw["onlineStoreUrl"],
		"featuredImage": image, "priceRange": priceRange, "raw": raw,
	}
	if detail {
		out["descriptionHtml"] = raw["descriptionHtml"]
	}
	return out, nil
}

func shopifyStorefrontCollection(raw map[string]any, detail bool) (any, error) {
	for _, key := range []string{"id", "title", "handle"} {
		if _, err := shopifyStorefrontRequireString(raw[key], key); err != nil {
			return nil, err
		}
	}
	image, err := shopifyStorefrontOptionalImage(raw["image"])
	if err != nil {
		return nil, err
	}
	out := map[string]any{
		"id": raw["id"], "title": raw["title"], "handle": raw["handle"], "description": raw["description"],
		"onlineStoreUrl": raw["onlineStoreUrl"], "image": image, "raw": raw,
	}
	if detail {
		out["descriptionHtml"] = raw["descriptionHtml"]
	}
	return out, nil
}

func shopifyStorefrontConnection(value any, label string) ([]any, map[string]any, error) {
	connection, ok := value.(map[string]any)
	if !ok {
		return nil, nil, contract.Errorf(contract.ErrProviderRequest, "Shopify Storefront returned an invalid %s connection.", label)
	}
	edges, ok := connection["edges"].([]any)
	if !ok {
		return nil, nil, contract.Errorf(contract.ErrProviderRequest, "Shopify Storefront returned an invalid %s edges.", label)
	}
	pageInfo, ok := connection["pageInfo"].(map[string]any)
	if !ok {
		return nil, nil, contract.Errorf(contract.ErrProviderRequest, "Shopify Storefront returned an invalid %s pageInfo.", label)
	}
	for _, key := range []string{"hasNextPage", "hasPreviousPage"} {
		if _, ok := pageInfo[key].(bool); !ok {
			return nil, nil, contract.Errorf(contract.ErrProviderRequest, "Shopify Storefront returned an invalid %s pageInfo.", label)
		}
	}
	info := map[string]any{
		"hasNextPage": pageInfo["hasNextPage"], "hasPreviousPage": pageInfo["hasPreviousPage"],
		"startCursor": pageInfo["startCursor"], "endCursor": pageInfo["endCursor"],
	}
	return edges, info, nil
}

func shopifyStorefrontCart(value any) (any, error) {
	raw, ok := value.(map[string]any)
	if !ok {
		return nil, nil
	}
	id, err := shopifyStorefrontRequireString(raw["id"], "cart.id")
	if err != nil {
		return nil, err
	}
	checkoutURL, err := shopifyStorefrontRequireString(raw["checkoutUrl"], "cart.checkoutUrl")
	if err != nil {
		return nil, err
	}
	totalQuantity, err := shopifyStorefrontRequireInt(raw["totalQuantity"], "cart.totalQuantity")
	if err != nil {
		return nil, err
	}
	cost, _ := raw["cost"].(map[string]any)
	subtotal, err := shopifyStorefrontMoney(cost["subtotalAmount"])
	if err != nil {
		return nil, err
	}
	total, err := shopifyStorefrontMoney(cost["totalAmount"])
	if err != nil {
		return nil, err
	}
	edges, _, err := shopifyStorefrontConnection(raw["lines"], "lines")
	if err != nil {
		return nil, err
	}
	lines := []any{}
	for _, item := range edges {
		edge, ok := item.(map[string]any)
		if !ok {
			return nil, contract.Errorf(contract.ErrProviderRequest, "Shopify Storefront returned an invalid cart line.")
		}
		line, ok := edge["node"].(map[string]any)
		if !ok {
			return nil, contract.Errorf(contract.ErrProviderRequest, "Shopify Storefront returned an invalid cart line.")
		}
		lineID, err := shopifyStorefrontRequireString(line["id"], "line.id")
		if err != nil {
			return nil, err
		}
		quantity, err := shopifyStorefrontRequireInt(line["quantity"], "line.quantity")
		if err != nil {
			return nil, err
		}
		merchandise, _ := line["merchandise"].(map[string]any)
		merchID, _ := shopifyStorefrontRequireString(merchandise["id"], "merchandise.id")
		lines = append(lines, map[string]any{
			"id": lineID, "quantity": quantity, "merchandiseId": merchID,
			"merchandiseTitle": merchandise["title"], "merchandiseSku": merchandise["sku"],
			"cursor": edge["cursor"], "raw": line,
		})
	}
	return map[string]any{
		"id": id, "checkoutUrl": checkoutURL, "createdAt": raw["createdAt"], "updatedAt": raw["updatedAt"],
		"totalQuantity": totalQuantity, "subtotalAmount": subtotal, "totalAmount": total, "lines": lines, "raw": raw,
	}, nil
}

func shopifyStorefrontUserErrors(value any) []any {
	out := []any{}
	list, ok := value.([]any)
	if !ok {
		return out
	}
	for _, item := range list {
		entry, ok := item.(map[string]any)
		if !ok {
			continue
		}
		fields := []string{}
		if raw, ok := entry["field"].([]any); ok {
			for _, f := range raw {
				fields = append(fields, providers.ProviderStringValue(f))
			}
		}
		out = append(out, map[string]any{"field": fields, "message": entry["message"]})
	}
	return out
}

func shopifyStorefrontResult(action string, data map[string]any) (any, error) {
	switch action {
	case "shopify_storefront.get_shop":
		shop, ok := data["shop"].(map[string]any)
		if !ok {
			return nil, contract.Errorf(contract.ErrProviderRequest, "Shopify Storefront returned an invalid shop payload.")
		}
		name, err := shopifyStorefrontRequireString(shop["name"], "shop.name")
		if err != nil {
			return nil, err
		}
		primaryDomain, _ := shop["primaryDomain"].(map[string]any)
		return map[string]any{
			"shop": map[string]any{
				"id": shop["id"], "name": name, "description": shop["description"],
				"moneyFormat": shop["moneyFormat"], "primaryDomainUrl": primaryDomain["url"], "raw": shop,
			},
		}, nil
	case "shopify_storefront.list_products", "shopify_storefront.list_collections":
		key := "products"
		if action == "shopify_storefront.list_collections" {
			key = "collections"
		}
		edges, pageInfo, err := shopifyStorefrontConnection(data[key], key)
		if err != nil {
			return nil, err
		}
		items := []any{}
		for _, item := range edges {
			edge, ok := item.(map[string]any)
			if !ok {
				return nil, contract.Errorf(contract.ErrProviderRequest, "Shopify Storefront returned an invalid edge.")
			}
			raw, ok := edge["node"].(map[string]any)
			if !ok {
				return nil, contract.Errorf(contract.ErrProviderRequest, "Shopify Storefront returned an invalid node.")
			}
			var normalized any
			if key == "products" {
				normalized, err = shopifyStorefrontProduct(raw, false)
			} else {
				normalized, err = shopifyStorefrontCollection(raw, false)
			}
			if err != nil {
				return nil, err
			}
			itemMap := normalized.(map[string]any)
			itemMap["cursor"] = edge["cursor"]
			items = append(items, itemMap)
		}
		return map[string]any{key: items, "pageInfo": pageInfo}, nil
	case "shopify_storefront.get_product", "shopify_storefront.get_collection":
		key := "product"
		if action == "shopify_storefront.get_collection" {
			key = "collection"
		}
		raw, ok := data[key].(map[string]any)
		if !ok {
			return map[string]any{key: nil}, nil
		}
		var normalized any
		var err error
		if key == "product" {
			normalized, err = shopifyStorefrontProduct(raw, true)
		} else {
			normalized, err = shopifyStorefrontCollection(raw, true)
		}
		if err != nil {
			return nil, err
		}
		return map[string]any{key: normalized}, nil
	case "shopify_storefront.get_cart":
		cart, err := shopifyStorefrontCart(data["cart"])
		if err != nil {
			return nil, err
		}
		return map[string]any{"cart": cart}, nil
	}
	key := "cartCreate"
	if action == "shopify_storefront.add_cart_lines" {
		key = "cartLinesAdd"
	}
	result, ok := data[key].(map[string]any)
	if !ok {
		return nil, contract.Errorf(contract.ErrProviderRequest, "Shopify Storefront returned an invalid %s payload.", key)
	}
	cart, err := shopifyStorefrontCart(result["cart"])
	if err != nil {
		return nil, err
	}
	return map[string]any{"cart": cart, "userErrors": shopifyStorefrontUserErrors(result["userErrors"])}, nil
}
