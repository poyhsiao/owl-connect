package finance

import (
	"context"
	"encoding/json"
	"math"
	"net/http"
	"net/url"
	"strconv"
	"strings"

	"app/services/contract"
	"app/services/providers"
)

type adobeCommerceCredential struct {
	BaseURL   string `json:"baseUrl"`
	StoreCode string `json:"storeCode"`
}

type adobeCommerceContext struct {
	apiKey    string
	baseURL   string
	storeCode string
}

// adobeCommerceExecutor implements the Adobe Commerce product and category
// search actions.
type adobeCommerceExecutor struct {
	client              *http.Client
	AllowPrivateNetwork bool
}

func NewAdobeCommerceExecutor() *adobeCommerceExecutor {
	return &adobeCommerceExecutor{client: http.DefaultClient, AllowPrivateNetwork: providers.AllowPrivateNetwork()}
}

func (e *adobeCommerceExecutor) Execute(ctx context.Context, req contract.ExecuteRequest) (any, error) {
	auth, err := providers.ResolveAPIKey(req.Credentials, "Adobe Commerce", providers.APIKeyHeader("authorization", "Bearer "))
	if err != nil {
		return nil, err
	}
	credential, err := e.readCredential(req.Credentials)
	if err != nil {
		return nil, err
	}
	credential.apiKey = auth.HeaderValue

	switch req.ActionID {
	case "adobe_commerce.list_products":
		values := url.Values{}
		if fields := adobeCommerceOptionalString(req.Input, "fields"); fields != "" {
			values.Set("fields", fields)
		}
		if err := adobeCommerceAppendSearchCriteria(values, req.Input); err != nil {
			return nil, err
		}
		payload, err := e.request(ctx, adobeCommerceWithStoreCode(credential, req.Input), []string{"products"}, values)
		if err != nil {
			return nil, err
		}
		return adobeCommerceProductSearchResult(payload)
	case "adobe_commerce.get_product":
		sku, err := providers.ProviderInputString(req.Input, "sku")
		if err != nil {
			return nil, err
		}
		values := url.Values{}
		if value, ok := req.Input["editMode"].(bool); ok {
			values.Set("editMode", strconv.FormatBool(value))
		}
		if value, ok, err := providers.ProviderOptionalInt(req.Input, "storeId"); err != nil {
			return nil, err
		} else if ok {
			values.Set("storeId", strconv.Itoa(value))
		}
		if value, ok := req.Input["forceReload"].(bool); ok {
			values.Set("forceReload", strconv.FormatBool(value))
		}
		if fields := adobeCommerceOptionalString(req.Input, "fields"); fields != "" {
			values.Set("fields", fields)
		}
		payload, err := e.request(ctx, adobeCommerceWithStoreCode(credential, req.Input), []string{"products", sku}, values)
		if err != nil {
			return nil, err
		}
		product, err := adobeCommerceProduct(payload)
		if err != nil {
			return nil, err
		}
		return map[string]any{"product": product}, nil
	case "adobe_commerce.list_categories":
		values := url.Values{}
		if value, ok, err := providers.ProviderOptionalInt(req.Input, "rootCategoryId"); err != nil {
			return nil, err
		} else if ok {
			values.Set("rootCategoryId", strconv.Itoa(value))
		}
		if value, ok, err := providers.ProviderOptionalInt(req.Input, "depth"); err != nil {
			return nil, err
		} else if ok {
			values.Set("depth", strconv.Itoa(value))
		}
		if fields := adobeCommerceOptionalString(req.Input, "fields"); fields != "" {
			values.Set("fields", fields)
		}
		payload, err := e.request(ctx, adobeCommerceWithStoreCode(credential, req.Input), []string{"categories"}, values)
		if err != nil {
			return nil, err
		}
		category, err := adobeCommerceCategory(payload)
		if err != nil {
			return nil, err
		}
		return map[string]any{"category": category}, nil
	case "adobe_commerce.get_category":
		categoryID, ok, err := providers.ProviderOptionalInt(req.Input, "categoryId")
		if err != nil {
			return nil, err
		}
		if !ok {
			return nil, contract.Errorf(contract.ErrInvalidInput, "categoryId must be an integer.")
		}
		values := url.Values{}
		if value, ok, err := providers.ProviderOptionalInt(req.Input, "storeId"); err != nil {
			return nil, err
		} else if ok {
			values.Set("storeId", strconv.Itoa(value))
		}
		if fields := adobeCommerceOptionalString(req.Input, "fields"); fields != "" {
			values.Set("fields", fields)
		}
		payload, err := e.request(ctx, adobeCommerceWithStoreCode(credential, req.Input), []string{"categories", strconv.Itoa(categoryID)}, values)
		if err != nil {
			return nil, err
		}
		category, err := adobeCommerceCategory(payload)
		if err != nil {
			return nil, err
		}
		return map[string]any{"category": category}, nil
	default:
		return nil, contract.Errorf(contract.ErrActionNotFound, "Action %s is not supported.", req.ActionID)
	}
}

