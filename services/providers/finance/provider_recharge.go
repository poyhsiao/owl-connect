package finance

import (
	"context"
	"net/http"
	"net/url"
	"strings"

	"app/services/contract"
	"app/services/providers"
)

const (
	rechargeAPIBaseURL = "https://api.rechargeapps.com"
	rechargeAPIVersion = "2021-11"
)

type rechargeExecutor struct {
	client  *http.Client
	baseURL string
}

func NewRechargeExecutor() *rechargeExecutor {
	return &rechargeExecutor{client: http.DefaultClient, baseURL: rechargeAPIBaseURL}
}

type rechargeResource struct {
	path     string
	singular string
	plural   string
}

var rechargeResources = map[string]rechargeResource{
	"customers":     {path: "/customers", singular: "customer", plural: "customers"},
	"subscriptions": {path: "/subscriptions", singular: "subscription", plural: "subscriptions"},
	"orders":        {path: "/orders", singular: "order", plural: "orders"},
	"charges":       {path: "/charges", singular: "charge", plural: "charges"},
	"products":      {path: "/products", singular: "product", plural: "products"},
}

var rechargeQueryKeys = map[string]string{
	"limit": "limit", "cursor": "cursor", "sortBy": "sort_by",
	"createdAtMin": "created_at_min", "createdAtMax": "created_at_max",
	"updatedAtMin": "updated_at_min", "updatedAtMax": "updated_at_max",
	"addressId": "address_id", "chargeId": "charge_id", "collectionId": "collection_id",
	"customerId": "customer_id", "discountCode": "discount_code", "discountId": "discount_id",
	"email": "email", "externalOrderId": "external_order_id", "externalProductId": "external_product_id",
	"processedAtMin": "processed_at_min", "processedAtMax": "processed_at_max",
	"productTitle": "product_title", "purchaseItemId": "purchase_item_id",
	"scheduledAt": "scheduled_at", "scheduledAtMin": "scheduled_at_min", "scheduledAtMax": "scheduled_at_max",
	"status": "status", "title": "title",
}

func (e *rechargeExecutor) Execute(ctx context.Context, req contract.ExecuteRequest) (any, error) {
	auth, secret, err := providers.ResolveAPIKeySecret(req.Credentials, "Recharge", providers.APIKeyHeader("X-Recharge-Access-Token", ""))
	if err != nil {
		return nil, err
	}
	input := req.Input
	if input == nil {
		input = map[string]any{}
	}
	var resourceName, mode string
	if strings.HasPrefix(req.ActionID, "recharge.list_") {
		resourceName, mode = strings.TrimPrefix(req.ActionID, "recharge.list_"), "list"
	} else if strings.HasPrefix(req.ActionID, "recharge.get_") {
		resourceName, mode = strings.TrimPrefix(req.ActionID, "recharge.get_")+"s", "get"
	} else {
		return nil, contract.Errorf(contract.ErrActionNotFound, "Action %s is not supported.", req.ActionID)
	}
	spec, ok := rechargeResources[resourceName]
	if !ok {
		return nil, contract.Errorf(contract.ErrActionNotFound, "Action %s is not supported.", req.ActionID)
	}
	path := spec.path
	query := url.Values{}
	if value, ok := input["include"].([]any); ok {
		items := make([]string, 0, len(value))
		for _, item := range value {
			items = append(items, providers.ProviderStringValue(item))
		}
		query.Set("include", strings.Join(items, ","))
	}
	if mode == "list" {
		for inputKey, queryKey := range rechargeQueryKeys {
			if value, ok := input[inputKey]; ok && value != nil {
				query.Set(queryKey, providers.ProviderStringValue(value))
			}
		}
		if value, ok := input["ids"].([]any); ok {
			items := make([]string, 0, len(value))
			for _, item := range value {
				items = append(items, providers.ProviderStringValue(item))
			}
			query.Set("ids", strings.Join(items, ","))
		}
	} else {
		id, err := providers.ProviderInputString(input, "id")
		if err != nil {
			return nil, err
		}
		path += "/" + providers.JSEncode(strings.TrimSpace(id))
	}
	target := e.baseURL + path
	if len(query) > 0 {
		target += "?" + query.Encode()
	}
	raw, status, err := providers.DoProviderCall(ctx, e.client, providers.ProviderCall{
		Method: http.MethodGet,
		URL:    target,
		Headers: map[string]string{
			auth.HeaderName:      auth.HeaderValue,
			"x-recharge-version": rechargeAPIVersion,
		},
	})
	if err != nil {
		return nil, providers.ProviderRedactAll(err, secret)
	}
	payload, parseErr := providers.ProviderJSONValue(raw)
	if status < 200 || status >= 300 {
		return nil, providers.ProviderRedactError(providers.ProviderUpstreamError(raw, status, secret, "Recharge"), secret)
	}
	if parseErr != nil {
		return nil, providers.ProviderRedactError(parseErr, secret)
	}
	record, ok := payload.(map[string]any)
	if !ok {
		return nil, contract.Errorf(contract.ErrProviderRequest, "Recharge returned an invalid payload.")
	}
	if mode == "list" {
		items, ok := record[spec.plural].([]any)
		if !ok {
			return nil, contract.Errorf(contract.ErrProviderRequest, "Recharge %s response is missing items.", spec.plural)
		}
		return map[string]any{
			spec.plural:      items,
			"nextCursor":     providers.ProviderNullableString(record["next_cursor"]),
			"previousCursor": providers.ProviderNullableString(record["previous_cursor"]),
			"raw":            record,
		}, nil
	}
	object, ok := record[spec.singular].(map[string]any)
	if !ok {
		return nil, contract.Errorf(contract.ErrProviderRequest, "Recharge %s response is missing data.", spec.singular)
	}

	return map[string]any{spec.singular: object, "raw": record}, nil
}
