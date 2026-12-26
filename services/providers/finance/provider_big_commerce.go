package finance

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/url"
	"strconv"
	"strings"

	"app/services/contract"
	"app/services/providers"
)

const bigCommerceAPIHost = "https://api.bigcommerce.com"

type bigCommerceCredential struct {
	APIKey    string `json:"apiKey"`
	StoreHash string `json:"storeHash"`
	Values    struct {
		StoreHash string `json:"storeHash"`
	} `json:"values"`
	Metadata struct {
		StoreHash string `json:"storeHash"`
	} `json:"metadata"`
}

// bigCommerceExecutor implements the BigCommerce catalog product actions.
type bigCommerceExecutor struct {
	client *http.Client
	// baseURL overrides the store-scoped Management API root; tests set it.
	baseURL string
}

func NewBigCommerceExecutor() *bigCommerceExecutor {
	return &bigCommerceExecutor{client: http.DefaultClient}
}

func (e *bigCommerceExecutor) Execute(ctx context.Context, req contract.ExecuteRequest) (any, error) {
	switch req.ActionID {
	case "big_commerce.list_products", "big_commerce.get_product", "big_commerce.create_product",
		"big_commerce.update_product", "big_commerce.delete_product":
	default:
		return nil, contract.Errorf(contract.ErrActionNotFound, "Action %s is not supported.", req.ActionID)
	}

	auth, secret, err := providers.ResolveAPIKeySecret(req.Credentials, "BigCommerce", providers.APIKeyHeader("x-auth-token", ""))
	if err != nil {
		return nil, err
	}
	storeHash, err := bigCommerceStoreHash(req.Credentials)
	if err != nil {
		return nil, err
	}

	switch req.ActionID {
	case "big_commerce.list_products":
		return e.listProducts(ctx, auth, secret, storeHash, req.Input)
	case "big_commerce.get_product":
		return e.getProduct(ctx, auth, secret, storeHash, req.Input)
	case "big_commerce.create_product":
		return e.createProduct(ctx, auth, secret, storeHash, req.Input)
	case "big_commerce.update_product":
		return e.updateProduct(ctx, auth, secret, storeHash, req.Input)
	default:
		return e.deleteProduct(ctx, auth, secret, storeHash, req.Input)
	}
}

func (e *bigCommerceExecutor) listProducts(ctx context.Context, auth providers.APIKeyAuth, secret, storeHash string, input map[string]any) (any, error) {
	query := url.Values{}
	if page, ok, err := providers.ProviderOptionalInt(input, "page"); err != nil {
		return nil, err
	} else if ok {
		query.Set("page", strconv.Itoa(page))
	}
	if limit, ok, err := providers.ProviderOptionalInt(input, "limit"); err != nil {
		return nil, err
	} else if ok {
		query.Set("limit", strconv.Itoa(limit))
	}
	for name, key := range map[string]string{"keyword": "keyword", "name": "name", "sku": "sku", "sort": "sort", "direction": "direction"} {
		if value := providers.ProviderOptionalString(input, key); value != "" {
			query.Set(name, value)
		}
	}
	if value, ok := input["isVisible"].(bool); ok {
		query.Set("is_visible", strconv.FormatBool(value))
	}
	for name, key := range map[string]string{"include": "include", "include_fields": "includeFields", "exclude_fields": "excludeFields"} {
		if value := bigCommerceCommaList(input[key]); value != "" {
			query.Set(name, value)
		}
	}

	payload, err := e.request(ctx, auth, secret, storeHash, http.MethodGet, "/catalog/products", query, nil, false, false)
	if err != nil {
		return nil, err
	}
	record, err := bigCommerceObject(payload)
	if err != nil {
		return nil, err
	}
	items, err := bigCommerceListData(record)
	if err != nil {
		return nil, err
	}
	products := make([]any, 0, len(items))
	for _, item := range items {
		product, err := bigCommerceProduct(item)
		if err != nil {
			return nil, err
		}
		products = append(products, product)
	}

	return map[string]any{"products": products, "pagination": bigCommercePagination(record["meta"])}, nil
}

func (e *bigCommerceExecutor) getProduct(ctx context.Context, auth providers.APIKeyAuth, secret, storeHash string, input map[string]any) (any, error) {
	productID, err := bigCommerceRequiredInt(input, "productId")
	if err != nil {
		return nil, err
	}
	payload, err := e.request(ctx, auth, secret, storeHash, http.MethodGet,
		"/catalog/products/"+strconv.Itoa(productID), bigCommerceReadQuery(input), nil, false, true)
	if err != nil {
		return nil, err
	}

	return bigCommerceProductOutput(payload)
}