func adobeCommerceWithStoreCode(credential adobeCommerceContext, input map[string]any) adobeCommerceContext {
	if storeCode := adobeCommerceOptionalString(input, "storeCode"); storeCode != "" {
		credential.storeCode = storeCode
	}

	return credential
}

func (e *adobeCommerceExecutor) readCredential(credentials string) (adobeCommerceContext, error) {
	if strings.TrimSpace(credentials) == "" {
		return adobeCommerceContext{}, contract.Errorf(contract.ErrCredentialInvalid, "The Adobe Commerce Connection credential is required.")
	}
	var credential adobeCommerceCredential
	if err := json.Unmarshal([]byte(credentials), &credential); err != nil {
		return adobeCommerceContext{}, contract.Errorf(contract.ErrCredentialInvalid, "The Adobe Commerce Connection credential must be a JSON object.")
	}
	baseURL, err := e.normalizeBaseURL(credential.BaseURL)
	if err != nil {
		return adobeCommerceContext{}, err
	}

	return adobeCommerceContext{baseURL: baseURL, storeCode: strings.TrimSpace(credential.StoreCode)}, nil
}

func (e *adobeCommerceExecutor) normalizeBaseURL(rawValue string) (string, error) {
	raw := strings.TrimSpace(rawValue)
	if raw == "" {
		return "", contract.Errorf(contract.ErrCredentialInvalid, "baseUrl is required")
	}
	withProtocol := raw
	if !strings.Contains(raw, "://") {
		withProtocol = "https://" + raw
	}
	parsed, err := url.Parse(withProtocol)
	if err != nil || parsed.Scheme == "" || parsed.Host == "" {
		return "", contract.Errorf(contract.ErrCredentialInvalid, "baseUrl must be an absolute URL")
	}
	if parsed.Scheme != "https" {
		return "", contract.Errorf(contract.ErrCredentialInvalid, "baseUrl must use https")
	}
	if parsed.User != nil {
		return "", contract.Errorf(contract.ErrCredentialInvalid, "baseUrl must not include credentials")
	}
	if !e.AllowPrivateNetwork {
		if err := providers.CheckPublicProviderTarget(parsed.Hostname()); err != nil {
			return "", contract.Errorf(contract.ErrCredentialInvalid, "baseUrl must not target a private address")
		}
	}
	parsed.Fragment = ""
	parsed.RawQuery = ""
	parsed.Path = adobeCommerceBasePath(parsed.Path)

	return strings.TrimRight(parsed.String(), "/"), nil
}

func adobeCommerceBasePath(pathname string) string {
	trimmed := strings.TrimRight(pathname, "/")
	if trimmed == "" || trimmed == "/" {
		return "/"
	}
	segments := adobeCommercePathSegments(trimmed)
	if len(segments) > 0 && segments[len(segments)-1] == "rest" {
		segments = segments[:len(segments)-1]
	}
	if len(segments) == 0 {
		return "/"
	}

	return "/" + strings.Join(segments, "/")
}

func adobeCommercePathSegments(pathname string) []string {
	segments := make([]string, 0)
	for _, segment := range strings.Split(pathname, "/") {
		if trimmed := strings.TrimSpace(segment); trimmed != "" {
			segments = append(segments, trimmed)
		}
	}

	return segments
}

func adobeCommerceURL(credential adobeCommerceContext, pathSegments []string) string {
	parsed, _ := url.Parse(credential.baseURL)
	segments := adobeCommercePathSegments(parsed.Path)
	segments = append(segments, "rest")
	if credential.storeCode != "" {
		segments = append(segments, credential.storeCode)
	}
	segments = append(segments, "V1")
	segments = append(segments, pathSegments...)
	escaped := make([]string, 0, len(segments))
	for _, segment := range segments {
		escaped = append(escaped, url.PathEscape(segment))
	}
	parsed.Path = "/" + strings.Join(segments, "/")
	parsed.RawPath = "/" + strings.Join(escaped, "/")
	parsed.RawQuery = ""
	parsed.Fragment = ""

	return parsed.String()
}

