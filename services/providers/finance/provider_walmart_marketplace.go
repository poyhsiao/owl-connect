package finance

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"net/http"
	"net/url"
	"strconv"
	"strings"

	"app/services/contract"
	"app/services/providers"
)

const (
	walmartMarketplaceAPIBaseURL = "https://marketplace.walmartapis.com"
	walmartMarketplaceService    = "Walmart Marketplace"
)

type walmartMarketplaceCredential struct {
	ClientID     string `json:"clientId"`
	ClientSecret string `json:"clientSecret"`
}

// walmartMarketplaceExecutor implements the Walmart Marketplace item, order,
// and inventory actions, the OAuth identity query, and the Marketplace proxy.
type walmartMarketplaceExecutor struct {
	client *http.Client
	apiURL string
}

func NewWalmartMarketplaceExecutor() *walmartMarketplaceExecutor {
	return &walmartMarketplaceExecutor{client: http.DefaultClient, apiURL: walmartMarketplaceAPIBaseURL}
}

func (e *walmartMarketplaceExecutor) Execute(ctx context.Context, req contract.ExecuteRequest) (any, error) {
	credential, err := readWalmartMarketplaceCredential(req.Credentials)
	if err != nil {
		return nil, err
	}

	switch req.ActionID {
	case "walmart_marketplace.list_items":
		query, err := walmartItemListQuery(req.Input)
		if err != nil {
			return nil, err
		}
		payload, err := e.request(ctx, credential, "/v3/items", http.MethodGet, "", query, nil, false)
		if err != nil {
			return nil, err
		}
		return walmartItemList(payload)
	case "walmart_marketplace.get_item":
		productID, err := providers.ProviderInputString(req.Input, "productId")
		if err != nil {
			return nil, err
		}
		query := url.Values{}
		if productIDType := strings.TrimSpace(providers.ProviderOptionalString(req.Input, "productIdType")); productIDType != "" {
			query.Set("productIdType", productIDType)
		}
		payload, err := e.request(ctx, credential, "/v3/items/"+url.PathEscape(productID), http.MethodGet, "", query, nil, false)
		if err != nil {
			return nil, err
		}
		item, err := walmartObject(payload, "item")
		return map[string]any{"item": item}, err
	case "walmart_marketplace.list_orders":
		cursor, query, err := walmartOrderListQuery(req.Input)
		if err != nil {
			return nil, err
		}
		payload, err := e.request(ctx, credential, "/v3/orders", http.MethodGet, cursor, query, nil, false)
		if err != nil {
			return nil, err
		}
		return walmartOrderList(payload)
	case "walmart_marketplace.get_order":
		purchaseOrderID, err := providers.ProviderInputString(req.Input, "purchaseOrderId")
		if err != nil {
			return nil, err
		}
		payload, err := e.request(ctx, credential, "/v3/orders/"+url.PathEscape(purchaseOrderID), http.MethodGet, "", nil, nil, false)
		if err != nil {
			return nil, err
		}
		order, err := walmartObject(payload, "order")
		if err != nil {
			return nil, err
		}
		if nested, ok := order["order"].(map[string]any); ok {
			order = nested
		}
		return map[string]any{"order": order}, nil
	case "walmart_marketplace.get_inventory":
		query, err := walmartInventoryQuery(req.Input)
		if err != nil {
			return nil, err
		}
		payload, err := e.request(ctx, credential, "/v3/inventory", http.MethodGet, "", query, nil, false)
		if err != nil {
			return nil, err
		}
		inventory, err := walmartObject(payload, "inventory")
		return map[string]any{"inventory": inventory}, err
	case "walmart_marketplace.update_inventory":
		query, err := walmartInventoryQuery(req.Input)
		if err != nil {
			return nil, err
		}
		amount, ok := req.Input["amount"].(float64)
		if !ok || amount < 0 || amount != float64(int64(amount)) {
			return nil, contract.Errorf(contract.ErrInvalidInput, "amount must be a non-negative integer.")
		}
		body := map[string]any{
			"sku":      query.Get("sku"),
			"quantity": map[string]any{"unit": "EACH", "amount": int64(amount)},
		}
		payload, err := e.request(ctx, credential, "/v3/inventory", http.MethodPut, "", query, body, false)
		if err != nil {
			return nil, err
		}
		inventory, err := walmartObject(payload, "inventory")
		return map[string]any{"inventory": inventory}, err
	default:
		return nil, contract.Errorf(contract.ErrActionNotFound, "Action %s is not supported.", req.ActionID)
	}
}