func (e *bigCommerceExecutor) createProduct(ctx context.Context, auth providers.APIKeyAuth, secret, storeHash string, input map[string]any) (any, error) {
	body, err := bigCommerceProductBody(input, nil)
	if err != nil {
		return nil, err
	}
	payload, err := e.request(ctx, auth, secret, storeHash, http.MethodPost, "/catalog/products", nil, body, false, false)
	if err != nil {
		return nil, err
	}

	return bigCommerceProductOutput(payload)
}

func (e *bigCommerceExecutor) updateProduct(ctx context.Context, auth providers.APIKeyAuth, secret, storeHash string, input map[string]any) (any, error) {
	productID, err := bigCommerceRequiredInt(input, "productId")
	if err != nil {
		return nil, err
	}
	body, err := bigCommerceProductBody(input, map[string]bool{"productId": true})
	if err != nil {
		return nil, err
	}
	if len(body) == 0 {
		return nil, contract.Errorf(contract.ErrInvalidInput, "at least one product field must be provided for update")
	}
	payload, err := e.request(ctx, auth, secret, storeHash, http.MethodPut,
		"/catalog/products/"+strconv.Itoa(productID), nil, body, false, true)
	if err != nil {
		return nil, err
	}

	return bigCommerceProductOutput(payload)
}

func (e *bigCommerceExecutor) deleteProduct(ctx context.Context, auth providers.APIKeyAuth, secret, storeHash string, input map[string]any) (any, error) {
	productID, err := bigCommerceRequiredInt(input, "productId")
	if err != nil {
		return nil, err
	}
	if _, err := e.request(ctx, auth, secret, storeHash, http.MethodDelete,
		"/catalog/products/"+strconv.Itoa(productID), nil, nil, true, true); err != nil {
		return nil, err
	}

	return map[string]any{"success": true, "productId": productID}, nil
}

func (e *bigCommerceExecutor) request(
	ctx context.Context,
	auth providers.APIKeyAuth,
	secret, storeHash, method, path string,
	query url.Values,
	body any,
	allowEmpty, notFoundAsInvalid bool,
) (any, error) {
	target := e.apiBaseURL(storeHash) + path
	if encoded := query.Encode(); encoded != "" {
		target += "?" + encoded
	}

	raw, status, err := providers.DoProviderCall(ctx, e.client, providers.ProviderCall{
		Method:  method,
		URL:     target,
		Body:    body,
		Headers: map[string]string{auth.HeaderName: auth.HeaderValue},
	})
	if err != nil {
		return nil, providers.ProviderRedactError(err, secret)
	}

	text := strings.TrimSpace(string(raw))
	var payload any
	if text != "" {
		if err := json.Unmarshal(raw, &payload); err != nil {
			return nil, providers.ProviderRedactError(
				contract.Errorf(contract.ErrProviderRequest, "big_commerce response body is not JSON"), secret)
		}
	}

	if status < 200 || status >= 300 {
		message := bigCommerceErrorMessage(payload)
		if message == "" {
			message = fmt.Sprintf("big_commerce request failed with HTTP %d", status)
		}
		if status == http.StatusNotFound && notFoundAsInvalid {
			return nil, providers.ProviderRedactError(contract.Errorf(contract.ErrInvalidInput, "%s", message), secret)
		}

		return nil, providers.ProviderRedactError(providers.ProviderStatusError(status, message), secret)
	}

	if payload == nil {
		if allowEmpty {
			return nil, nil
		}

		return nil, contract.Errorf(contract.ErrProviderRequest, "big_commerce response body is empty")
	}

	return payload, nil
}

func (e *bigCommerceExecutor) apiBaseURL(storeHash string) string {
	if strings.TrimSpace(e.baseURL) != "" {
		return strings.TrimRight(e.baseURL, "/")
	}

	return bigCommerceAPIHost + "/stores/" + storeHash + "/v3"
}

// bigCommerceStoreHash reads the store hash from the api_key Connection
// credential, accepting the top-level field the Go contract uses plus the
// reference's values/metadata nesting.
func bigCommerceStoreHash(credentials string) (string, error) {
	var credential bigCommerceCredential
	if err := json.Unmarshal([]byte(credentials), &credential); err != nil {
		return "", contract.Errorf(contract.ErrCredentialInvalid, "The BigCommerce Connection credential must be JSON with an apiKey.")
	}
	value := credential.StoreHash
	if strings.TrimSpace(value) == "" {
		value = credential.Values.StoreHash
	}
	if strings.TrimSpace(value) == "" {
		value = credential.Metadata.StoreHash
	}

	return bigCommerceNormalizeStoreHash(value)
}

