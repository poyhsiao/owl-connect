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

const loopReturnsDefaultBaseURL = "https://api.loopreturns.com/api/v1"

// loopReturnsExecutor implements Loop Returns destination and return actions.
type loopReturnsExecutor struct {
	client  *http.Client
	baseURL string
}

func NewLoopReturnsExecutor() *loopReturnsExecutor {
	return &loopReturnsExecutor{client: http.DefaultClient, baseURL: loopReturnsDefaultBaseURL}
}

func (e *loopReturnsExecutor) Execute(ctx context.Context, req contract.ExecuteRequest) (any, error) {
	auth, secret, err := providers.ResolveAPIKeySecret(req.Credentials, "Loop Returns", providers.APIKeyHeader("X-Authorization", ""))
	if err != nil {
		return nil, err
	}

	path, query, notFoundAsInvalidInput, err := loopReturnsRequestSpec(req.ActionID, req.Input)
	if err != nil {
		return nil, err
	}
	target := e.baseURL + path
	if len(query) > 0 {
		target += "?" + query.Encode()
	}
	raw, status, err := providers.DoProviderCall(ctx, e.client, providers.ProviderCall{
		Method:  http.MethodGet,
		URL:     target,
		Headers: map[string]string{auth.HeaderName: auth.HeaderValue},
	})
	if err != nil {
		return nil, providers.ProviderRedactError(err, secret)
	}
	if status < 200 || status >= 300 {
		if status == http.StatusNotFound && notFoundAsInvalidInput {
			return nil, providers.ProviderRedactError(contract.Errorf(contract.ErrInvalidInput, "%s", loopReturnsErrorMessage(raw, status)), secret)
		}
		return nil, providers.ProviderRedactError(providers.ProviderStatusError(status, loopReturnsErrorMessage(raw, status)), secret)
	}

	return loopReturnsShapeResponse(req.ActionID, raw)
}

func loopReturnsRequestSpec(action string, input map[string]any) (string, url.Values, bool, error) {
	query := url.Values{}
	switch action {
	case "loop_returns.list_returns":
		for _, key := range []string{"from", "to", "filter", "state", "cursor"} {
			if text := providers.ProviderOptionalString(input, key); text != "" {
				query.Set(key, text)
			}
		}
		if filter := providers.ProviderOptionalString(input, "filter"); filter != "" && filter != "created_at" && filter != "updated_at" {
			return "", nil, false, contract.Errorf(contract.ErrInvalidInput, "filter must be created_at or updated_at.")
		}
		if state := providers.ProviderOptionalString(input, "state"); state != "" {
			switch state {
			case "open", "closed", "cancelled", "expired", "review":
			default:
				return "", nil, false, contract.Errorf(contract.ErrInvalidInput, "state is invalid.")
			}
		}
		pageSize, ok, err := providers.ProviderOptionalInt(input, "pageSize")
		if err != nil || (ok && pageSize <= 0) {
			return "", nil, false, contract.Errorf(contract.ErrInvalidInput, "pageSize must be a positive integer.")
		}
		if ok {
			query.Set("pageSize", strconv.Itoa(pageSize))
		}
		query.Set("paginate", "true")
		return "/warehouse/return/list", query, false, nil
	case "loop_returns.get_return_details":
		for inputKey, queryKey := range map[string]string{"returnId": "return_id", "orderId": "order_id"} {
			value, ok, err := providers.ProviderOptionalInt(input, inputKey)
			if err != nil {
				return "", nil, false, err
			}
			if ok {
				query.Set(queryKey, strconv.Itoa(value))
			}
		}
		if orderName := providers.ProviderOptionalString(input, "orderName"); orderName != "" {
			query.Set("order_name", orderName)
		}
		if currency := providers.ProviderOptionalString(input, "currencyType"); currency != "" {
			if currency != "shop" && currency != "presentment" {
				return "", nil, false, contract.Errorf(contract.ErrInvalidInput, "currencyType must be shop or presentment.")
			}
			query.Set("currency_type", currency)
		}
		identifiers := 0
		for _, key := range []string{"return_id", "order_id", "order_name"} {
			if query.Has(key) {
				identifiers++
			}
		}
		if identifiers != 1 {
			return "", nil, false, contract.Errorf(contract.ErrInvalidInput, "exactly one of returnId, orderId, or orderName is required.")
		}
		return "/warehouse/return/details", query, true, nil
	case "loop_returns.list_destinations":
		return "/destinations", query, false, nil
	case "loop_returns.get_destination":
		id, ok, err := providers.ProviderOptionalInt(input, "destinationId")
		if err != nil || !ok || id <= 0 {
			return "", nil, false, contract.Errorf(contract.ErrInvalidInput, "destinationId must be a positive integer.")
		}
		return "/destinations/" + strconv.Itoa(id), query, true, nil
	default:
		return "", nil, false, contract.Errorf(contract.ErrActionNotFound, "Action %s is not supported.", action)
	}
}

