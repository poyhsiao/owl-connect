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

const loyverseDefaultBaseURL = "https://api.loyverse.com/v1.0"

// loyverseExecutor implements Loyverse merchant, store, item, category, customer and receipt actions.
type loyverseExecutor struct {
	client  *http.Client
	baseURL string
}

func NewLoyverseExecutor() *loyverseExecutor {
	return &loyverseExecutor{client: http.DefaultClient, baseURL: loyverseDefaultBaseURL}
}

func (e *loyverseExecutor) Execute(ctx context.Context, req contract.ExecuteRequest) (any, error) {
	auth, secret, err := providers.ResolveAPIKeySecret(req.Credentials, "Loyverse", providers.APIKeyHeader("Authorization", "Bearer "))
	if err != nil {
		return nil, err
	}

	path, query, listKey, itemKey, err := loyverseRequestSpec(req.ActionID, req.Input)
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
	object, parseErr := providers.ProviderJSONObject(raw, "Loyverse")
	if errs, _ := object["errors"].([]any); len(errs) > 0 {
		return nil, providers.ProviderRedactError(loyverseError(errs[0], status), secret)
	}
	if status < 200 || status >= 300 {
		return nil, providers.ProviderRedactError(providers.ProviderStatusError(status, strings.TrimSpace(string(raw))), secret)
	}
	if parseErr != nil {
		return nil, parseErr
	}
	if listKey != "" {
		records, ok := object[listKey].([]any)
		if !ok {
			return nil, contract.Errorf(contract.ErrProviderRequest, "Loyverse response missing %s array.", listKey)
		}
		return map[string]any{
			listKey:  records,
			"cursor": providers.ProviderNullableString(object["cursor"]),
			"raw":    object,
		}, nil
	}

	return map[string]any{itemKey: object}, nil
}

func loyverseRequestSpec(action string, input map[string]any) (string, url.Values, string, string, error) {
	query := url.Values{}
	switch action {
	case "loyverse.get_merchant":
		return "/merchant/", query, "", "merchant", nil
	case "loyverse.list_stores", "loyverse.list_items", "loyverse.list_categories":
		spec := map[string]struct{ path, queryKey, listKey string }{
			"loyverse.list_stores":     {"/stores", "store_ids", "stores"},
			"loyverse.list_items":      {"/items", "items_ids", "items"},
			"loyverse.list_categories": {"/categories", "categories_ids", "categories"},
		}[action]
		if err := loyverseCommonQuery(query, input, spec.queryKey); err != nil {
			return "", nil, "", "", err
		}
		if showDeleted, ok := input["showDeleted"].(bool); ok {
			if showDeleted {
				query.Set("show_deleted", "true")
			} else {
				query.Set("show_deleted", "false")
			}
		}
		return spec.path, query, spec.listKey, "", nil
	case "loyverse.get_store", "loyverse.get_item", "loyverse.get_category", "loyverse.get_customer":
		id, err := providers.ProviderInputString(input, "id")
		if err != nil {
			return "", nil, "", "", err
		}
		spec := map[string]struct{ path, key string }{
			"loyverse.get_store":    {"/stores/", "store"},
			"loyverse.get_item":     {"/items/", "item"},
			"loyverse.get_category": {"/categories/", "category"},
			"loyverse.get_customer": {"/customers/", "customer"},
		}[action]
		return spec.path + providers.JSEncode(id), query, "", spec.key, nil
	case "loyverse.list_customers":
		if err := loyverseCommonQuery(query, input, "customer_ids"); err != nil {
			return "", nil, "", "", err
		}
		loyverseSet(query, input, "email")
		return "/customers", query, "customers", "", nil
	case "loyverse.list_receipts":
		ids, err := loyverseStringList(input, "receiptNumbers")
		if err != nil {
			return "", nil, "", "", err
		}
		if len(ids) > 0 {
			query.Set("receipt_numbers", strings.Join(ids, ","))
		}
		for inputKey, queryKey := range map[string]string{
			"sinceReceiptNumber":  "since_receipt_number",
			"beforeReceiptNumber": "before_receipt_number",
			"storeId":             "store_id",
			"order":               "order",
			"source":              "source",
			"createdAtMin":        "created_at_min",
			"createdAtMax":        "created_at_max",
			"updatedAtMin":        "updated_at_min",
			"updatedAtMax":        "updated_at_max",
		} {
			loyverseSetQueryKey(query, input, inputKey, queryKey)
		}
		if limit, ok, err := providers.ProviderOptionalInt(input, "limit"); err != nil || (ok && limit <= 0) {
			return "", nil, "", "", contract.Errorf(contract.ErrInvalidInput, "limit must be a positive integer.")
		} else if ok {
			query.Set("limit", strconv.Itoa(limit))
		}
		loyverseSetQueryKey(query, input, "cursor", "cursor")
		return "/receipts", query, "receipts", "", nil
	case "loyverse.get_receipt":
		number, err := providers.ProviderInputString(input, "receiptNumber")
		if err != nil {
			return "", nil, "", "", err
		}
		return "/receipts/" + providers.JSEncode(number), query, "", "receipt", nil
	default:
		return "", nil, "", "", contract.Errorf(contract.ErrActionNotFound, "Action %s is not supported.", action)
	}
}

