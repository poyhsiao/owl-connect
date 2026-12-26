package finance

import (
	"context"
	"net/http"
	"strings"

	"app/services/contract"
	"app/services/providers"
)

const megaventoryAPIBaseURL = "https://api.megaventory.com/v2017a"

type megaventoryExecutor struct {
	client  *http.Client
	baseURL string
}

func NewMegaventoryExecutor() *megaventoryExecutor {
	return &megaventoryExecutor{client: http.DefaultClient, baseURL: megaventoryAPIBaseURL}
}

var megaventoryLists = map[string]struct{ path, responseKey, outputKey string }{
	"megaventory.list_products":            {"/Product/ProductGet", "mvProducts", "products"},
	"megaventory.list_supplier_clients":    {"/SupplierClient/SupplierClientGet", "mvSupplierClients", "supplierClients"},
	"megaventory.list_inventory_locations": {"/InventoryLocation/InventoryLocationGet", "mvInventoryLocations", "inventoryLocations"},
	"megaventory.list_document_types":      {"/DocumentType/DocumentTypeGet", "mvDocumentTypes", "documentTypes"},
	"megaventory.list_sales_orders":        {"/SalesOrder/SalesOrderGet", "mvSalesOrders", "salesOrders"},
	"megaventory.list_purchase_orders":     {"/PurchaseOrder/PurchaseOrderGet", "mvPurchaseOrders", "purchaseOrders"},
}

