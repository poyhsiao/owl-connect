package productivity

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/url"
	"strings"

	"app/services/contract"
	"app/services/providers"
)

const (
	headoutProductionAPIBaseURL = "https://www.headout.com/api/public/v1"
	headoutSandboxAPIBaseURL    = "https://sandbox.api.test-headout.com/api/public/v1"
)

type headoutCredential struct {
	APIBaseURL string `json:"apiBaseUrl"`
}

type headoutExecutor struct {
	client  *http.Client
	baseURL string
}

func NewHeadoutExecutor() *headoutExecutor {
	return &headoutExecutor{client: http.DefaultClient, baseURL: headoutProductionAPIBaseURL}
}

func (e *headoutExecutor) Execute(ctx context.Context, req contract.ExecuteRequest) (any, error) {
	_, secret, err := providers.ResolveAPIKeySecret(req.Credentials, "Headout", providers.APIKeyHeader("Headout-Auth", ""))
	if err != nil {
		return nil, err
	}
	var credential headoutCredential
	if err := json.Unmarshal([]byte(req.Credentials), &credential); err != nil {
		return nil, contract.Errorf(contract.ErrCredentialInvalid, "The Headout Connection credential must be JSON with an apiKey.")
	}

	path, query, listKey := "", url.Values{}, ""
	switch req.ActionID {
	case "headout.list_cities":
		path, listKey = "/city", "cities"
		headoutSetQuery(query, "offset", req.Input["offset"])
		headoutSetQuery(query, "limit", req.Input["limit"])
	case "headout.list_categories_by_city":
		city, err := providers.ProviderInputString(req.Input, "cityCode")
		if err != nil {
			return nil, err
		}
		path, listKey = "/category/list-by/city", "categories"
		query.Set("cityCode", city)
		headoutSetQuery(query, "offset", req.Input["offset"])
		headoutSetQuery(query, "limit", req.Input["limit"])
	case "headout.list_products_by_city":
		city, err := providers.ProviderInputString(req.Input, "cityCode")
		if err != nil {
			return nil, err
		}
		path, listKey = "/product/listing/list-by/city", "products"
		query.Set("cityCode", city)
		for key := range map[string]bool{"currencyCode": true, "language": true, "offset": true, "limit": true} {
			headoutSetQuery(query, key, req.Input[key])
		}
	case "headout.list_products_by_category":
		category, err := providers.ProviderInputString(req.Input, "categoryId")
		if err != nil {
			return nil, err
		}
		path, listKey = "/product/listing/list-by/category", "products"
		query.Set("categoryId", category)
		for key := range map[string]bool{"currencyCode": true, "language": true, "offset": true, "limit": true} {
			headoutSetQuery(query, key, req.Input[key])
		}
	case "headout.get_product":
		id, err := providers.ProviderInputString(req.Input, "productId")
		if err != nil {
			return nil, err
		}
		path = "/product/get/" + providers.JSEncode(id)
		for key := range map[string]bool{"currencyCode": true, "language": true, "fetchVariants": true} {
			headoutSetQuery(query, key, req.Input[key])
		}
	case "headout.list_inventory_by_variant":
		variant, err := providers.ProviderInputString(req.Input, "variantId")
		if err != nil {
			return nil, err
		}
		path, listKey = "/inventory/list-by/variant", "inventories"
		query.Set("variantId", variant)
		for key := range map[string]bool{
			"startDateTime": true, "endDateTime": true, "offset": true, "limit": true, "currencyCode": true,
		} {
			headoutSetQuery(query, key, req.Input[key])
		}
	case "headout.list_bookings":
		path, listKey = "/booking", "bookings"
		headoutSetQuery(query, "offset", req.Input["offset"])
		headoutSetQuery(query, "limit", req.Input["limit"])
	case "headout.get_booking":
		id, err := providers.ProviderInputString(req.Input, "bookingId")
		if err != nil {
			return nil, err
		}
		path = "/booking/" + providers.JSEncode(id)
	default:
		return nil, contract.Errorf(contract.ErrActionNotFound, "Action %s is not supported.", req.ActionID)
	}

	baseURL := e.baseURL
	if baseURL == headoutProductionAPIBaseURL && credential.APIBaseURL != "" &&
		(credential.APIBaseURL == headoutSandboxAPIBaseURL || credential.APIBaseURL == headoutProductionAPIBaseURL) {
		baseURL = credential.APIBaseURL
	}
	if strings.HasPrefix(secret, "tk_") && credential.APIBaseURL == "" && e.baseURL == headoutProductionAPIBaseURL {
		baseURL = headoutSandboxAPIBaseURL
	}
	target := strings.TrimRight(baseURL, "/") + path
	if len(query) > 0 {
		target += "?" + query.Encode()
	}
	raw, status, err := providers.DoProviderCall(ctx, e.client, providers.ProviderCall{
		Method: http.MethodGet, URL: target,
		Headers: map[string]string{"Headout-Auth": secret, "accept": "application/json"},
	})
	if err != nil {
		return nil, providers.ProviderRedactError(err, secret)
	}
	payload, parseErr := providers.ProviderJSONValue(raw)
	if status < 200 || status >= 300 {
		return nil, providers.ProviderStatusError(status, providers.ProviderRedactKey(headoutErrorMessage(payload, status, path), secret))
	}
	if parseErr != nil {
		return nil, parseErr
	}
	record, ok := payload.(map[string]any)
	if !ok {
		return nil, contract.Errorf(contract.ErrProviderRequest, "Headout response must be an object.")
	}

	if listKey != "" {
		items, _ := record["items"].([]any)
		return map[string]any{listKey: items, "pagination": headoutPagination(record)}, nil
	}
	if req.ActionID == "headout.get_product" {
		return map[string]any{"product": record}, nil
	}
	return map[string]any{"booking": record}, nil
}

func headoutPagination(record map[string]any) map[string]any {
	total := any(0)
	if value, ok := record["total"].(float64); ok {
		total = value
	}

	return map[string]any{
		"nextUrl": record["nextUrl"], "prevUrl": record["prevUrl"],
		"total": total, "nextOffset": record["nextOffset"],
	}
}

func headoutSetQuery(query url.Values, key string, value any) {
	switch typed := value.(type) {
	case nil:
		return
	case string:
		if strings.TrimSpace(typed) != "" {
			query.Set(key, typed)
		}
	case int:
		query.Set(key, fmt.Sprint(typed))
	case float64:
		query.Set(key, fmt.Sprint(int64(typed)))
	case bool:
		query.Set(key, fmt.Sprint(typed))
	}
}

func headoutErrorMessage(payload any, status int, path string) string {
	if record, ok := payload.(map[string]any); ok {
		if text, ok := record["message"].(string); ok && text != "" {
			return text
		}
		if text, ok := record["error"].(string); ok && text != "" {
			return text
		}
		if errors, ok := record["errors"].([]any); ok && len(errors) > 0 {
			if text, ok := errors[0].(string); ok && text != "" {
				return text
			}
		}
	}

	return fmt.Sprintf("headout %s request failed with status %d", path, status)
}