func bigCommerceNormalizeStoreHash(value string) (string, error) {
	trimmed := strings.TrimSpace(value)
	if trimmed == "" {
		return "", contract.Errorf(contract.ErrCredentialInvalid, "The BigCommerce Connection needs a storeHash.")
	}

	candidate := trimmed
	if strings.HasPrefix(candidate, "http://") || strings.HasPrefix(candidate, "https://") {
		parsed, err := url.Parse(candidate)
		if err != nil {
			return "", contract.Errorf(contract.ErrCredentialInvalid, "The BigCommerce storeHash is invalid.")
		}
		segments := strings.Split(strings.Trim(parsed.Path, "/"), "/")
		found := ""
		for index, segment := range segments {
			if segment == "stores" && index+1 < len(segments) {
				found = segments[index+1]
				break
			}
		}
		if found != "" {
			candidate = found
		} else {
			candidate = strings.Split(parsed.Hostname(), ".")[0]
		}
	}

	candidate = strings.TrimSpace(candidate)
	if !bigCommerceValidStoreHash(candidate) {
		return "", contract.Errorf(contract.ErrCredentialInvalid, "The BigCommerce storeHash is invalid.")
	}

	return candidate, nil
}

func bigCommerceValidStoreHash(value string) bool {
	if len(value) == 0 || len(value) > 64 {
		return false
	}
	for _, char := range value {
		if !(char >= 'a' && char <= 'z' || char >= 'A' && char <= 'Z' || char >= '0' && char <= '9') {
			return false
		}
	}

	return true
}

func bigCommerceObject(payload any) (map[string]any, error) {
	record, ok := payload.(map[string]any)
	if !ok {
		return nil, contract.Errorf(contract.ErrProviderRequest, "big_commerce response is not an object")
	}

	return record, nil
}

func bigCommerceListData(record map[string]any) ([]any, error) {
	items, ok := record["data"].([]any)
	if !ok {
		return nil, contract.Errorf(contract.ErrProviderRequest, "big_commerce list response is invalid")
	}

	return items, nil
}

func bigCommerceProductOutput(payload any) (map[string]any, error) {
	record, err := bigCommerceObject(payload)
	if err != nil {
		return nil, err
	}
	data, ok := record["data"].(map[string]any)
	if !ok {
		return nil, contract.Errorf(contract.ErrProviderRequest, "big_commerce product response is invalid")
	}
	product, err := bigCommerceProduct(data)
	if err != nil {
		return nil, err
	}

	return map[string]any{"product": product}, nil
}

func bigCommerceProduct(value any) (map[string]any, error) {
	record, ok := value.(map[string]any)
	if !ok {
		return nil, contract.Errorf(contract.ErrProviderRequest, "big_commerce product record is invalid")
	}
	id, hasID := bigCommerceInt(record["id"])
	name, _ := record["name"].(string)
	if !hasID || name == "" {
		return nil, contract.Errorf(contract.ErrProviderRequest, "big_commerce product is missing id or name")
	}

	product := map[string]any{
		"id":             id,
		"name":           name,
		"type":           bigCommerceNullableString(record["type"]),
		"sku":            bigCommerceNullableString(record["sku"]),
		"price":          bigCommerceNullableDecimal(record["price"]),
		"inventoryLevel": bigCommerceNullableInt(record["inventory_level"]),
		"isVisible":      bigCommerceNullableBool(record["is_visible"]),
		"customUrl":      bigCommerceCustomURL(record["custom_url"]),
		"raw":            record,
	}

	return product, nil
}

func bigCommercePagination(meta any) map[string]any {
	pagination := map[string]any{}
	if record, ok := meta.(map[string]any); ok {
		if nested, ok := record["pagination"].(map[string]any); ok {
			pagination = nested
		}
	}
	value := func(key string) any {
		if parsed, ok := bigCommerceInt(pagination[key]); ok {
			return parsed
		}

		return nil
	}

	return map[string]any{
		"total":       value("total"),
		"count":       value("count"),
		"perPage":     value("per_page"),
		"currentPage": value("current_page"),
		"totalPages":  value("total_pages"),
	}
}

func bigCommerceReadQuery(input map[string]any) url.Values {
	query := url.Values{}
	for name, key := range map[string]string{"include": "include", "include_fields": "includeFields", "exclude_fields": "excludeFields"} {
		if value := bigCommerceCommaList(input[key]); value != "" {
			query.Set(name, value)
		}
	}

	return query
}

