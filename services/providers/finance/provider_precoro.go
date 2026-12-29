package finance

import (
	"context"
	"encoding/json"
	"net/http"
	"net/url"
	"strings"

	"app/services/contract"
	"app/services/providers"
)

const (
	precoroInternationalBaseURL = "https://api.precoro.com"
	precoroUSBaseURL            = "https://api.precoro.us"
)

type precoroExecutor struct {
	client  *http.Client
	baseURL string
}

func NewPrecoroExecutor() *precoroExecutor {
	return &precoroExecutor{client: http.DefaultClient, baseURL: precoroInternationalBaseURL}
}

func (e *precoroExecutor) Execute(ctx context.Context, req contract.ExecuteRequest) (any, error) {
	apiKey, err := providers.ParseAPIKeyCredential(req.Credentials, "Precoro")
	if err != nil {
		return nil, err
	}
	var extra struct {
		Email  string `json:"email"`
		Region string `json:"region"`
	}
	if err := json.Unmarshal([]byte(req.Credentials), &extra); err != nil || strings.TrimSpace(extra.Email) == "" {
		return nil, contract.Errorf(contract.ErrCredentialInvalid, "The Precoro Connection credential needs an email.")
	}
	email := strings.TrimSpace(extra.Email)
	baseURL := e.baseURL
	if strings.EqualFold(strings.TrimSpace(extra.Region), "us") {
		baseURL = precoroUSBaseURL
	}

	var path string
	query := url.Values{}
	isList := false
	switch req.ActionID {
	case "precoro.list_purchase_orders":
		path, isList = "/purchaseorders", true
		precoroCommonFilters(query, req.Input)
		for _, key := range []string{"approvalLeftDate", "approvalRightDate"} {
			if value := providers.ProviderOptionalString(req.Input, key); value != "" {
				query.Set(key, value)
			}
		}
		precoroRepeatedQuery(query, "status[]", req.Input["statuses"])
		precoroRepeatedQuery(query, "logicType[]", req.Input["logicTypes"])
	case "precoro.get_purchase_order":
		id, err := providers.ProviderInputString(req.Input, "idn")
		if err != nil {
			return nil, err
		}
		path = "/purchaseorders/" + providers.JSEncode(id)
	case "precoro.list_suppliers":
		path, isList = "/suppliers", true
		precoroCommonFilters(query, req.Input)
	case "precoro.get_supplier":
		id, err := precoroIDString(req.Input["id"])
		if err != nil {
			return nil, err
		}
		path = "/suppliers/" + providers.JSEncode(id)
	case "precoro.list_items":
		path, isList = "/items", true
		precoroCommonFilters(query, req.Input)
	case "precoro.get_item":
		id, err := precoroIDString(req.Input["id"])
		if err != nil {
			return nil, err
		}
		path = "/items/" + providers.JSEncode(id)
	case "precoro.list_users":
		path, isList = "/users", true
	case "precoro.list_warehouses":
		path, isList = "/warehouses", true
	default:
		return nil, contract.Errorf(contract.ErrActionNotFound, "Action %s is not supported.", req.ActionID)
	}
	target := baseURL + path
	if len(query) > 0 {
		target += "?" + query.Encode()
	}
	call := providers.ProviderCall{
		Method: http.MethodGet, URL: target,
		Headers: map[string]string{"x-auth-token": apiKey, "email": email, "accept": "application/json", "user-agent": providers.ProviderUserAgent},
	}
	raw, _, err := providers.ProviderRESTCall(ctx, e.client, call, "Precoro", apiKey, false)
	if err != nil {
		return nil, providers.ProviderRedactAll(err, apiKey, email)
	}
	value, err := providers.ProviderJSONValue(raw)
	if err != nil {
		return nil, providers.ProviderRedactAll(err, apiKey, email)
	}
	record, ok := value.(map[string]any)
	if !ok {
		return nil, providers.ProviderStatusError(http.StatusBadGateway, "Precoro response is invalid")
	}
	if !isList {
		key := "purchaseOrder"
		if strings.HasPrefix(path, "/suppliers/") {
			key = "supplier"
		} else if strings.HasPrefix(path, "/items/") {
			key = "item"
		}
		return map[string]any{key: record, "raw": record}, nil
	}
	items := []any{}
	if data, ok := record["data"].([]any); ok {
		items = data
	}
	pagination := map[string]any{}
	if meta, ok := record["meta"].(map[string]any); ok {
		if page, ok := meta["pagination"].(map[string]any); ok {
			pagination = page
		}
	}
	return map[string]any{"data": items, "pagination": pagination, "raw": record}, nil
}

func precoroCommonFilters(query url.Values, input map[string]any) {
	for _, key := range []string{"modifiedSince", "per_page", "page"} {
		if value := providers.ProviderQueryString(input[key]); value != "" {
			query.Set(key, value)
		}
	}
	precoroRepeatedQuery(query, "external_id[]", input["externalIds"])
}

func precoroRepeatedQuery(query url.Values, key string, value any) {
	if items, ok := value.([]any); ok {
		for _, item := range items {
			query.Add(key, providers.ProviderQueryString(item))
		}
	}
}

func precoroIDString(value any) (string, error) {
	text := providers.ProviderQueryString(value)
	if text == "" {
		return "", contract.Errorf(contract.ErrInvalidInput, "id is required.")
	}
	return text, nil
}
