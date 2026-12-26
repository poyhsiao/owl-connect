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

const shipBobBaseURL = "https://api.shipbob.com/2026-01"

type shipBobExecutor struct {
	client  *http.Client
	baseURL string
}

func NewShipBobExecutor() *shipBobExecutor {
	return &shipBobExecutor{client: http.DefaultClient, baseURL: shipBobBaseURL}
}

func (e *shipBobExecutor) Execute(ctx context.Context, req contract.ExecuteRequest) (any, error) {
	auth, secret, err := providers.ResolveAPIKeySecret(req.Credentials, "ShipBob", providers.APIKeyHeader("Authorization", "Bearer "))
	if err != nil {
		return nil, err
	}
	input := req.Input
	if input == nil {
		input = map[string]any{}
	}
	query := url.Values{}
	var path string
	switch req.ActionID {
	case "ship_bob.list_channels":
		path = "/channel"
	case "ship_bob.list_inventory_levels":
		path = "/inventory-level"
		shipBobQuery(query, input, map[string]string{
			"searchBy": "SearchBy", "inventoryIds": "InventoryIds", "isActive": "IsActive",
			"isDigital": "IsDigital", "pageSize": "PageSize", "sortBy": "SortBy",
		})
	case "ship_bob.get_inventory_level":
		n, ok := providers.ProviderInteger(input["inventoryId"])
		if !ok || n <= 0 {
			return nil, contract.Errorf(contract.ErrInvalidInput, "inventoryId must be a positive integer.")
		}
		path = "/inventory-level/" + strconv.Itoa(n)
	case "ship_bob.list_products":
		path = "/product"
		shipBobQuery(query, input, map[string]string{
			"search": "Search", "barcode": "Barcode", "barcodes": "Barcodes", "categoryIds": "CategoryIds",
			"channelIds": "ChannelIds", "hasDigitalVariants": "HasDigitalVariants", "hasVariants": "HasVariants",
			"inventoryId": "InventoryId", "isInventorySyncEnabled": "IsInventorySyncEnabled",
			"lastUpdatedTimestamp": "LastUpdatedTimestamp", "name": "Name", "onHand": "OnHand",
			"productId": "ProductId", "productType": "ProductType", "sellerSku": "SellerSKU", "sku": "SKU",
			"variantId": "VariantId", "variantStatus": "VariantStatus", "pageSize": "PageSize",
			"sortBy": "SortBy", "sortOrder": "SortOrder",
		})
	case "ship_bob.list_locations":
		path = "/location"
		shipBobQuery(query, input, map[string]string{
			"includeInactive": "IncludeInactive", "receivingEnabled": "ReceivingEnabled", "accessGranted": "AccessGranted",
		})
	default:
		return nil, contract.Errorf(contract.ErrActionNotFound, "Action %s is not supported.", req.ActionID)
	}
	target := strings.TrimRight(e.baseURL, "/") + path
	if len(query) > 0 {
		target += "?" + query.Encode()
	}
	raw, status, err := providers.DoProviderCall(ctx, e.client, providers.ProviderCall{
		Method:  http.MethodGet,
		URL:     target,
		Headers: map[string]string{"Authorization": auth.HeaderValue, "accept": "application/json"},
	})
	if err != nil {
		return nil, providers.ProviderRedactError(err, secret)
	}
	payload, _ := providers.ProviderJSONValue(raw)
	if status < 200 || status >= 300 {
		return nil, providers.ProviderRedactError(shipBobStatusError(status, payload), secret)
	}
	out, err := shipBobResult(req.ActionID, payload)
	if err != nil {
		return nil, providers.ProviderRedactError(err, secret)
	}
	return out, nil
}

func shipBobQuery(query url.Values, input map[string]any, fields map[string]string) {
	for key, param := range fields {
		value, present := input[key]
		if !present || value == nil {
			continue
		}
		switch typed := value.(type) {
		case []any:
			parts := []string{}
			for _, item := range typed {
				parts = append(parts, providers.ProviderStringValue(item))
			}
			if len(parts) > 0 {
				query.Set(param, strings.Join(parts, ","))
			}
		case bool:
			query.Set(param, strconv.FormatBool(typed))
		default:
			text := providers.ProviderStringValue(value)
			if text != "" {
				query.Set(param, text)
			}
		}
	}
}

