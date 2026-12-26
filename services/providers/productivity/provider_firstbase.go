package productivity

import (
	"context"
	"fmt"
	"net/http"
	"net/url"
	"strconv"
	"strings"

	"app/services/contract"
	"app/services/providers"
)

const firstbaseBaseURL = "https://apipub.firstbasehq.com"

var firstbaseSortBy = map[string]bool{
	"product": true, "skuId": true, "createdAt": true, "updatedAt": true, "serialNumber": true,
	"deployStatus": true, "deployReason": true, "assignee": true, "condition": true,
	"renewalDate": true, "category": true, "suppliedBy": true,
}

type firstbaseExecutor struct {
	client  *http.Client
	baseURL string
}

func NewFirstbaseExecutor() *firstbaseExecutor {
	return &firstbaseExecutor{client: http.DefaultClient, baseURL: firstbaseBaseURL}
}

func (e *firstbaseExecutor) Execute(ctx context.Context, req contract.ExecuteRequest) (any, error) {
	auth, secret, err := providers.ResolveAPIKeySecret(req.Credentials, "Firstbase", providers.APIKeyHeader("Authorization", "ApiKey "))
	if err != nil {
		return nil, err
	}

	var path string
	query := url.Values{}
	switch req.ActionID {
	case "firstbase.list_inventory":
		if req.Input["personId"] != nil && req.Input["assignedEmail"] != nil {
			return nil, contract.Errorf(contract.ErrInvalidInput, "personId and assignedEmail cannot be combined.")
		}
		if err := firstbasePageRange(req.Input); err != nil {
			return nil, err
		}
		if value := providers.ProviderOptionalString(req.Input, "sortBy"); value != "" && !firstbaseSortBy[value] {
			return nil, contract.Errorf(contract.ErrInvalidInput, "sortBy is not a supported field.")
		}
		if value := providers.ProviderOptionalString(req.Input, "sortDirection"); value != "" && value != "ASC" && value != "DESC" {
			return nil, contract.Errorf(contract.ErrInvalidInput, "sortDirection must be ASC or DESC.")
		}
		path = "/api/v1/inventory"
		firstbaseQuery(query, req.Input, []string{"personId", "warehouseId", "officeId", "searchString", "updatedAtFrom", "updatedAtTo", "assignedEmail", "sortBy", "sortDirection"})
		firstbaseQueryArrays(query, req.Input, []string{"categories", "deployStatuses", "skuIds", "serialNumber", "vendorSku"})
	case "firstbase.get_inventory":
		id, err := providers.ProviderInputString(req.Input, "inventoryId")
		if err != nil {
			return nil, err
		}
		path = "/api/v1/inventory/" + providers.JSEncode(id)
	case "firstbase.list_catalog_skus":
		if err := firstbasePageRange(req.Input); err != nil {
			return nil, err
		}
		path = "/api/v1/catalog/skus"
		firstbaseQuery(query, req.Input, nil)
		firstbaseQueryArrays(query, req.Input, []string{"categories"})
	case "firstbase.get_catalog_sku":
		id, err := providers.ProviderInputString(req.Input, "skuId")
		if err != nil {
			return nil, err
		}
		path = "/api/v1/catalog/skus/" + providers.JSEncode(id)
	case "firstbase.list_brands", "firstbase.list_categories":
		if value, ok, err := providers.ProviderOptionalInt(req.Input, "size"); err != nil || (ok && (value < 1 || value > 100)) {
			return nil, contract.Errorf(contract.ErrInvalidInput, "size must be between 1 and 100.")
		}
		path = "/api/v1/brands"
		if req.ActionID == "firstbase.list_categories" {
			path = "/api/v1/categories"
		}
		firstbaseQuery(query, req.Input, []string{"code", "name", "active"})
	default:
		return nil, contract.Errorf(contract.ErrActionNotFound, "Action %s is not supported.", req.ActionID)
	}
	if req.ActionID == "firstbase.list_inventory" || req.ActionID == "firstbase.list_catalog_skus" ||
		req.ActionID == "firstbase.list_brands" || req.ActionID == "firstbase.list_categories" {
		if value, ok, err := providers.ProviderOptionalInt(req.Input, "page"); err != nil || (ok && value < 1) {
			return nil, contract.Errorf(contract.ErrInvalidInput, "page must be a positive integer.")
		}
		firstbaseQuery(query, req.Input, []string{"page", "size"})
	}

	target := strings.TrimRight(e.baseURL, "/") + path
	if encoded := query.Encode(); encoded != "" {
		target += "?" + encoded
	}
	raw, status, err := providers.DoProviderCall(ctx, e.client, providers.ProviderCall{
		Method:  http.MethodGet,
		URL:     target,
		Headers: map[string]string{"Authorization": auth.HeaderValue},
	})
	if err != nil {
		return nil, providers.ProviderRedactError(err, secret)
	}
	payload, decodeErr := providers.ProviderJSONValue(raw)
	if status < 200 || status >= 300 {
		message := firstbaseErrorMessage(payload)
		if message == "" {
			message = "Firstbase API returned " + strconv.Itoa(status)
		}
		return nil, providers.ProviderStatusError(status, providers.ProviderRedactKey(message, secret))
	}
	if decodeErr != nil {
		return nil, providers.ProviderRedactError(decodeErr, secret)
	}

	switch req.ActionID {
	case "firstbase.list_inventory", "firstbase.list_catalog_skus":
		list, ok := payload.([]any)
		if !ok {
			return nil, contract.Errorf(contract.ErrProviderRequest, "Firstbase response must be an array.")
		}
		key := "inventory"
		if req.ActionID == "firstbase.list_catalog_skus" {
			key = "skus"
		}
		return map[string]any{key: list}, nil
	case "firstbase.get_inventory", "firstbase.get_catalog_sku":
		object, ok := payload.(map[string]any)
		if !ok {
			return nil, contract.Errorf(contract.ErrProviderRequest, "Firstbase response must be an object.")
		}
		key := "inventory"
		if req.ActionID == "firstbase.get_catalog_sku" {
			key = "sku"
		}
		return map[string]any{key: object}, nil
	default:
		page, ok := payload.(map[string]any)
		if !ok {
			return nil, contract.Errorf(contract.ErrProviderRequest, "Firstbase page response must be an object.")
		}
		data, ok := page["data"].([]any)
		if !ok {
			return nil, contract.Errorf(contract.ErrProviderRequest, "Firstbase page data must be an array.")
		}
		key := "brands"
		if req.ActionID == "firstbase.list_categories" {
			key = "categories"
		}
		return map[string]any{
			key:             data,
			"pageNumber":    firstbaseRequiredNumber(page, "pageNumber"),
			"size":          firstbaseRequiredNumber(page, "size"),
			"totalElements": firstbaseRequiredNumber(page, "totalElements"),
			"totalPages":    firstbaseRequiredNumber(page, "totalPages"),
		}, nil
	}
}