// QueryIdentity exchanges the client credentials; the client id is the only
// stable account identity Walmart exposes.
func (e *walmartMarketplaceExecutor) QueryIdentity(ctx context.Context, credential string) (string, error) {
	parsed, err := readWalmartMarketplaceCredential(credential)
	if err != nil {
		return "", err
	}
	if _, err := e.accessToken(ctx, parsed, true); err != nil {
		return "", err
	}

	return "walmart_marketplace:" + parsed.ClientID, nil
}

func readWalmartMarketplaceCredential(credentials string) (walmartMarketplaceCredential, error) {
	if strings.TrimSpace(credentials) == "" {
		return walmartMarketplaceCredential{}, contract.Errorf(contract.ErrCredentialInvalid, "The Walmart Marketplace Connection credential is required.")
	}
	var credential walmartMarketplaceCredential
	if err := json.Unmarshal([]byte(credentials), &credential); err != nil {
		return walmartMarketplaceCredential{}, contract.Errorf(contract.ErrCredentialInvalid, "The Walmart Marketplace Connection credential must be a JSON object.")
	}
	credential.ClientID = strings.TrimSpace(credential.ClientID)
	credential.ClientSecret = strings.TrimSpace(credential.ClientSecret)
	if credential.ClientID == "" || credential.ClientSecret == "" {
		return walmartMarketplaceCredential{}, contract.Errorf(contract.ErrCredentialInvalid, "The Walmart Marketplace Connection credential needs clientId and clientSecret.")
	}

	return credential, nil
}

func (e *walmartMarketplaceExecutor) accessToken(ctx context.Context, credential walmartMarketplaceCredential, validate bool) (string, error) {
	raw, status, err := providers.DoProviderCall(ctx, e.client, providers.ProviderCall{
		Method: http.MethodPost,
		URL:    e.apiURL + "/v3/token",
		Form:   url.Values{"grant_type": {"client_credentials"}},
		Headers: map[string]string{
			"accept":                "application/json",
			"authorization":         "Basic " + base64.StdEncoding.EncodeToString([]byte(credential.ClientID+":"+credential.ClientSecret)),
			"WM_QOS.CORRELATION_ID": providers.RandomUUID(),
			"WM_SVC.NAME":           walmartMarketplaceService,
		},
	})
	if err != nil {
		return "", err
	}
	payload, err := walmartPayload(raw)
	if err != nil {
		return "", err
	}
	if status < 200 || status >= 300 {
		return "", walmartError(status, payload, validate)
	}
	record, ok := payload.(map[string]any)
	if !ok {
		return "", contract.Errorf(contract.ErrProviderRequest, "walmart marketplace token response must be an object.")
	}
	token, _ := record["access_token"].(string)
	if token == "" {
		return "", contract.Errorf(contract.ErrProviderRequest, "walmart marketplace token response is missing access_token.")
	}

	return token, nil
}

func (e *walmartMarketplaceExecutor) request(ctx context.Context, credential walmartMarketplaceCredential, path, method, cursor string, query url.Values, body any, validate bool) (any, error) {
	token, err := e.accessToken(ctx, credential, validate)
	if err != nil {
		return nil, err
	}
	target := e.apiURL + path
	rawQuery := strings.TrimPrefix(cursor, "?")
	if len(query) > 0 {
		if rawQuery != "" {
			rawQuery += "&"
		}
		rawQuery += query.Encode()
	}
	if rawQuery != "" {
		target += "?" + rawQuery
	}
	raw, status, err := providers.DoProviderCall(ctx, e.client, providers.ProviderCall{
		Method: method,
		URL:    target,
		Body:   body,
		Headers: map[string]string{
			"accept":                "application/json",
			"content-type":          "application/json",
			"WM_SEC.ACCESS_TOKEN":   token,
			"WM_QOS.CORRELATION_ID": providers.RandomUUID(),
			"WM_SVC.NAME":           walmartMarketplaceService,
		},
	})
	if err != nil {
		return nil, err
	}
	payload, err := walmartPayload(raw)
	if err != nil {
		return nil, err
	}
	if status < 200 || status >= 300 {
		return nil, walmartError(status, payload, validate)
	}

	return payload, nil
}