func loopReturnsShapeResponse(action string, raw []byte) (any, error) {
	switch action {
	case "loop_returns.list_returns":
		value, err := providers.ProviderJSONValue(raw)
		if err != nil {
			return nil, err
		}
		out := map[string]any{"nextPageUrl": nil, "previousPageUrl": nil, "returns": []any{}}
		items := value
		if object, ok := value.(map[string]any); ok {
			out["nextPageUrl"] = providers.ProviderNullableString(object["nextPageUrl"])
			out["previousPageUrl"] = providers.ProviderNullableString(object["previousPageUrl"])
			items = object["returns"]
		}
		list, ok := items.([]any)
		if !ok {
			return nil, contract.Errorf(contract.ErrProviderRequest, "Loop Returns returned an invalid list response.")
		}
		normalized := make([]any, 0, len(list))
		for _, item := range list {
			record, ok := item.(map[string]any)
			if !ok {
				return nil, contract.Errorf(contract.ErrProviderRequest, "Loop Returns returned an invalid return item.")
			}
			normalized = append(normalized, loopReturnsNormalizeReturn(record))
		}
		out["returns"] = normalized
		return out, nil
	case "loop_returns.get_return_details":
		object, err := providers.ProviderJSONObject(raw, "Loop Returns")
		if err != nil {
			return nil, err
		}
		if message := loopReturnsErrorMessage(raw, 0); message != "" && len(object) == 1 {
			return map[string]any{"return": nil, "message": message, "raw": object}, nil
		}
		return map[string]any{"return": loopReturnsNormalizeReturn(object), "message": nil, "raw": object}, nil
	case "loop_returns.list_destinations":
		object, err := providers.ProviderJSONObject(raw, "Loop Returns")
		if err != nil {
			return nil, err
		}
		items, _ := object["destinations"].([]any)
		destinations := make([]any, 0, len(items))
		for _, item := range items {
			record, ok := item.(map[string]any)
			if !ok {
				return nil, contract.Errorf(contract.ErrProviderRequest, "Loop Returns returned an invalid destination.")
			}
			destinations = append(destinations, loopReturnsNormalizeDestination(record))
		}
		return map[string]any{"destinations": destinations}, nil
	default:
		object, err := providers.ProviderJSONObject(raw, "Loop Returns")
		if err != nil {
			return nil, err
		}
		return map[string]any{"destination": loopReturnsNormalizeDestination(object)}, nil
	}
}

func loopReturnsNormalizeReturn(record map[string]any) map[string]any {
	return map[string]any{
		"id":              loopReturnsString(record["id"]),
		"state":           providers.ProviderNullableString(record["state"]),
		"createdAt":       providers.ProviderNullableString(record["created_at"]),
		"updatedAt":       providers.ProviderNullableString(record["updated_at"]),
		"orderId":         loopReturnsString(record["order_id"]),
		"orderName":       loopReturnsString(record["order_name"]),
		"providerOrderId": loopReturnsString(record["provider_order_id"]),
		"customer":        providers.ProviderNullableString(record["customer"]),
		"customerEmail":   providers.ProviderNullableString(loopReturnsFirst(record, "customer_email", "customer")),
		"currency":        providers.ProviderNullableString(record["currency"]),
		"total":           loopReturnsString(record["total"]),
		"refund":          loopReturnsString(record["refund"]),
		"outcome":         providers.ProviderNullableString(record["outcome"]),
		"carrier":         providers.ProviderNullableString(record["carrier"]),
		"trackingNumber":  providers.ProviderNullableString(record["tracking_number"]),
		"destinationId":   loopReturnsString(record["destination_id"]),
		"statusPageUrl":   providers.ProviderNullableString(record["status_page_url"]),
		"raw":             record,
	}
}

func loopReturnsNormalizeDestination(record map[string]any) map[string]any {
	id, _ := strconv.Atoi(loopReturnsString(record["id"]))
	address := map[string]any(nil)
	if rawAddress, ok := record["address"].(map[string]any); ok {
		address = map[string]any{
			"address1":    providers.ProviderNullableString(rawAddress["address1"]),
			"address2":    providers.ProviderNullableString(rawAddress["address2"]),
			"city":        providers.ProviderNullableString(rawAddress["city"]),
			"state":       providers.ProviderNullableString(rawAddress["state"]),
			"zip":         providers.ProviderNullableString(rawAddress["zip"]),
			"country":     providers.ProviderNullableString(rawAddress["country"]),
			"countryCode": providers.ProviderNullableString(rawAddress["country_code"]),
		}
	}
	return map[string]any{
		"id":                 id,
		"type":               providers.ProviderNullableString(record["type"]),
		"name":               providers.ProviderNullableString(record["name"]),
		"enabled":            providers.ProviderNullableBool(record["enabled"]),
		"providerLocationId": loopReturnsString(record["provider_location_id"]),
		"address":            address,
		"raw":                record,
	}
}

func loopReturnsFirst(record map[string]any, keys ...string) any {
	for _, key := range keys {
		if value, present := record[key]; present {
			return value
		}
	}
	return nil
}

func loopReturnsString(value any) string {
	switch typed := value.(type) {
	case nil:
		return ""
	case string:
		return typed
	case float64:
		return strconv.FormatFloat(typed, 'f', -1, 64)
	case bool:
		return strconv.FormatBool(typed)
	default:
		return ""
	}
}

func loopReturnsErrorMessage(raw []byte, status int) string {
	object, err := providers.ProviderJSONObject(raw, "Loop Returns")
	if err != nil {
		return strings.TrimSpace(string(raw))
	}
	if nested, ok := object["error"].(map[string]any); ok {
		if text := providers.ProviderStringOrEmpty(nested["message"]); text != "" {
			return text
		}
	}
	for _, key := range []string{"message", "detail", "title", "error"} {
		if text := providers.ProviderStringOrEmpty(object[key]); text != "" {
			return text
		}
	}

	return http.StatusText(status)
}