func firstbasePageRange(input map[string]any) error {
	if value, ok, err := providers.ProviderOptionalInt(input, "size"); err != nil || (ok && value < 1) {
		return contract.Errorf(contract.ErrInvalidInput, "size must be a positive integer.")
	}

	return nil
}

func firstbaseQuery(query url.Values, input map[string]any, keys []string) {
	for _, key := range keys {
		if value := input[key]; value != nil {
			query.Set(key, fmt.Sprint(value))
		}
	}
}

func firstbaseQueryArrays(query url.Values, input map[string]any, keys []string) {
	for _, key := range keys {
		if list, ok := input[key].([]any); ok {
			for _, item := range list {
				query.Add(key, providers.ProviderStringValue(item))
			}
		}
	}
}

func firstbaseRequiredNumber(page map[string]any, key string) float64 {
	value, _ := page[key].(float64)

	return value
}

func firstbaseErrorMessage(payload any) string {
	if text, ok := payload.(string); ok && strings.TrimSpace(text) != "" {
		return text
	}
	object, ok := payload.(map[string]any)
	if !ok {
		return ""
	}
	for _, key := range []string{"message", "detail"} {
		if text, ok := object[key].(string); ok && text != "" {
			return text
		}
	}
	if list, ok := object["errors"].([]any); ok {
		parts := make([]string, 0, len(list))
		for _, item := range list {
			if object, ok := item.(map[string]any); ok {
				if detail, ok := object["detail"].(string); ok && detail != "" {
					parts = append(parts, detail)
				}
			}
		}
		return strings.Join(parts, "; ")
	}

	return ""
}
