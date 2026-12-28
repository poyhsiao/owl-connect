package finance

import (
	"context"
	"encoding/json"
	"net/http"
	"net/url"
	"strings"

	"app/services/contract"
	"app/services/providers"
)

const shopeeAPIBaseURL = "https://partner.shopeemobile.com"

type ShopeeRoute struct {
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

var shopeeRequiredFields = map[string][]string{
	"shopee.create_global_item":        []string{"categoryId", "name", "description", "originalPrice", "weight", "daysToShip", "condition"},
	"shopee.get_global_attribute_tree": []string{"categoryIds"},
	"shopee.get_global_items":          []string{"globalItemIds"},
	"shopee.get_item_models":           []string{"itemId"},
	"shopee.get_merchant_info":         nil,
	"shopee.get_order_escrow":          []string{"orderSerialNumber"},
	"shopee.get_orders":                []string{"orderSerialNumbers"},
	"shopee.get_return":                []string{"returnSerialNumber"},
	"shopee.get_shipping_parameters":   []string{"orderSerialNumber"},
	"shopee.get_shop_info":             nil,
	"shopee.get_shop_items":            []string{"itemIds"},
	"shopee.get_tracking_info":         []string{"orderSerialNumber"},
	"shopee.get_tracking_number":       []string{"orderSerialNumber"},
	"shopee.list_global_brands":        []string{"categoryId"},
	"shopee.list_global_categories":    nil,
	"shopee.list_global_items":         nil,
	"shopee.list_merchant_shops":       nil,
	"shopee.list_orders":               []string{"timeFrom", "timeTo"},
	"shopee.list_returns":              nil,
	"shopee.list_shop_items":           []string{"statuses"},
	"shopee.ship_order":                []string{"orderSerialNumber"},
	"shopee.update_item_prices":        []string{"itemId", "prices"},
	"shopee.update_item_stocks":        []string{"itemId", "stocks"},
	"shopee.upload_product_image":      []string{"imageUrl"},
}

var shopeeRoutes = map[string]ShopeeRoute{
	"shopee.create_global_item": {
		Method: "POST",
		Path:   "/create-global-item",
		Body:   []string{"categoryId", "name", "description", "originalPrice", "weight", "daysToShip", "condition", "merchantId", "sku", "imageIds", "stock", "packageLength", "packageWidth", "packageHeight", "brandId", "brandName", "attributes", "sellerStock"},
	},
	"shopee.get_global_attribute_tree": {
		Method: "GET",
		Path:   "/get-global-attribute-tree",
		Query:  []string{"categoryIds"},
	},
	"shopee.get_global_items": {
		Method: "GET",
		Path:   "/get-global-items",
		Query:  []string{"globalItemIds"},
	},
	"shopee.get_item_models": {
		Method: "GET",
		Path:   "/get-item-models",
		Query:  []string{"itemId"},
	},
	"shopee.get_merchant_info": {
		Method: "GET",
		Path:   "/get-merchant-info",
	},
	"shopee.get_order_escrow": {
		Method: "GET",
		Path:   "/get-order-escrow",
		Query:  []string{"orderSerialNumber"},
	},
	"shopee.get_orders": {
		Method: "GET",
		Path:   "/get-orders",
		Query:  []string{"orderSerialNumbers"},
	},
	"shopee.get_return": {
		Method: "GET",
		Path:   "/get-return",
		Query:  []string{"returnSerialNumber"},
	},
	"shopee.get_shipping_parameters": {
		Method: "GET",
		Path:   "/get-shipping-parameters",
		Query:  []string{"orderSerialNumber"},
	},
	"shopee.get_shop_info": {
		Method: "GET",
		Path:   "/get-shop-info",
	},
	"shopee.get_shop_items": {
		Method: "GET",
		Path:   "/get-shop-items",
		Query:  []string{"itemIds"},
	},
	"shopee.get_tracking_info": {
		Method: "GET",
		Path:   "/get-tracking-info",
		Query:  []string{"orderSerialNumber"},
	},
	"shopee.get_tracking_number": {
		Method: "GET",
		Path:   "/get-tracking-number",
		Query:  []string{"orderSerialNumber"},
	},
	"shopee.list_global_brands": {
		Method: "GET",
		Path:   "/list-global-brands",
		Query:  []string{"categoryId", "offset", "pageSize"},
	},
	"shopee.list_global_categories": {
		Method: "GET",
		Path:   "/list-global-categories",
	},
	"shopee.list_global_items": {
		Method: "GET",
		Path:   "/list-global-items",
		Query:  []string{"cursor", "pageSize"},
	},
	"shopee.list_merchant_shops": {
		Method: "GET",
		Path:   "/list-merchant-shops",
		Query:  []string{"page", "pageSize"},
	},
	"shopee.list_orders": {
		Method: "GET",
		Path:   "/list-orders",
		Query:  []string{"timeFrom", "timeTo", "pageSize", "cursor"},
	},
	"shopee.list_returns": {
		Method: "GET",
		Path:   "/list-returns",
		Query:  []string{"page", "pageSize"},
	},
	"shopee.list_shop_items": {
		Method: "GET",
		Path:   "/list-shop-items",
		Query:  []string{"statuses", "offset", "pageSize"},
	},
	"shopee.ship_order": {
		Method: "POST",
		Path:   "/ship-order",
		Body:   []string{"orderSerialNumber", "shopId", "packageNumber", "pickup", "dropoff", "nonIntegrated"},
	},
	"shopee.update_item_prices": {
		Method: "PATCH",
		Path:   "/update-item-prices",
		Body:   []string{"itemId", "prices", "shopId"},
	},
	"shopee.update_item_stocks": {
		Method: "PATCH",
		Path:   "/update-item-stocks",
		Body:   []string{"itemId", "stocks", "shopId"},
	},
	"shopee.upload_product_image": {
		Method: "POST",
		Path:   "/upload-product-image",
		Body:   []string{"imageUrl", "shopId", "scene", "ratio"},
	},
}

type ShopeeExecutor struct {
	client   *http.Client
	baseURL  string
	tokenURL string
}

func NewShopeeExecutor() *ShopeeExecutor {
	return &ShopeeExecutor{client: http.DefaultClient, baseURL: shopeeAPIBaseURL, tokenURL: "https://partner.shopeemobile.com/api/v2/auth/token/get"}
}

func (e *ShopeeExecutor) Execute(ctx context.Context, req contract.ExecuteRequest) (any, error) {
	route, ok := shopeeRoutes[req.ActionID]
	if !ok {
		return nil, contract.Errorf(contract.ErrActionNotFound, "Action %s is not supported.", req.ActionID)
	}
	credential, err := providers.ReadOAuth2Credential(req.Credentials, "Shopee")
	if err != nil {
		return nil, err
	}
	secrets := credential.Secrets()
	tokenEndpoint := "https://partner.shopeemobile.com/api/v2/auth/token/get"
	if credential.TokenURL != "" {
		tokenEndpoint = credential.TokenURL
	}
	token, err := providers.OAuth2AccessToken(ctx, e.client, "Shopee", providers.OAuth2TokenExchange{
		URL:        tokenEndpoint,
		AuthMethod: "form",
		GrantType:  "client_credentials",
	}, credential)
	if err != nil {
		return nil, err
	}

	input := req.Input
	if input == nil {
		input = map[string]any{}
	}
	for _, field := range shopeeRequiredFields[req.ActionID] {
		if err := shopeeRequireField(input, field); err != nil {
			return nil, err
		}
	}
	for _, field := range route.ExtraRequired {
		if err := shopeeRequireField(input, field); err != nil {
			return nil, err
		}
	}

	path := route.Path

	for _, key := range route.PathKeys {
		value, err := shopeePathValue(input, key)
		if err != nil {
			return nil, err
		}
		path = strings.ReplaceAll(path, "{"+key+"}", value)
	}
	for segment, key := range route.PathMap {
		value, err := shopeePathValue(input, key)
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

	body, err := shopeeBuildBody(input, route)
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
		return nil, providers.ProviderRedactAll(providers.ProviderUpstreamError(raw, status, "", "Shopee"), secrets...)
	}
	if parseErr != nil {
		if len(strings.TrimSpace(string(raw))) == 0 {
			return map[string]any{}, nil
		}
		return nil, providers.ProviderRedactAll(contract.Errorf(contract.ErrProviderRequest, "Shopee"+" returned invalid JSON."), secrets...)
	}
	if route.OutputKey != "" {
		record, ok := payload.(map[string]any)
		if !ok {
			return nil, providers.ProviderRedactAll(providers.ProviderStatusError(http.StatusBadGateway, "Shopee"+" returned invalid JSON."), secrets...)
		}
		payload = record[route.OutputKey]
	}

	return payload, nil
}

func shopeeBuildBody(input map[string]any, route ShopeeRoute) (any, error) {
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

func shopeeRequireField(input map[string]any, name string) error {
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

func shopeePathValue(input map[string]any, name string) (string, error) {
	if err := shopeeRequireField(input, name); err != nil {
		return "", err
	}
	return strings.ReplaceAll(url.QueryEscape(providers.ProviderStringValue(input[name])), "+", "%20"), nil
}
