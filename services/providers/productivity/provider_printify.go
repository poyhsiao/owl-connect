package productivity

import (
	"context"
	"net/http"
	"net/url"
	"strconv"
	"strings"

	"app/services/contract"
	"app/services/providers"
)

const printifyAPIBaseURL = "https://api.printify.com/v1"

type printifyExecutor struct {
	client  *http.Client
	baseURL string
}

func NewPrintifyExecutor() *printifyExecutor {
	return &printifyExecutor{client: http.DefaultClient, baseURL: printifyAPIBaseURL}
}

var printifyActionNames = map[string]bool{
	"printify.list_shops":    true,
	"printify.list_products": true,
	"printify.get_product":   true,
	"printify.list_orders":   true,
	"printify.get_order":     true,
}

func (e *printifyExecutor) Execute(ctx context.Context, req contract.ExecuteRequest) (any, error) {
	if !printifyActionNames[req.ActionID] {
		return nil, contract.Errorf(contract.ErrActionNotFound, "Action %s is not supported.", req.ActionID)
	}
	auth, secret, err := providers.ResolveAPIKeySecret(req.Credentials, "Printify", providers.APIKeyHeader("Authorization", "Bearer "))
	if err != nil {
		return nil, err
	}

	path := ""
	query := url.Values{}
	outputKey := ""
	collection := false
	switch req.ActionID {
	case "printify.list_shops":
		path = "/shops.json"
	case "printify.list_products":
		shopID, err := printifyShopID(req.Input)
		if err != nil {
			return nil, err
		}
		path, outputKey, collection = "/shops/"+shopID+"/products.json", "products", true
		printifyQuery(query, req.Input, "page", "page")
		printifyQuery(query, req.Input, "limit", "limit")
	case "printify.get_product":
		shopID, err := printifyShopID(req.Input)
		if err != nil {
			return nil, err
		}
		id, err := providers.ProviderInputString(req.Input, "productId")
		if err != nil {
			return nil, err
		}
		path, outputKey = "/shops/"+shopID+"/products/"+providers.JSEncode(id)+".json", "product"
	case "printify.list_orders":
		shopID, err := printifyShopID(req.Input)
		if err != nil {
			return nil, err
		}
		path, outputKey, collection = "/shops/"+shopID+"/orders.json", "orders", true
		printifyQuery(query, req.Input, "page", "page")
		printifyQuery(query, req.Input, "limit", "limit")
		printifyQuery(query, req.Input, "status", "status")
		printifyQuery(query, req.Input, "sku", "sku")
	case "printify.get_order":
		shopID, err := printifyShopID(req.Input)
		if err != nil {
			return nil, err
		}
		id, err := providers.ProviderInputString(req.Input, "orderId")
		if err != nil {
			return nil, err
		}
		path, outputKey = "/shops/"+shopID+"/orders/"+providers.JSEncode(id)+".json", "order"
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
		return nil, providers.ProviderRedactError(providers.ProviderStatusError(status, message), secret)
	}
	if parseErr != nil {
		return nil, providers.ProviderRedactError(parseErr, secret)
	}
	if req.ActionID == "printify.list_shops" {
		shops, ok := payload.([]any)
		if !ok {
			return nil, contract.Errorf(contract.ErrProviderRequest, "Printify returned an invalid shops response.")
		}
		return map[string]any{"shops": shops}, nil
	}
	if collection {
		record, ok := payload.(map[string]any)
		if !ok {
			return nil, contract.Errorf(contract.ErrProviderRequest, "Printify returned an invalid paginated response.")
		}
		items, ok := record["data"].([]any)
		if !ok {
			return nil, contract.Errorf(contract.ErrProviderRequest, "Printify returned an invalid paginated response.")
		}
		return map[string]any{
			outputKey:     items,
			"currentPage": printifyPageNumber(record["current_page"], 1),
			"lastPage":    printifyPageNumber(record["last_page"], 1),
			"total":       printifyPageNumber(record["total"], 0),
		}, nil
	}
	return map[string]any{outputKey: payload}, nil
}

func printifyShopID(input map[string]any) (string, error) {
	id, ok, err := providers.ProviderOptionalInt(input, "shopId")
	if err != nil {
		return "", err
	}
	if !ok || id < 1 {
		return "", contract.Errorf(contract.ErrInvalidInput, "shopId must be a positive integer.")
	}
	return strconv.Itoa(id), nil
}

func printifyQuery(query url.Values, input map[string]any, inputKey, queryKey string) {
	if value := providers.ProviderOptionalString(input, inputKey); value != "" {
		query.Set(queryKey, value)
	} else if number, ok, err := providers.ProviderOptionalInt(input, inputKey); err == nil && ok {
		query.Set(queryKey, strconv.Itoa(number))
	}
}

func printifyPageNumber(value any, minimum int) int {
	if number, ok := providers.ProviderInteger(value); ok && number >= minimum {
		return number
	}
	return minimum
}
