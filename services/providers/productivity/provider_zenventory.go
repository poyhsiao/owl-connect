package productivity

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"net/http"
	"net/url"
	"strings"

	"app/services/contract"
	"app/services/providers"
)

const zenventoryAPIBaseURL = "https://app.zenventory.com/rest"

type ZenventoryRoute struct {
	Method        string
	Path          string
	PathKeys      []string
	PathMap       map[string]string
	Query         []string
	QueryMap      map[string]string
	FixedQuery    map[string]string
	Body          []string
	BodyMap       map[string]string
	FixedBody     map[string]any
	BodyObject    string
	ExtraRequired []string
	OutputKey     string
	QueryJSON     []string
	QueryCSV      []string
	BodyCSV       []string
}

var zenventoryRequiredFields = map[string][]string{
	"zenventory.create_item": []string{"sku"},
	"zenventory.get_item":    []string{"id"},
	"zenventory.list_items":  nil,
	"zenventory.update_item": []string{"id", "sku"},
}

var zenventoryRoutes = map[string]ZenventoryRoute{
	"zenventory.create_item": {
		Method: "POST",
		Path:   "/items",
		Body:   []string{"active", "assembly", "assignToAllWarehouses", "assignToWarehouse", "baseUom", "category", "clientId", "clientName", "defaultEconOrder", "description", "kit", "leadTime", "nonInventory", "notes", "orderLimit", "perishable", "price", "reorderLevel", "rrp", "safetyStock", "serialized", "sku", "storageHeight", "storageLength", "storageWidth", "trackLot", "unitCost", "upc", "userField1", "userField2", "userField3", "userField4", "userField5", "userField6", "warehouseId", "warehouseName", "weight"},
	},
	"zenventory.get_item": {
		Method:   "GET",
		Path:     "/items/{id}",
		PathKeys: []string{"id"},
		Query:    []string{"includeUnits", "includeBom"},
	},
	"zenventory.list_items": {
		Method: "GET",
		Path:   "/items",
		Query:  []string{"active", "assembly", "assignToAllWarehouses", "assignToWarehouse", "baseUom", "category", "clientId", "clientName", "defaultEconOrder", "description", "kit", "leadTime", "nonInventory", "notes", "orderLimit", "perishable", "price", "reorderLevel", "rrp", "safetyStock", "serialized", "sku", "storageHeight", "storageLength", "storageWidth", "trackLot", "unitCost", "upc", "userField1", "userField2", "userField3", "userField4", "userField5", "userField6", "warehouseId", "warehouseName", "weight"},
	},
	"zenventory.update_item": {
		Method:   "PUT",
		Path:     "/items/{id}",
		PathKeys: []string{"id"},
		Body:     []string{"active", "assembly", "assignToAllWarehouses", "assignToWarehouse", "baseUom", "category", "clientId", "clientName", "defaultEconOrder", "description", "kit", "leadTime", "nonInventory", "notes", "orderLimit", "perishable", "price", "reorderLevel", "rrp", "safetyStock", "serialized", "sku", "storageHeight", "storageLength", "storageWidth", "trackLot", "unitCost", "upc", "userField1", "userField2", "userField3", "userField4", "userField5", "userField6", "warehouseId", "warehouseName", "weight"},
	},
}

type ZenventoryExecutor struct {
	client  *http.Client
	baseURL string
}

func NewZenventoryExecutor() *ZenventoryExecutor {
	return &ZenventoryExecutor{client: http.DefaultClient, baseURL: zenventoryAPIBaseURL}
}