func (e *adobeCommerceExecutor) request(ctx context.Context, credential adobeCommerceContext, pathSegments []string, values url.Values) (any, error) {
	target := adobeCommerceURL(credential, pathSegments)
	if len(values) > 0 {
		target += "?" + values.Encode()
	}

	raw, status, err := providers.DoProviderCall(ctx, e.client, providers.ProviderCall{
		Method: http.MethodGet,
		URL:    target,
		Headers: map[string]string{
			"authorization": credential.apiKey,
		},
	})
	if err != nil {
		return nil, providers.ProviderRedactError(err, credential.apiKey)
	}

	payload, jsonErr := providers.ProviderJSONValue(raw)
	if jsonErr != nil {
		if status < 200 || status >= 300 {
			return nil, providers.ProviderStatusError(adobeCommerceStatus(status), strings.TrimSpace(string(raw)))
		}
		return nil, contract.Errorf(contract.ErrProviderRequest, "Adobe Commerce returned invalid JSON.")
	}
	if status < 200 || status >= 300 {
		return nil, providers.ProviderStatusError(adobeCommerceStatus(status), adobeCommerceErrorMessage(payload, status))
	}

	return payload, nil
}

func adobeCommerceStatus(status int) int {
	switch {
	case status == http.StatusUnauthorized || status == http.StatusForbidden:
		return status
	case status >= 400 && status < 500 && status != http.StatusTooManyRequests:
		return http.StatusBadRequest
	default:
		return status
	}
}

func adobeCommerceErrorMessage(payload any, status int) string {
	if text, ok := payload.(string); ok {
		if trimmed := strings.TrimSpace(text); trimmed != "" {
			return trimmed
		}
	}
	if body, ok := payload.(map[string]any); ok {
		if message, ok := body["message"].(string); ok && strings.TrimSpace(message) != "" {
			return message
		}
		if errors, ok := body["errors"].([]any); ok {
			for _, item := range errors {
				if record, ok := item.(map[string]any); ok {
					if message, ok := record["message"].(string); ok && strings.TrimSpace(message) != "" {
						return message
					}
				}
			}
		}
	}

	return "Adobe Commerce request failed with status " + strconv.Itoa(status)
}

func adobeCommerceAppendSearchCriteria(values url.Values, input map[string]any) error {
	if filterGroups, ok := input["filterGroups"].([]any); ok {
		for groupIndex, group := range filterGroups {
			groupRecord, ok := group.(map[string]any)
			if !ok {
				continue
			}
			filters, _ := groupRecord["filters"].([]any)
			for filterIndex, filter := range filters {
				filterRecord, ok := filter.(map[string]any)
				if !ok {
					continue
				}
				prefix := "searchCriteria[filter_groups][" + strconv.Itoa(groupIndex) + "][filters][" + strconv.Itoa(filterIndex) + "]"
				field, err := adobeCommerceRequiredString(filterRecord["field"], "field")
				if err != nil {
					return err
				}
				value, err := adobeCommerceRequiredString(filterRecord["value"], "value")
				if err != nil {
					return err
				}
				values.Set(prefix+"[field]", field)
				values.Set(prefix+"[value]", value)
				if conditionType := adobeCommerceOptionalValue(filterRecord["conditionType"]); conditionType != "" {
					values.Set(prefix+"[condition_type]", conditionType)
				}
			}
		}
	}

	if sortOrders, ok := input["sortOrders"].([]any); ok {
		for index, sortOrder := range sortOrders {
			sortRecord, ok := sortOrder.(map[string]any)
			if !ok {
				continue
			}
			prefix := "searchCriteria[sortOrders][" + strconv.Itoa(index) + "]"
			field, err := adobeCommerceRequiredString(sortRecord["field"], "field")
			if err != nil {
				return err
			}
			values.Set(prefix+"[field]", field)
			if direction := adobeCommerceOptionalValue(sortRecord["direction"]); direction != "" {
				values.Set(prefix+"[direction]", direction)
			}
		}
	}

	if pageSize, ok, err := providers.ProviderOptionalInt(input, "pageSize"); err != nil {
		return err
	} else if ok {
		values.Set("searchCriteria[pageSize]", strconv.Itoa(pageSize))
	}
	if currentPage, ok, err := providers.ProviderOptionalInt(input, "currentPage"); err != nil {
		return err
	} else if ok {
		values.Set("searchCriteria[currentPage]", strconv.Itoa(currentPage))
	}

	return nil
}

func adobeCommerceRequiredString(value any, field string) (string, error) {
	if text, ok := value.(string); ok {
		if trimmed := strings.TrimSpace(text); trimmed != "" {
			return trimmed, nil
		}
	}

	return "", contract.Errorf(contract.ErrInvalidInput, "%s is required", field)
}

func adobeCommerceOptionalValue(value any) string {
	if text, ok := value.(string); ok {
		return strings.TrimSpace(text)
	}

	return ""
}

