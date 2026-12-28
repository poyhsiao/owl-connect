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

const vtexDefaultEnvironment = "vtexcommercestable"

type vtexExecutor struct {
	client   *http.Client
	baseURL  string
	override bool
}

func NewVtexExecutor() *vtexExecutor {
	return &vtexExecutor{client: http.DefaultClient}
}

func (e *vtexExecutor) Execute(ctx context.Context, req contract.ExecuteRequest) (any, error) {
	appKey, appToken, accountName, err := vtexCredential(req.Credentials)
	if err != nil {
		return nil, err
	}
	input := req.Input
	if input == nil {
		input = map[string]any{}
	}
	var path string
	query := url.Values{}
	switch req.ActionID {
	case "vtex.get_product":
		productID, err := providers.ProviderPositiveInt(input, "productId")
		if err != nil {
			return nil, err
		}
		path = "/api/catalog/pvt/product/" + itoa(productID)
	case "vtex.list_brands":
		path = "/api/catalog_system/pvt/brand/list"
	case "vtex.list_category_tree":
		levels, err := providers.ProviderPositiveInt(input, "categoryLevels")
		if err != nil {
			return nil, err
		}
		path = "/api/catalog_system/pub/category/tree/" + itoa(levels)
	case "vtex.list_product_and_sku_ids":
		path = "/api/catalog_system/pvt/products/GetProductAndSkuIds"
		vtexSetNumberQuery(query, input, "categoryId", "categoryId")
		vtexSetNumberQuery(query, input, "from", "_from")
		vtexSetNumberQuery(query, input, "to", "_to")
	case "vtex.search_products":
		path = "/api/catalog_system/pub/products/search"
		vtexSetStringQuery(query, input, "fullText", "ft")
		vtexSetStringQuery(query, input, "orderBy", "O")
		vtexSetNumberQuery(query, input, "from", "_from")
		vtexSetNumberQuery(query, input, "to", "_to")
		if raw, ok := input["filterQueries"].([]any); ok {
			for _, item := range raw {
				if text := providers.ProviderStringOrEmpty(item); text != "" {
					query.Add("fq", text)
				}
			}
		}
		from, hasFrom, _ := providers.ProviderOptionalInt(input, "from")
		to, hasTo, _ := providers.ProviderOptionalInt(input, "to")
		if hasFrom && hasTo && (to < from || to-from > 50) {
			return nil, contract.Errorf(contract.ErrInvalidInput, "to must be greater than or equal to from and no more than 50 greater than from.")
		}
	default:
		return nil, contract.Errorf(contract.ErrActionNotFound, "Action %s is not supported.", req.ActionID)
	}

	baseURL := e.baseURL
	if !e.override {
		baseURL = "https://" + accountName + "." + vtexDefaultEnvironment + ".com.br"
	}
	target := strings.TrimRight(baseURL, "/") + path
	if encoded := query.Encode(); encoded != "" {
		target += "?" + encoded
	}
	payload, err := providers.ProviderCallJSON(ctx, e.client, providers.ProviderCall{
		Method: http.MethodGet,
		URL:    target,
		Headers: map[string]string{
			"x-vtex-api-appkey":   appKey,
			"x-vtex-api-apptoken": appToken,
		},
	}, "VTEX", appToken)
	if err != nil {
		return nil, err
	}
	return vtexTransform(req.ActionID, payload)
}

func vtexCredential(credentials string) (appKey, appToken, accountName string, err error) {
	appKey, err = providers.ProviderAPIKey(credentials, "VTEX", true)
	if err != nil {
		return "", "", "", err
	}
	var credential struct {
		AppToken    string `json:"appToken"`
		AccountName string `json:"accountName"`
	}
	if err := json.Unmarshal([]byte(credentials), &credential); err != nil {
		return "", "", "", contract.Errorf(contract.ErrCredentialInvalid, "The VTEX Connection credential must be JSON with an apiKey.")
	}
	appToken = strings.TrimSpace(credential.AppToken)
	if appToken == "" {
		return "", "", "", contract.Errorf(contract.ErrCredentialInvalid, "VTEX requires appToken in the Connection credential.")
	}
	accountName = strings.ToLower(strings.TrimSpace(credential.AccountName))
	if accountName == "" || len(accountName) > 63 || strings.HasPrefix(accountName, "-") || strings.HasSuffix(accountName, "-") {
		return "", "", "", contract.Errorf(contract.ErrCredentialInvalid, "VTEX requires a valid accountName in the Connection credential.")
	}
	for _, char := range accountName {
		if !((char >= 'a' && char <= 'z') || (char >= '0' && char <= '9') || char == '-') {
			return "", "", "", contract.Errorf(contract.ErrCredentialInvalid, "VTEX accountName must be a lowercase DNS label.")
		}
	}
	return appKey, appToken, accountName, nil
}

func vtexSetNumberQuery(query url.Values, input map[string]any, inputKey, queryKey string) {
	if value, ok, err := providers.ProviderOptionalInt(input, inputKey); ok && err == nil {
		query.Set(queryKey, itoa(value))
	}
}

func vtexSetStringQuery(query url.Values, input map[string]any, inputKey, queryKey string) {
	if value := providers.ProviderOptionalString(input, inputKey); value != "" {
		query.Set(queryKey, value)
	}
}

func vtexTransform(action string, payload any) (any, error) {
	switch action {
	case "vtex.get_product":
		object, ok := payload.(map[string]any)
		if !ok {
			return nil, contract.Errorf(contract.ErrProviderRequest, "VTEX product response must be an object.")
		}
		return map[string]any{"product": object}, nil
	case "vtex.list_brands":
		items, ok := payload.([]any)
		if !ok {
			return nil, contract.Errorf(contract.ErrProviderRequest, "VTEX brands response must be an array.")
		}
		return map[string]any{"brands": items}, nil
	case "vtex.list_category_tree":
		items, ok := payload.([]any)
		if !ok {
			return nil, contract.Errorf(contract.ErrProviderRequest, "VTEX category tree response must be an array.")
		}
		return map[string]any{"categories": items}, nil
	case "vtex.search_products":
		items, ok := payload.([]any)
		if !ok {
			return nil, contract.Errorf(contract.ErrProviderRequest, "VTEX search response must be an array.")
		}
		return map[string]any{"products": items}, nil
	}
	object, ok := payload.(map[string]any)
	if !ok {
		return nil, contract.Errorf(contract.ErrProviderRequest, "VTEX response must be an object.")
	}
	data, ok := object["data"].(map[string]any)
	if !ok {
		return nil, contract.Errorf(contract.ErrProviderRequest, "VTEX product and SKU ID response is missing data.")
	}
	rangeObj, ok := object["range"].(map[string]any)
	if !ok {
		return nil, contract.Errorf(contract.ErrProviderRequest, "VTEX product and SKU ID response is missing range.")
	}
	return map[string]any{"productIdsByProductId": data, "range": rangeObj}, nil
}