func (e *ZenventoryExecutor) Execute(ctx context.Context, req contract.ExecuteRequest) (any, error) {
	route, ok := zenventoryRoutes[req.ActionID]
	if !ok {
		return nil, contract.Errorf(contract.ErrActionNotFound, "Action %s is not supported.", req.ActionID)
	}
	secret, err := providers.ProviderAPIKey(req.Credentials, "zenventory", true)
	if err != nil {
		return nil, err
	}

	var credential struct {
		APIKey string            `json:"apiKey"`
		Values map[string]string `json:"values"`
	}
	if err := json.Unmarshal([]byte(req.Credentials), &credential); err != nil {
		return nil, contract.Errorf(contract.ErrCredentialInvalid, "The Zenventory Connection credential must be JSON.")
	}
	apiSecret := strings.TrimSpace(credential.Values["apiSecret"])
	if apiSecret == "" {
		return nil, contract.Errorf(contract.ErrCredentialInvalid, "The Zenventory Connection credential needs an apiSecret.")
	}
	basicAuth := "Basic " + base64.StdEncoding.EncodeToString([]byte(secret+":"+apiSecret))

	input := req.Input
	if input == nil {
		input = map[string]any{}
	}
	for _, field := range zenventoryRequiredFields[req.ActionID] {
		if err := zenventoryRequireField(input, field); err != nil {
			return nil, err
		}
	}
	for _, field := range route.ExtraRequired {
		if err := zenventoryRequireField(input, field); err != nil {
			return nil, err
		}
	}

	path := route.Path

	for _, key := range route.PathKeys {
		value, err := zenventoryPathValue(input, key)
		if err != nil {
			return nil, err
		}
		path = strings.ReplaceAll(path, "{"+key+"}", value)
	}
	for segment, key := range route.PathMap {
		value, err := zenventoryPathValue(input, key)
		if err != nil {
			return nil, err
		}
		path = strings.ReplaceAll(path, "{"+segment+"}", value)
	}
	query := url.Values{}
	for key, value := range route.FixedQuery {
		query.Set(key, value)
	}
	for _, key := range route.Query {
		if value, ok := input[key]; ok && value != nil {
			query.Set(key, providers.ProviderStringValue(value))
		}
	}
	for key, field := range route.QueryMap {
		if value, ok := input[field]; ok && value != nil {
			query.Set(key, providers.ProviderStringValue(value))
		}
	}
	for _, key := range route.QueryJSON {
		if value, ok := input[key]; ok && value != nil {
			encoded, err := json.Marshal(value)
			if err != nil {
				return nil, contract.Errorf(contract.ErrInvalidInput, "%s must be JSON-serializable.", key)
			}
			query.Set(key, string(encoded))
		}
	}

	for _, key := range route.QueryCSV {
		if value, ok := input[key]; ok && value != nil {
			if items, ok := value.([]any); ok {
				parts := make([]string, 0, len(items))
				for _, item := range items {
					parts = append(parts, providers.ProviderStringValue(item))
				}
				query.Set(key, strings.Join(parts, ","))
			} else {
				query.Set(key, providers.ProviderStringValue(value))
			}
		}
	}

	target := strings.TrimRight(e.baseURL, "/") + path
	if len(query) > 0 {
		target += "?" + query.Encode()
	}
	method := route.Method
	if method == "" {
		method = http.MethodGet
	}
	headers := map[string]string{"accept": "application/json", "authorization": basicAuth, "content-type": "application/json"}

	body, err := zenventoryBuildBody(input, route, secret)
	if err != nil {
		return nil, providers.ProviderRedactError(err, secret)
	}

	if body != nil {
		headers["content-type"] = "application/json"
	}
	raw, status, err := providers.DoProviderCall(ctx, e.client, providers.ProviderCall{
		Method: method, URL: target, Headers: headers, Body: body,
	})
	if err != nil {
		return nil, providers.ProviderRedactError(err, secret)
	}
	payload, parseErr := providers.ProviderJSONValue(raw)
	if status < 200 || status >= 300 {
		return nil, providers.ProviderRedactError(providers.ProviderStatusError(status, providers.ProviderJSONErrorMessage(raw, "message", "error")), secret)
	}
	if parseErr != nil {
		if len(strings.TrimSpace(string(raw))) == 0 {
			return map[string]any{}, nil
		}
		return nil, providers.ProviderRedactError(contract.Errorf(contract.ErrProviderRequest, "zenventory"+" returned invalid JSON."), secret)
	}
	if route.OutputKey != "" {
		record, ok := payload.(map[string]any)
		if !ok {
			return nil, providers.ProviderRedactError(providers.ProviderStatusError(http.StatusBadGateway, "zenventory"+" returned invalid JSON."), secret)
		}
		payload = record[route.OutputKey]
	}

	return payload, nil
}

func zenventoryBuildBody(input map[string]any, route ZenventoryRoute, secret string) (any, error) {
	var payload map[string]any
	if route.BodyObject != "" {
		value, ok := input[route.BodyObject].(map[string]any)
		if !ok {
			return nil, contract.Errorf(contract.ErrInvalidInput, "%s must be an object.", route.BodyObject)
		}
		payload = map[string]any{}
		for k, v := range value {
			payload[k] = v
		}
	} else {
		payload = map[string]any{}
	}
	for key, value := range route.FixedBody {
		payload[key] = value
	}
	for _, key := range route.Body {
		if value, ok := input[key]; ok && value != nil {
			payload[key] = value
		}
	}
	for key, field := range route.BodyMap {
		if value, ok := input[field]; ok && value != nil {
			payload[key] = value
		}
	}
	for _, key := range route.BodyCSV {
		if value, ok := payload[key].([]any); ok {
			parts := make([]string, 0, len(value))
			for _, item := range value {
				parts = append(parts, providers.ProviderStringValue(item))
			}
			payload[key] = strings.Join(parts, ",")
		}
	}

	if len(payload) == 0 {
		return nil, nil
	}
	return payload, nil
}

func zenventoryRequireField(input map[string]any, name string) error {
	value, ok := input[name]
	if !ok || value == nil {
		return contract.Errorf(contract.ErrInvalidInput, "%s is required.", name)
	}
	switch typed := value.(type) {
	case string:
		if strings.TrimSpace(typed) == "" {
			return contract.Errorf(contract.ErrInvalidInput, "%s is required.", name)
		}
	case []any:
		if len(typed) == 0 {
			return contract.Errorf(contract.ErrInvalidInput, "%s must not be empty.", name)
		}
	case map[string]any:
		if len(typed) == 0 {
			return contract.Errorf(contract.ErrInvalidInput, "%s must not be empty.", name)
		}
	}
	return nil
}

func zenventoryPathValue(input map[string]any, name string) (string, error) {
	if err := zenventoryRequireField(input, name); err != nil {
		return "", err
	}
	return strings.ReplaceAll(url.QueryEscape(providers.ProviderStringValue(input[name])), "+", "%20"), nil
}

func zenventoryStatusError(status int, message string) error {
	if status == http.StatusTooManyRequests {
		return &contract.RuntimeError{Code: "rate_limited", Status: status, Message: message}
	}
	if status == http.StatusBadRequest || status == http.StatusNotFound || status == http.StatusConflict || status == http.StatusUnprocessableEntity {
		return contract.Errorf(contract.ErrInvalidInput, "%s", message)
	}
	return providers.ProviderStatusError(status, message)
}