func adobeCommerceOptionalString(input map[string]any, name string) string {
	return strings.TrimSpace(providers.ProviderOptionalString(input, name))
}

func adobeCommerceProductSearchResult(payload any) (map[string]any, error) {
	body, ok := payload.(map[string]any)
	if !ok {
		return nil, contract.Errorf(contract.ErrProviderRequest, "Adobe Commerce returned an invalid product search response payload.")
	}
	items, _ := body["items"].([]any)
	products := make([]any, 0, len(items))
	for _, item := range items {
		product, err := adobeCommerceProduct(item)
		if err != nil {
			return nil, err
		}
		products = append(products, product)
	}
	totalCount := len(items)
	if value, ok := adobeCommerceInt(body["total_count"]); ok {
		totalCount = value
	}
	var searchCriteria any
	if value, ok := body["search_criteria"].(map[string]any); ok {
		searchCriteria = value
	}

	return map[string]any{"products": products, "searchCriteria": searchCriteria, "totalCount": totalCount}, nil
}

func adobeCommerceProduct(payload any) (map[string]any, error) {
	product, ok := payload.(map[string]any)
	if !ok {
		return nil, contract.Errorf(contract.ErrProviderRequest, "Adobe Commerce returned an invalid product payload.")
	}
	sku := ""
	if value, ok := adobeCommerceString(product["sku"]).(string); ok {
		sku = value
	}

	return map[string]any{
		"id":                  adobeCommerceNullableInt(product["id"]),
		"sku":                 sku,
		"name":                adobeCommerceString(product["name"]),
		"price":               adobeCommerceNullableNumber(product["price"]),
		"typeId":              adobeCommerceString(product["type_id"]),
		"attributeSetId":      adobeCommerceNullableInt(product["attribute_set_id"]),
		"status":              adobeCommerceNullableInt(product["status"]),
		"visibility":          adobeCommerceNullableInt(product["visibility"]),
		"createdAt":           adobeCommerceString(product["created_at"]),
		"updatedAt":           adobeCommerceString(product["updated_at"]),
		"customAttributes":    adobeCommerceObjectArray(product["custom_attributes"]),
		"extensionAttributes": adobeCommerceNullableObject(product["extension_attributes"]),
		"raw":                 product,
	}, nil
}

func adobeCommerceCategory(payload any) (map[string]any, error) {
	category, ok := payload.(map[string]any)
	if !ok {
		return nil, contract.Errorf(contract.ErrProviderRequest, "Adobe Commerce returned an invalid category payload.")
	}

	return map[string]any{
		"id":           adobeCommerceNullableInt(category["id"]),
		"parentId":     adobeCommerceNullableInt(category["parent_id"]),
		"name":         adobeCommerceString(category["name"]),
		"isActive":     adobeCommerceNullableBool(category["is_active"]),
		"position":     adobeCommerceNullableInt(category["position"]),
		"level":        adobeCommerceNullableInt(category["level"]),
		"path":         adobeCommerceString(category["path"]),
		"productCount": adobeCommerceNullableInt(category["product_count"]),
		"children":     adobeCommerceObjectArray(category["children_data"]),
		"raw":          category,
	}, nil
}

func adobeCommerceObjectArray(value any) []any {
	items, ok := value.([]any)
	if !ok {
		return []any{}
	}
	records := make([]any, 0, len(items))
	for _, item := range items {
		if record, ok := item.(map[string]any); ok {
			records = append(records, record)
		}
	}

	return records
}

func adobeCommerceString(value any) any {
	if text, ok := value.(string); ok {
		if trimmed := strings.TrimSpace(text); trimmed != "" {
			return trimmed
		}
	}

	return nil
}

func adobeCommerceNullableObject(value any) any {
	if record, ok := value.(map[string]any); ok {
		return record
	}

	return nil
}

func adobeCommerceNullableBool(value any) any {
	if boolean, ok := value.(bool); ok {
		return boolean
	}

	return nil
}

func adobeCommerceInt(value any) (int, bool) {
	switch typed := value.(type) {
	case int:
		return typed, true
	case float64:
		if typed == math.Trunc(typed) {
			return int(typed), true
		}
	}

	return 0, false
}

func adobeCommerceNullableInt(value any) any {
	if number, ok := adobeCommerceInt(value); ok {
		return number
	}

	return nil
}

func adobeCommerceNullableNumber(value any) any {
	switch typed := value.(type) {
	case int:
		return float64(typed)
	case float64:
		if !math.IsNaN(typed) && !math.IsInf(typed, 0) {
			return typed
		}
	}

	return nil
}