func (e *megaventoryExecutor) Execute(ctx context.Context, req contract.ExecuteRequest) (any, error) {
	if config, ok := megaventoryLists[req.ActionID]; ok {
		auth, secret, err := providers.ResolveAPIKeySecret(req.Credentials, "Megaventory", providers.APIKeyJSONBody("APIKEY"))
		if err != nil {
			return nil, err
		}
		body := map[string]any{auth.BodyName: auth.BodyValue}
		if _, ok := req.Input["filters"]; ok {
			filters, err := megaventoryFilters(req.Input["filters"])
			if err != nil {
				return nil, err
			}
			body["Filters"] = filters
		}
		if topN, ok, err := providers.ProviderOptionalInt(req.Input, "returnTopNRecords"); err != nil {
			return nil, err
		} else if ok {
			body["ReturnTopNRecords"] = topN
		}
		record, err := e.call(ctx, secret, config.path, body)
		if err != nil {
			return nil, err
		}
		responseStatus, err := megaventoryStatus(record)
		if err != nil {
			return nil, err
		}
		items, ok := record[config.responseKey].([]any)
		if !ok {
			return nil, contract.Errorf(contract.ErrProviderRequest, "Megaventory response omitted %s.", config.responseKey)
		}
		return map[string]any{config.outputKey: items, "responseStatus": responseStatus}, nil
	}

	switch req.ActionID {
	case "megaventory.upsert_product", "megaventory.upsert_sales_order", "megaventory.upsert_purchase_order":
	default:
		return nil, contract.Errorf(contract.ErrActionNotFound, "Action %s is not supported.", req.ActionID)
	}

	auth, secret, err := providers.ResolveAPIKeySecret(req.Credentials, "Megaventory", providers.APIKeyJSONBody("APIKEY"))
	if err != nil {
		return nil, err
	}
	if req.ActionID == "megaventory.upsert_product" {
		productSku, err := providers.ProviderInputString(req.Input, "productSku")
		if err != nil {
			return nil, err
		}
		productDescription, err := providers.ProviderInputString(req.Input, "productDescription")
		if err != nil {
			return nil, err
		}
		product := map[string]any{"ProductSKU": productSku, "ProductDescription": productDescription}
		for inputName, field := range map[string]string{
			"productType": "ProductType", "productVersion": "ProductVersion", "productEan": "ProductEAN",
			"unitOfMeasurement": "ProductUnitOfMeasurement", "comments": "ProductComments", "imageUrl": "ProductImageURL",
		} {
			if text := providers.ProviderOptionalString(req.Input, inputName); text != "" {
				product[field] = text
			}
		}
		for inputName, field := range map[string]string{"sellingPrice": "ProductSellingPrice", "purchasePrice": "ProductPurchasePrice"} {
			if value, ok := req.Input[inputName]; ok && value != nil {
				product[field] = value
			}
		}
		record, err := e.call(ctx, secret, "/Product/ProductUpdate", map[string]any{
			auth.BodyName: auth.BodyValue, "mvRecordAction": "InsertOrUpdateNonEmptyFields", "mvProduct": product,
		})
		if err != nil {
			return nil, err
		}
		responseStatus, err := megaventoryStatus(record)
		if err != nil {
			return nil, err
		}
		productOut, ok := record["mvProduct"].(map[string]any)
		if !ok {
			return nil, contract.Errorf(contract.ErrProviderRequest, "Megaventory response omitted mvProduct.")
		}
		return map[string]any{"product": productOut, "responseStatus": responseStatus}, nil
	}

	sales := req.ActionID == "megaventory.upsert_sales_order"
	prefix := "PurchaseOrder"
	if sales {
		prefix = "SalesOrder"
	}
	details, err := megaventoryOrderDetails(req.Input["details"], prefix)
	if err != nil {
		return nil, err
	}
	order := map[string]any{prefix + "Details": details}
	for _, field := range []string{"orderTypeId", "inventoryLocationId", "status", "orderNumber", "referenceNumber", "comments"} {
		if value, ok := req.Input[field]; ok && value != nil {
			order[prefix+megaventoryFieldName(field)] = value
		}
	}
	if sales {
		if value, ok, err := providers.ProviderOptionalInt(req.Input, "clientId"); err != nil {
			return nil, err
		} else if ok {
			order["SalesOrderClientID"] = value
		}
	} else {
		if value, ok, err := providers.ProviderOptionalInt(req.Input, "supplierId"); err != nil {
			return nil, err
		} else if ok {
			order["PurchaseOrderSupplierID"] = value
		}
	}
	if orderID, ok, err := providers.ProviderOptionalInt(req.Input, "orderId"); err != nil {
		return nil, err
	} else if ok {
		order[prefix+"Id"] = orderID
	}
	orderKey := "mvPurchaseOrder"
	if sales {
		orderKey = "mvSalesOrder"
	}
	record, err := e.call(ctx, secret, "/"+prefix+"/"+prefix+"Update", map[string]any{
		auth.BodyName: auth.BodyValue, "mvRecordAction": "InsertOrUpdateNonEmptyFields", orderKey: order,
	})
	if err != nil {
		return nil, err
	}
	responseStatus, err := megaventoryStatus(record)
	if err != nil {
		return nil, err
	}
	orderOut, ok := record[orderKey].(map[string]any)
	if !ok {
		return nil, contract.Errorf(contract.ErrProviderRequest, "Megaventory response omitted %s.", orderKey)
	}
	out := map[string]any{"order": orderOut, "responseStatus": responseStatus}
	if entityID, ok, err := providers.ProviderOptionalInt(record, "entityID"); err != nil {
		return nil, err
	} else if ok {
		out["entityId"] = entityID
	}
	if relatedID, ok, err := providers.ProviderOptionalInt(record, "relatedDocumentID"); err != nil {
		return nil, err
	} else if ok {
		out["relatedDocumentId"] = relatedID
	}
	return out, nil
}