// walmartPayload maps an empty body to {} and rejects non-JSON.
func walmartPayload(raw []byte) (any, error) {
	text := strings.TrimSpace(string(raw))
	if text == "" {
		return map[string]any{}, nil
	}
	var payload any
	if err := json.Unmarshal([]byte(text), &payload); err != nil {
		return nil, contract.Errorf(contract.ErrProviderRequest, "walmart marketplace returned non-JSON.")
	}

	return payload, nil
}

func walmartError(status int, payload any, validate bool) error {
	message := walmartErrorMessage(payload)
	if message == "" {
		message = "walmart marketplace request failed with HTTP " + strconv.Itoa(status) + "."
	}
	switch {
	case status == http.StatusUnauthorized || status == http.StatusForbidden:
		if validate {
			return contract.Errorf(contract.ErrCredentialInvalid, "%s", message)
		}
		return providers.ProviderStatusError(status, message)
	case status == http.StatusTooManyRequests:
		return &contract.RuntimeError{Code: "rate_limited", Status: http.StatusTooManyRequests, Message: message}
	case status == http.StatusBadRequest || status == http.StatusNotFound || status == http.StatusConflict:
		return contract.Errorf(contract.ErrInvalidInput, "%s", message)
	default:
		return contract.Errorf(contract.ErrProviderRequest, "%s", message)
	}
}

func walmartErrorMessage(payload any) string {
	record, _ := payload.(map[string]any)
	if record == nil {
		return ""
	}
	if errors, ok := record["errors"].([]any); ok {
		for _, item := range errors {
			entry, _ := item.(map[string]any)
			description, _ := entry["description"].(string)
			if description == "" {
				description, _ = entry["info"].(string)
			}
			if description == "" {
				description, _ = entry["message"].(string)
			}
			if description == "" {
				continue
			}
			context := strings.TrimSpace(strings.Join([]string{walmartStringValue(entry["code"]), walmartStringValue(entry["field"])}, " "))
			if context != "" {
				return context + ": " + description
			}
			return description
		}
	}
	for _, field := range []string{"message", "error_description"} {
		if text, ok := record[field].(string); ok && text != "" {
			return text
		}
	}
	if nested, ok := record["error"].(map[string]any); ok {
		if text, ok := nested["description"].(string); ok && text != "" {
			return text
		}
	}

	return ""
}

func walmartStringValue(value any) string {
	text, _ := value.(string)

	return text
}

func walmartItemListQuery(input map[string]any) (url.Values, error) {
	query := url.Values{}
	nextCursor := strings.TrimSpace(providers.ProviderOptionalString(input, "nextCursor"))
	if nextCursor != "" && input["offset"] != nil {
		return nil, contract.Errorf(contract.ErrInvalidInput, "nextCursor and offset are alternative Walmart item pagination modes.")
	}
	if nextCursor != "" {
		query.Set("nextCursor", nextCursor)
	}
	for field, name := range map[string]string{"offset": "offset", "limit": "limit"} {
		if number, ok, err := providers.ProviderOptionalInt(input, field); err != nil {
			return nil, err
		} else if ok {
			query.Set(name, strconv.Itoa(number))
		}
	}
	for field, name := range map[string]string{
		"sku": "sku", "gtin": "gtin", "lifecycleStatus": "lifecycleStatus", "publishedStatus": "publishedStatus",
	} {
		if value := strings.TrimSpace(providers.ProviderOptionalString(input, field)); value != "" {
			query.Set(name, value)
		}
	}

	return query, nil
}

func walmartOrderListQuery(input map[string]any) (string, url.Values, error) {
	cursor := strings.TrimSpace(providers.ProviderOptionalString(input, "nextCursor"))
	if cursor != "" {
		for name, value := range input {
			if name != "nextCursor" && value != nil {
				return "", nil, contract.Errorf(contract.ErrInvalidInput, "nextCursor cannot be combined with Walmart order filters or limit.")
			}
		}
		if !strings.HasPrefix(cursor, "?") {
			return "", nil, contract.Errorf(contract.ErrInvalidInput, "Walmart order nextCursor must be the query string returned by the previous response.")
		}
		return cursor, nil, nil
	}
	query := url.Values{}
	for field, name := range map[string]string{
		"createdStartDate": "createdStartDate", "createdEndDate": "createdEndDate",
		"lastModifiedStartDate": "lastModifiedStartDate", "lastModifiedEndDate": "lastModifiedEndDate",
		"status": "status", "sku": "sku", "customerOrderId": "customerOrderId", "purchaseOrderId": "purchaseOrderId",
	} {
		if value := strings.TrimSpace(providers.ProviderOptionalString(input, field)); value != "" {
			query.Set(name, value)
		}
	}
	if limit, ok, err := providers.ProviderOptionalInt(input, "limit"); err != nil {
		return "", nil, err
	} else if ok {
		query.Set("limit", strconv.Itoa(limit))
	}

	return "", query, nil
}

