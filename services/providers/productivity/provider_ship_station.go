package productivity

import (
	"context"
	"net/http"
	"net/url"
	"strings"

	"app/services/contract"
	"app/services/providers"
)

const shipStationBaseURL = "https://api.shipstation.com"

type shipStationExecutor struct {
	client  *http.Client
	baseURL string
}

func NewShipStationExecutor() *shipStationExecutor {
	return &shipStationExecutor{client: http.DefaultClient, baseURL: shipStationBaseURL}
}

func (e *shipStationExecutor) Execute(ctx context.Context, req contract.ExecuteRequest) (any, error) {
	auth, secret, err := providers.ResolveAPIKeySecret(req.Credentials, "ShipStation", providers.APIKeyHeader("API-Key", ""))
	if err != nil {
		return nil, err
	}
	input := req.Input
	if input == nil {
		input = map[string]any{}
	}
	path := ""
	query := url.Values{}
	switch req.ActionID {
	case "ship_station.list_inventory_levels":
		path = "/v2/inventory"
		shipStationQuery(query, input, map[string]string{
			"sku": "sku", "inventoryWarehouseId": "inventory_warehouse_id",
			"inventoryLocationId": "inventory_location_id", "groupBy": "group_by", "limit": "limit",
		})
	case "ship_station.list_inventory_warehouses":
		path = "/v2/inventory_warehouses"
	case "ship_station.list_purchase_orders":
		path = "/v2/purchase_orders"
		shipStationQuery(query, input, map[string]string{
			"orderNumber": "order_number", "status": "status", "warehouseId": "warehouse_id",
			"referenceNumber": "reference_number", "createDateStart": "create_date_start",
			"cursor": "cursor", "pageSize": "page_size",
		})
	case "ship_station.get_purchase_order":
		id, err := providers.ProviderInputString(input, "purchaseOrderId")
		if err != nil {
			return nil, err
		}
		path = "/v2/purchase_orders/" + providers.JSEncode(id)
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
		Headers: map[string]string{"API-Key": auth.HeaderValue, "Accept": "application/json"},
	})
	if err != nil {
		return nil, providers.ProviderRedactError(err, secret)
	}
	payload, _ := providers.ProviderJSONValue(raw)
	if status < 200 || status >= 300 {
		return nil, providers.ProviderRedactError(shipStationStatusError(status, payload), secret)
	}
	out, err := shipStationResult(req.ActionID, payload)
	if err != nil {
		return nil, providers.ProviderRedactError(err, secret)
	}
	return out, nil
}

func shipStationQuery(query url.Values, input map[string]any, fields map[string]string) {
	for key, param := range fields {
		if value, present := input[key]; present && value != nil {
			if text := providers.ProviderStringValue(value); text != "" {
				query.Set(param, text)
			}
		}
	}
}

func shipStationStatusError(status int, payload any) error {
	message := providers.ProviderErrorMessage(payload)
	if record, ok := payload.(map[string]any); ok {
		if errors, ok := record["errors"].([]any); ok && len(errors) > 0 {
			if first, ok := errors[0].(map[string]any); ok {
				if text := providers.ProviderStringValue(first["message"]); text != "" {
					message = text
				} else if text := providers.ProviderStringValue(first["error"]); text != "" {
					message = text
				}
			}
		}
	}
	if status == http.StatusBadRequest || status == http.StatusNotFound || status == http.StatusUnprocessableEntity {
		return contract.Errorf(contract.ErrInvalidInput, "%s", message)
	}
	if status == http.StatusTooManyRequests {
		return &contract.RuntimeError{Code: "rate_limited", Status: http.StatusTooManyRequests, Message: message}
	}
	return providers.ProviderStatusError(status, message)
}

func shipStationArray(record map[string]any, keys ...string) ([]any, bool) {
	for _, key := range keys {
		if list, ok := record[key].([]any); ok {
			return list, true
		}
	}
	return nil, false
}

func shipStationResult(action string, payload any) (any, error) {
	invalid := contract.Errorf(contract.ErrProviderRequest, "ShipStation returned an invalid JSON payload.")
	record, ok := payload.(map[string]any)
	if !ok {
		return nil, invalid
	}
	switch action {
	case "ship_station.get_purchase_order":
		return map[string]any{"purchaseOrder": record}, nil
	case "ship_station.list_inventory_levels":
		list, ok := shipStationArray(record, "inventory")
		if !ok {
			return nil, invalid
		}
		return map[string]any{"inventory": list, "raw": record}, nil
	case "ship_station.list_inventory_warehouses":
		list, ok := shipStationArray(record, "inventory_warehouses", "inventoryWarehouses", "warehouses")
		if !ok {
			return nil, invalid
		}
		return map[string]any{"inventoryWarehouses": list, "raw": record}, nil
	}
	list, ok := shipStationArray(record, "purchase_orders")
	if !ok {
		return nil, invalid
	}
	links, _ := record["links"].(map[string]any)
	var nextCursor any
	if links != nil {
		if next, ok := links["next"].(map[string]any); ok {
			if href, ok := next["href"].(string); ok && href != "" {
				if parsed, err := url.Parse(href); err == nil {
					if cursor := parsed.Query().Get("cursor"); cursor != "" {
						nextCursor = cursor
					}
				}
			}
		}
	}
	return map[string]any{
		"purchaseOrders": list, "total": record["total"], "links": links,
		"nextCursor": nextCursor, "raw": record,
	}, nil
}