func shipBobStatusError(status int, payload any) error {
	message := providers.ProviderErrorMessage(payload)
	if status == http.StatusTooManyRequests {
		return &contract.RuntimeError{Code: "rate_limited", Status: http.StatusTooManyRequests, Message: message}
	}
	if status == http.StatusNotFound {
		return contract.Errorf(contract.ErrInvalidInput, "%s", message)
	}
	return providers.ProviderStatusError(status, message)
}

func shipBobResult(action string, payload any) (any, error) {
	invalid := contract.Errorf(contract.ErrProviderRequest, "ShipBob returned an invalid JSON payload.")
	switch action {
	case "ship_bob.list_channels":
		record, ok := payload.(map[string]any)
		if !ok {
			return nil, invalid
		}
		items, ok := record["items"].([]any)
		if !ok {
			return nil, invalid
		}
		channels := []any{}
		for _, item := range items {
			channel, ok := item.(map[string]any)
			if !ok {
				return nil, invalid
			}
			scopes := []string{}
			if list, ok := channel["scopes"].([]any); ok {
				for _, scope := range list {
					if text, ok := scope.(string); ok {
						scopes = append(scopes, text)
					}
				}
			}
			channels = append(channels, map[string]any{
				"id": channel["id"], "name": channel["name"], "applicationName": channel["application_name"],
				"scopes": scopes, "raw": channel,
			})
		}
		return map[string]any{"channels": channels}, nil
	case "ship_bob.list_locations":
		items, ok := payload.([]any)
		if !ok {
			return nil, invalid
		}
		locations := []any{}
		for _, item := range items {
			loc, ok := item.(map[string]any)
			if !ok {
				return nil, invalid
			}
			locations = append(locations, map[string]any{
				"id": loc["id"], "name": loc["name"], "abbreviation": loc["abbreviation"],
				"isActive": loc["is_active"], "accessGranted": loc["access_granted"],
				"isReceivingEnabled": loc["is_receiving_enabled"], "isShippingEnabled": loc["is_shipping_enabled"],
				"raw": loc,
			})
		}
		return map[string]any{"locations": locations}, nil
	case "ship_bob.get_inventory_level":
		record, ok := payload.(map[string]any)
		if !ok {
			return nil, invalid
		}
		return map[string]any{"item": shipBobInventory(record)}, nil
	}
	record, ok := payload.(map[string]any)
	if !ok {
		return nil, invalid
	}
	items, ok := record["items"].([]any)
	if !ok {
		return nil, invalid
	}
	outItems := []any{}
	for _, item := range items {
		entry, ok := item.(map[string]any)
		if !ok {
			return nil, invalid
		}
		if action == "ship_bob.list_inventory_levels" {
			entry = shipBobInventory(entry)
		}
		outItems = append(outItems, entry)
	}
	return map[string]any{
		"first": record["first"], "last": record["last"], "next": record["next"],
		"prev": record["prev"], "items": outItems,
	}, nil
}

func shipBobInventory(record map[string]any) map[string]any {
	return map[string]any{
		"inventoryId": record["inventory_id"], "name": record["name"], "sku": record["sku"],
		"totalAwaitingQuantity":         record["total_awaiting_quantity"],
		"totalBackorderedQuantity":      record["total_backordered_quantity"],
		"totalCommittedQuantity":        record["total_committed_quantity"],
		"totalExceptionQuantity":        record["total_exception_quantity"],
		"totalFulfillableQuantity":      record["total_fulfillable_quantity"],
		"totalInternalTransferQuantity": record["total_internal_transfer_quantity"],
		"totalOnHandQuantity":           record["total_on_hand_quantity"],
		"totalSellableQuantity":         record["total_sellable_quantity"],
		"raw":                           record,
	}
}