func (e *megaventoryExecutor) call(ctx context.Context, secret, path string, body map[string]any) (map[string]any, error) {
	raw, status, err := providers.DoProviderCall(ctx, e.client, providers.ProviderCall{
		Method: http.MethodPost,
		URL:    strings.TrimRight(e.baseURL, "/") + path,
		Body:   body,
	})
	if err != nil {
		return nil, providers.ProviderRedactError(err, secret)
	}
	payload, err := providers.ProviderJSONValue(raw)
	if err != nil {
		return nil, providers.ProviderRedactError(providers.ProviderStatusError(status, err.Error()), secret)
	}
	record, ok := payload.(map[string]any)
	if !ok {
		return nil, providers.ProviderRedactError(providers.ProviderStatusError(status, "Megaventory response was not an object."), secret)
	}
	if status < 200 || status >= 300 {
		return nil, providers.ProviderRedactError(providers.ProviderStatusError(status, megaventoryErrorMessage(record)), secret)
	}
	responseStatus, ok := record["ResponseStatus"].(map[string]any)
	if !ok {
		return nil, contract.Errorf(contract.ErrProviderRequest, "Megaventory response omitted ResponseStatus.")
	}
	errorCode, _ := responseStatus["ErrorCode"].(string)
	if errorCode != "0" {
		return nil, providers.ProviderRedactError(providers.ProviderStatusError(status, megaventoryErrorMessage(record)), secret)
	}
	return record, nil
}

func megaventoryStatus(record map[string]any) (map[string]any, error) {
	status, ok := record["ResponseStatus"].(map[string]any)
	if !ok {
		return nil, contract.Errorf(contract.ErrProviderRequest, "Megaventory response omitted ResponseStatus.")
	}
	code, _ := status["ErrorCode"].(string)
	if code == "" {
		return nil, contract.Errorf(contract.ErrProviderRequest, "Megaventory response omitted ResponseStatus.ErrorCode.")
	}
	out := map[string]any{"ErrorCode": code}
	if message, ok := status["Message"].(string); ok {
		out["Message"] = message
	}
	return out, nil
}

func megaventoryErrorMessage(record map[string]any) string {
	status, _ := record["ResponseStatus"].(map[string]any)
	if message, ok := status["Message"].(string); ok && strings.TrimSpace(message) != "" {
		return message
	}
	return "Megaventory request failed."
}

func megaventoryFilters(value any) ([]any, error) {
	items, ok := value.([]any)
	if !ok {
		return nil, contract.Errorf(contract.ErrInvalidInput, "filters must be an array.")
	}
	result := make([]any, 0, len(items))
	for _, item := range items {
		filter, ok := item.(map[string]any)
		if !ok {
			return nil, contract.Errorf(contract.ErrInvalidInput, "filter must be an object.")
		}
		out := map[string]any{}
		for inputName, field := range map[string]string{
			"fieldName": "FieldName", "searchOperator": "SearchOperator", "andOr": "AndOr", "group": "Group",
		} {
			if text := providers.ProviderOptionalString(filter, inputName); text != "" {
				out[field] = text
			}
		}
		if searchValue, ok := filter["searchValue"]; ok && searchValue != nil {
			out["SearchValue"] = searchValue
		}
		result = append(result, out)
	}
	return result, nil
}

func megaventoryOrderDetails(value any, prefix string) ([]any, error) {
	items, ok := value.([]any)
	if !ok {
		return nil, contract.Errorf(contract.ErrInvalidInput, "details must be an array.")
	}
	result := make([]any, 0, len(items))
	for _, item := range items {
		row, ok := item.(map[string]any)
		if !ok {
			return nil, contract.Errorf(contract.ErrInvalidInput, "order detail must be an object.")
		}
		out := map[string]any{}
		for inputName, suffix := range map[string]string{
			"productSku": "RowProductSKU", "quantity": "RowQuantity",
			"unitPrice": "RowUnitPriceWithoutTaxOrDiscount", "taxId": "RowTaxID",
			"discountId": "RowDiscountID", "remarks": "RowRemarks",
		} {
			if fieldValue, ok := row[inputName]; ok && fieldValue != nil {
				out[prefix+suffix] = fieldValue
			}
		}
		result = append(result, out)
	}
	return result, nil
}

func megaventoryFieldName(inputName string) string {
	switch inputName {
	case "orderTypeId":
		return "TypeId"
	case "inventoryLocationId":
		return "InventoryLocationID"
	case "status":
		return "Status"
	case "orderNumber":
		return "No"
	case "referenceNumber":
		return "ReferenceNo"
	case "comments":
		return "Comments"
	default:
		return inputName
	}
}
