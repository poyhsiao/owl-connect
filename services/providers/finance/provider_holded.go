package finance

import (
	"context"
	"net/http"
	"net/url"
	"strconv"
	"strings"

	"app/services/contract"
	"app/services/providers"
)

const holdedDefaultBaseURL = "https://api.holded.com/api/v2"

type holdedExecutor struct {
	client  *http.Client
	baseURL string
}

func NewHoldedExecutor() *holdedExecutor {
	return &holdedExecutor{client: http.DefaultClient, baseURL: holdedDefaultBaseURL}
}

func (e *holdedExecutor) Execute(ctx context.Context, req contract.ExecuteRequest) (any, error) {
	auth, secret, err := providers.ResolveAPIKeySecret(req.Credentials, "Holded", providers.APIKeyHeader("Authorization", "Bearer "))
	if err != nil {
		return nil, err
	}

	action := strings.TrimPrefix(req.ActionID, "holded.")
	method := http.MethodGet
	var path string
	query := url.Values{}
	var body any

	switch action {
	case "list_contacts", "list_products":
		if action == "list_contacts" {
			path = "/contacts"
			for key, input := range map[string]string{
				"phone": "phone", "mobile": "mobile", "email": "email",
				"code": "code", "custom_id": "customId", "cursor": "cursor",
			} {
				providers.SetQueryString(query, key, providers.ProviderOptionalString(req.Input, input))
			}
		} else {
			path = "/products"
			providers.SetQueryString(query, "cursor", providers.ProviderOptionalString(req.Input, "cursor"))
		}
		limit, hasLimit, err := providers.ProviderOptionalInt(req.Input, "limit")
		if err != nil {
			return nil, err
		}
		if hasLimit {
			query.Set("limit", strconv.Itoa(limit))
		}
	case "get_contact", "get_product":
		idField, resource := "contactId", "contacts"
		if action == "get_product" {
			idField, resource = "productId", "products"
		}
		id, err := providers.ProviderInputString(req.Input, idField)
		if err != nil {
			return nil, err
		}
		path = "/" + resource + "/" + providers.JSEncode(id)
	case "create_contact":
		method, path = http.MethodPost, "/contacts"
		name, err := providers.ProviderInputString(req.Input, "name")
		if err != nil {
			return nil, err
		}
		payload := map[string]any{"name": name}
		for key, input := range map[string]string{
			"email": "email", "phone": "phone", "mobile": "mobile",
			"code": "code", "custom_id": "customId", "type": "type",
		} {
			if value := providers.ProviderOptionalString(req.Input, input); value != "" {
				payload[key] = value
			}
		}
		body = payload
	default:
		return nil, contract.Errorf(contract.ErrActionNotFound, "Action %s is not supported.", req.ActionID)
	}

	target := strings.TrimRight(e.baseURL, "/") + path
	if encoded := query.Encode(); encoded != "" {
		target += "?" + encoded
	}
	payload, err := providers.APIKeyCall(ctx, e.client, "Holded", auth, secret, providers.ProviderCall{
		Method: method, URL: target, Body: body,
	})
	if err != nil {
		return nil, err
	}

	switch action {
	case "list_contacts", "list_products":
		items := holdedList(payload)
		key := "contacts"
		if action == "list_products" {
			key = "products"
		}
		normalized := make([]any, 0, len(items))
		for _, item := range items {
			if key == "contacts" {
				normalized = append(normalized, holdedNormalizeContact(item))
			} else {
				normalized = append(normalized, holdedNormalizeProduct(item))
			}
		}
		return map[string]any{
			key: normalized, "pagination": holdedPagination(payload), "raw": payload,
		}, nil
	case "get_contact", "create_contact":
		object := holdedObject(payload)
		return map[string]any{"contact": holdedNormalizeContact(object), "raw": payload}, nil
	default:
		object := holdedObject(payload)
		return map[string]any{"product": holdedNormalizeProduct(object), "raw": payload}, nil
	}
}

func holdedList(payload any) []map[string]any {
	if items, ok := payload.([]any); ok {
		return holdedObjects(items)
	}
	object, ok := payload.(map[string]any)
	if !ok {
		return nil
	}
	for _, key := range []string{"data", "items", "results", "contacts", "products"} {
		if items, ok := object[key].([]any); ok {
			return holdedObjects(items)
		}
	}

	return nil
}

func holdedObjects(items []any) []map[string]any {
	result := make([]map[string]any, 0, len(items))
	for _, item := range items {
		if object, ok := item.(map[string]any); ok {
			result = append(result, object)
		}
	}

	return result
}

func holdedObject(payload any) map[string]any {
	object, ok := payload.(map[string]any)
	if !ok {
		return nil
	}
	for _, key := range []string{"data", "contact", "product"} {
		if nested, ok := object[key].(map[string]any); ok {
			return nested
		}
	}

	return object
}

func holdedFirstString(record map[string]any, keys ...string) any {
	for _, key := range keys {
		if value, ok := record[key].(string); ok {
			return value
		}
	}

	return nil
}

func holdedFirstNumber(record map[string]any, keys ...string) any {
	for _, key := range keys {
		if value, ok := record[key].(float64); ok {
			return value
		}
	}

	return nil
}

func holdedNormalizeContact(record map[string]any) map[string]any {
	return map[string]any{
		"id":   holdedFirstString(record, "id", "_id", "uuid"),
		"name": holdedFirstString(record, "name"), "email": holdedFirstString(record, "email"),
		"phone": holdedFirstString(record, "phone"), "mobile": holdedFirstString(record, "mobile"),
		"code": holdedFirstString(record, "code"), "customId": holdedFirstString(record, "custom_id", "customId"),
		"type": holdedFirstString(record, "type"), "raw": record,
	}
}

func holdedNormalizeProduct(record map[string]any) map[string]any {
	return map[string]any{
		"id":          holdedFirstString(record, "id", "_id", "uuid"),
		"name":        holdedFirstString(record, "name"),
		"sku":         holdedFirstString(record, "sku", "SKU"),
		"description": holdedFirstString(record, "description"),
		"price":       holdedFirstNumber(record, "price"),
		"raw":         record,
	}
}

func holdedPagination(payload any) any {
	record, ok := payload.(map[string]any)
	if !ok {
		return nil
	}
	nested, found := record, false
	for _, key := range []string{"pagination", "page", "meta"} {
		if candidate, ok := record[key].(map[string]any); ok {
			nested, found = candidate, true
			break
		}
	}
	nextCursor := holdedFirstString(nested, "next_cursor", "nextCursor", "cursor_next")
	var hasMore any
	if value, exists := nested["has_more"]; exists {
		hasMore = value
	} else if value, exists := nested["hasMore"]; exists {
		hasMore = value
	}
	if nextCursor == nil && hasMore == nil && !found {
		return nil
	}

	return map[string]any{"nextCursor": nextCursor, "hasMore": hasMore, "raw": nested}
}