func loyverseCommonQuery(query url.Values, input map[string]any, idsKey string) error {
	ids, err := loyverseStringList(input, "ids")
	if err != nil {
		return err
	}
	if len(ids) > 0 {
		query.Set(idsKey, strings.Join(ids, ","))
	}
	for inputKey, queryKey := range map[string]string{
		"createdAtMin": "created_at_min",
		"createdAtMax": "created_at_max",
		"updatedAtMin": "updated_at_min",
		"updatedAtMax": "updated_at_max",
		"cursor":       "cursor",
	} {
		loyverseSetQueryKey(query, input, inputKey, queryKey)
	}
	if limit, ok, err := providers.ProviderOptionalInt(input, "limit"); err == nil && ok && limit > 0 {
		query.Set("limit", strconv.Itoa(limit))
	}

	return nil
}

func loyverseSet(query url.Values, input map[string]any, key string) {
	loyverseSetQueryKey(query, input, key, key)
}

func loyverseSetQueryKey(query url.Values, input map[string]any, inputKey, queryKey string) {
	if text := providers.ProviderOptionalString(input, inputKey); text != "" {
		query.Set(queryKey, text)
	}
}

func loyverseStringList(input map[string]any, key string) ([]string, error) {
	value, present := input[key]
	if !present || value == nil {
		return nil, nil
	}
	items, ok := value.([]any)
	if !ok {
		return nil, contract.Errorf(contract.ErrInvalidInput, "%s must be an array of strings.", key)
	}
	out := make([]string, 0, len(items))
	for _, item := range items {
		text, ok := item.(string)
		if !ok {
			return nil, contract.Errorf(contract.ErrInvalidInput, "%s must be an array of strings.", key)
		}
		out = append(out, text)
	}

	return out, nil
}

func loyverseError(value any, status int) error {
	record, ok := value.(map[string]any)
	if !ok {
		return providers.ProviderStatusError(status, "Loyverse request failed")
	}
	parts := make([]string, 0, 3)
	for _, key := range []string{"code", "field", "details"} {
		if text := providers.ProviderStringOrEmpty(record[key]); text != "" {
			parts = append(parts, text)
		}
	}
	message := strings.Join(parts, ": ")
	if message == "" {
		message = "Loyverse request failed"
	}
	if status == 429 {
		return &contract.RuntimeError{Code: "rate_limited", Status: http.StatusTooManyRequests, Message: message}
	}
	if status == 401 || (status >= 400 && status < 500) || providers.ProviderStringOrEmpty(record["code"]) == "UNAUTHORIZED" {
		return contract.Errorf(contract.ErrInvalidInput, "%s", message)
	}

	return providers.ProviderStatusError(status, message)
}