func bigCommerceProductBody(input map[string]any, omitted map[string]bool) (map[string]any, error) {
	body := map[string]any{}
	if !omitted["name"] {
		if value := providers.ProviderOptionalString(input, "name"); value != "" {
			body["name"] = value
		}
	}
	if !omitted["type"] {
		if value := providers.ProviderOptionalString(input, "type"); value != "" {
			body["type"] = value
		}
	}
	if !omitted["price"] {
		if value, ok, err := providers.ProviderOptionalNumber(input, "price"); err != nil {
			return nil, err
		} else if ok {
			body["price"] = value
		}
	}
	if !omitted["sku"] {
		if value := providers.ProviderOptionalString(input, "sku"); value != "" {
			body["sku"] = value
		}
	}
	if !omitted["weight"] {
		if value, ok, err := providers.ProviderOptionalNumber(input, "weight"); err != nil {
			return nil, err
		} else if ok {
			body["weight"] = value
		}
	}
	if !omitted["description"] {
		if value := providers.ProviderOptionalString(input, "description"); value != "" {
			body["description"] = value
		}
	}
	if !omitted["isVisible"] {
		if value, ok := input["isVisible"].(bool); ok {
			body["is_visible"] = value
		}
	}
	if !omitted["inventoryTracking"] {
		if value := providers.ProviderOptionalString(input, "inventoryTracking"); value != "" {
			body["inventory_tracking"] = value
		}
	}
	if !omitted["inventoryLevel"] {
		if value, ok, err := providers.ProviderOptionalInt(input, "inventoryLevel"); err != nil {
			return nil, err
		} else if ok {
			body["inventory_level"] = value
		}
	}
	if !omitted["categories"] {
		if items, ok := input["categories"].([]any); ok {
			categories := make([]int, 0, len(items))
			for _, item := range items {
				id, err := bigCommerceRequiredIntValue(item, "categories")
				if err != nil {
					return nil, err
				}
				categories = append(categories, id)
			}
			body["categories"] = categories
		}
	}
	if !omitted["brandId"] {
		if value, ok, err := providers.ProviderOptionalInt(input, "brandId"); err != nil {
			return nil, err
		} else if ok {
			body["brand_id"] = value
		}
	}
	if !omitted["customUrl"] {
		if value := providers.ProviderOptionalString(input, "customUrl"); value != "" {
			body["custom_url"] = map[string]any{"url": value, "is_customized": true}
		}
	}

	return body, nil
}

func bigCommerceRequiredInt(input map[string]any, name string) (int, error) {
	value, ok, err := providers.ProviderOptionalInt(input, name)
	if err != nil {
		return 0, err
	}
	if !ok {
		return 0, contract.Errorf(contract.ErrInvalidInput, "%s is required", name)
	}

	return value, nil
}

func bigCommerceRequiredIntValue(value any, name string) (int, error) {
	switch typed := value.(type) {
	case int:
		return typed, nil
	case float64:
		if typed == float64(int(typed)) {
			return int(typed), nil
		}
	}

	return 0, contract.Errorf(contract.ErrInvalidInput, "%s must be an integer", name)
}

func bigCommerceInt(value any) (int, bool) {
	switch typed := value.(type) {
	case int:
		return typed, true
	case float64:
		if typed == float64(int(typed)) {
			return int(typed), true
		}
	}

	return 0, false
}

func bigCommerceNullableString(value any) any {
	if text, ok := value.(string); ok && text != "" {
		return text
	}

	return nil
}

func bigCommerceNullableInt(value any) any {
	if parsed, ok := bigCommerceInt(value); ok {
		return parsed
	}

	return nil
}

func bigCommerceNullableBool(value any) any {
	if parsed, ok := value.(bool); ok {
		return parsed
	}

	return nil
}

func bigCommerceNullableDecimal(value any) any {
	if parsed, ok := bigCommerceDecimal(value); ok {
		return parsed
	}

	return nil
}

func bigCommerceDecimal(value any) (float64, bool) {
	switch typed := value.(type) {
	case float64:
		return typed, true
	case string:
		trimmed := strings.TrimSpace(typed)
		if trimmed == "" {
			return 0, false
		}
		parsed, err := strconv.ParseFloat(trimmed, 64)
		if err != nil {
			return 0, false
		}

		return parsed, true
	default:
		return 0, false
	}
}

func bigCommerceCustomURL(value any) any {
	if text, ok := value.(string); ok {
		return text
	}
	if record, ok := value.(map[string]any); ok {
		if text, ok := record["url"].(string); ok && text != "" {
			return text
		}
	}

	return nil
}

func bigCommerceCommaList(value any) string {
	items, ok := value.([]any)
	if !ok {
		if values, ok := value.([]string); ok {
			items = make([]any, 0, len(values))
			for _, item := range values {
				items = append(items, item)
			}
		} else {
			return ""
		}
	}
	parts := make([]string, 0, len(items))
	for _, item := range items {
		text := providers.ProviderStringValue(item)
		if text != "" {
			parts = append(parts, text)
		}
	}

	return strings.Join(parts, ",")
}

func bigCommerceErrorMessage(payload any) string {
	record, ok := payload.(map[string]any)
	if !ok {
		return ""
	}
	for _, key := range []string{"title", "detail", "message", "error"} {
		if message, ok := record[key].(string); ok && strings.TrimSpace(message) != "" {
			return message
		}
	}

	return ""
}
