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

const plisioAPIBaseURL = "https://api.plisio.net"

type plisioExecutor struct {
	client  *http.Client
	baseURL string
}

func NewPlisioExecutor() *plisioExecutor {
	return &plisioExecutor{client: http.DefaultClient, baseURL: plisioAPIBaseURL}
}

func (e *plisioExecutor) Execute(ctx context.Context, req contract.ExecuteRequest) (any, error) {
	auth, secret, err := providers.ResolveAPIKeySecret(req.Credentials, "Plisio", providers.APIKeyQuery("api_key"))
	if err != nil {
		return nil, err
	}

	var path string
	query := url.Values{}
	switch req.ActionID {
	case "plisio.create_invoice":
		path = "/api/v1/invoices/new"
		orderName, err := providers.ProviderInputString(req.Input, "order_name")
		if err != nil {
			return nil, err
		}
		orderNumber, err := plisioOrderNumber(req.Input["order_number"])
		if err != nil {
			return nil, err
		}
		query.Set("order_name", orderName)
		query.Set("order_number", orderNumber)
		for _, key := range []string{"currency", "source_currency", "allowed_psys_cids", "description", "callback_url", "success_callback_url", "fail_callback_url", "success_invoice_url", "fail_invoice_url", "email", "language"} {
			if value := providers.ProviderOptionalString(req.Input, key); value != "" {
				query.Set(key, value)
			}
		}
		for _, key := range []string{"amount", "source_amount"} {
			if value, ok, err := providers.ProviderOptionalNumber(req.Input, key); err != nil {
				return nil, err
			} else if ok {
				query.Set(key, strconv.FormatFloat(value, 'f', -1, 64))
			}
		}
		if expireMin, ok, err := providers.ProviderOptionalInt(req.Input, "expire_min"); err != nil {
			return nil, err
		} else if ok {
			query.Set("expire_min", strconv.Itoa(expireMin))
		}
		if returnExisting, ok, err := providers.OptionalBool(req.Input, "return_existing"); err != nil {
			return nil, err
		} else if ok {
			query.Set("return_existing", strconv.FormatBool(returnExisting))
		}
	case "plisio.list_operations":
		path = "/api/v1/operations"
		for _, key := range []string{"shop_id", "currency", "search"} {
			if value := providers.ProviderOptionalString(req.Input, key); value != "" {
				query.Set(key, value)
			}
		}
		for _, key := range []string{"page", "limit"} {
			if value, ok, err := providers.ProviderOptionalInt(req.Input, key); err != nil {
				return nil, err
			} else if ok {
				query.Set(key, strconv.Itoa(value))
			}
		}
		if typ := providers.ProviderOptionalString(req.Input, "type"); typ != "" {
			if !plisioAllowed(typ, "cash_in", "cash_out", "mass_cash_out", "invoice", "pay_in") {
				return nil, contract.Errorf(contract.ErrInvalidInput, "type is not supported.")
			}
			query.Set("type", typ)
		}
		if status := providers.ProviderOptionalString(req.Input, "status"); status != "" {
			if !plisioAllowed(status, "new", "pending", "pending internal", "expired", "completed", "mismatch", "error", "cancelled") {
				return nil, contract.Errorf(contract.ErrInvalidInput, "status is not supported.")
			}
			query.Set("status", status)
		}
	case "plisio.get_operation":
		id, err := providers.ProviderInputString(req.Input, "id")
		if err != nil {
			return nil, err
		}
		path = "/api/v1/operations/" + providers.JSEncode(id)
	case "plisio.get_balance":
		cid, err := providers.ProviderInputString(req.Input, "psys_cid")
		if err != nil {
			return nil, err
		}
		path = "/api/v1/balances/" + providers.JSEncode(cid)
	default:
		return nil, contract.Errorf(contract.ErrActionNotFound, "Action %s is not supported.", req.ActionID)
	}

	query.Set(auth.QueryName, auth.QueryValue)
	target := e.baseURL + path + "?" + query.Encode()
	call := providers.ProviderCall{
		Method: http.MethodGet, URL: target,
		Headers: map[string]string{"accept": "application/json", "user-agent": providers.ProviderUserAgent},
	}
	raw, status, err := providers.ProviderRESTCall(ctx, e.client, call, "Plisio", secret, false)
	if err != nil {
		return nil, err
	}
	payload, err := providers.ProviderJSONValue(raw)
	if err != nil {
		return nil, providers.ProviderRedactError(err, secret)
	}
	record, ok := payload.(map[string]any)
	if !ok {
		return nil, providers.ProviderStatusError(http.StatusBadGateway, "Plisio returned an invalid payload")
	}
	if data, ok := record["data"].(map[string]any); ok {
		payload = data
	} else if status < 200 || status >= 300 || record["status"] == "error" {
		return nil, providers.ProviderStatusError(status, plisioErrorMessage(record))
	}

	switch req.ActionID {
	case "plisio.create_invoice":
		return map[string]any{"invoice": plisioNormalizeInvoice(payload)}, nil
	case "plisio.get_operation":
		return map[string]any{"operation": payload}, nil
	case "plisio.get_balance":
		return map[string]any{"balance": plisioNormalizeBalance(payload)}, nil
	case "plisio.list_operations":
		object, _ := payload.(map[string]any)
		if object == nil {
			object = map[string]any{}
		}
		operations := []any{}
		if items, ok := object["operations"].([]any); ok {
			operations = items
		}
		meta, _ := object["_meta"].(map[string]any)
		links, _ := object["_links"].(map[string]any)
		return map[string]any{"operations": operations, "pagination": meta, "links": links}, nil
	}
	return payload, nil
}

func plisioOrderNumber(value any) (string, error) {
	switch typed := value.(type) {
	case string:
		if strings.TrimSpace(typed) != "" {
			return typed, nil
		}
	case float64:
		if typed == float64(int(typed)) {
			return strconv.Itoa(int(typed)), nil
		}
	case int:
		return strconv.Itoa(typed), nil
	}
	return "", contract.Errorf(contract.ErrInvalidInput, "order_number is required.")
}

func plisioAllowed(value string, allowed ...string) bool {
	for _, candidate := range allowed {
		if value == candidate {
			return true
		}
	}
	return false
}

func plisioErrorMessage(record map[string]any) string {
	if data, ok := record["data"].(map[string]any); ok {
		if message, ok := data["message"].(string); ok && message != "" {
			return message
		}
	}
	return providers.ProviderErrorMessage(record)
}

func plisioNormalizeInvoice(value any) any {
	record, ok := value.(map[string]any)
	if !ok {
		return nil
	}
	out := make(map[string]any, len(record))
	for _, key := range []string{"txn_id", "invoice_url", "invoice_total_sum", "amount", "pending_amount", "currency", "source_currency", "source_amount", "invoice_sum", "invoice_commission", "params", "qr_code", "verify_hash"} {
		out[key] = providers.ProviderNullableObject(record[key])
		switch record[key].(type) {
		case map[string]any, []any, nil:
		default:
			out[key] = record[key]
		}
	}
	return out
}

func plisioNormalizeBalance(value any) any {
	record, ok := value.(map[string]any)
	if !ok {
		return nil
	}
	return map[string]any{"currency": record["currency"], "balance": record["balance"]}
}