func walmartItemList(payload any) (map[string]any, error) {
	record, err := walmartObject(payload, "item list")
	if err != nil {
		return nil, err
	}
	rawItems := record["ItemResponse"]
	if rawItems == nil {
		rawItems = record["itemResponse"]
	}
	items, ok := rawItems.([]any)
	if !ok {
		return nil, contract.Errorf(contract.ErrProviderRequest, "walmart marketplace item list is missing ItemResponse.")
	}
	for _, item := range items {
		if _, ok := item.(map[string]any); !ok {
			return nil, contract.Errorf(contract.ErrProviderRequest, "walmart marketplace item list is missing ItemResponse.")
		}
	}
	out := map[string]any{"items": items, "totalItems": nil, "nextCursor": nil}
	if total, ok := record["totalItems"].(float64); ok {
		out["totalItems"] = total
	}
	if next, ok := record["nextCursor"].(string); ok {
		out["nextCursor"] = next
	}

	return out, nil
}

func walmartOrderList(payload any) (map[string]any, error) {
	record, err := walmartObject(payload, "order list")
	if err != nil {
		return nil, err
	}
	list, _ := record["list"].(map[string]any)
	elements, _ := list["elements"].(map[string]any)
	orders, ok := elements["order"].([]any)
	meta, metaOK := list["meta"].(map[string]any)
	if !ok || !metaOK {
		return nil, contract.Errorf(contract.ErrProviderRequest, "walmart marketplace order list is missing list.meta or list.elements.order.")
	}

	return map[string]any{"orders": orders, "meta": meta}, nil
}

func walmartInventoryQuery(input map[string]any) (url.Values, error) {
	query := url.Values{}
	sku, err := providers.ProviderInputString(input, "sku")
	if err != nil {
		return nil, err
	}
	query.Set("sku", sku)
	if shipNode := strings.TrimSpace(providers.ProviderOptionalString(input, "shipNode")); shipNode != "" {
		query.Set("shipNode", shipNode)
	}

	return query, nil
}

func walmartObject(payload any, label string) (map[string]any, error) {
	record, ok := payload.(map[string]any)
	if !ok {
		return nil, contract.Errorf(contract.ErrProviderRequest, "walmart marketplace returned invalid %s.", label)
	}

	return record, nil
}

// walmartMarketplaceProxy forwards caller requests to the Marketplace API with
// an OAuth token and the required Walmart headers, reusing the bounded proxy.
type walmartMarketplaceProxy struct {
	executor *walmartMarketplaceExecutor
	forward  *providers.HTTPProxyExecutor
}

func NewWalmartMarketplaceProxy() *walmartMarketplaceProxy {
	proxy := &walmartMarketplaceProxy{
		executor: NewWalmartMarketplaceExecutor(),
		forward:  &providers.HTTPProxyExecutor{MaxResponseBytes: contract.DefaultProxyMaxResponseBytes},
	}
	proxy.forward.Headers = func(apiKey string) map[string]string {
		return map[string]string{
			"WM_SEC.ACCESS_TOKEN":   apiKey,
			"WM_QOS.CORRELATION_ID": providers.RandomUUID(),
			"WM_SVC.NAME":           walmartMarketplaceService,
			"accept":                "application/json",
			"content-type":          "application/json",
		}
	}

	return proxy
}

func (p *walmartMarketplaceProxy) Proxy(ctx context.Context, req contract.ProxyRequest) (*contract.ProxyResponse, error) {
	credential, err := readWalmartMarketplaceCredential(req.Credentials)
	if err != nil {
		return nil, err
	}
	token, err := p.executor.accessToken(ctx, credential, false)
	if err != nil {
		return nil, err
	}
	forwarded, err := json.Marshal(map[string]string{"baseUrl": p.executor.apiURL, "apiKey": token})
	if err != nil {
		return nil, contract.Errorf(contract.ErrCredentialInvalid, "The Walmart Marketplace Connection credential is invalid.")
	}
	req.Credentials = string(forwarded)

	return p.forward.Proxy(ctx, req)
}
