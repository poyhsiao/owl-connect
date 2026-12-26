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

const shipdayBaseURL = "https://api.shipday.com"

type shipdayExecutor struct {
	client  *http.Client
	baseURL string
}

func NewShipdayExecutor() *shipdayExecutor {
	return &shipdayExecutor{client: http.DefaultClient, baseURL: shipdayBaseURL}
}

func (e *shipdayExecutor) Execute(ctx context.Context, req contract.ExecuteRequest) (any, error) {
	auth, secret, err := providers.ResolveAPIKeySecret(req.Credentials, "Shipday", providers.APIKeyHeader("Authorization", "Basic "))
	if err != nil {
		return nil, err
	}
	input := req.Input
	if input == nil {
		input = map[string]any{}
	}
	method := http.MethodGet
	path := ""
	query := url.Values{}
	var body any
	switch req.ActionID {
	case "shipday.list_active_orders":
		path = "/orders"
	case "shipday.list_carriers":
		path = "/carriers"
	case "shipday.get_order":
		number, err := providers.ProviderInputString(input, "orderNumber")
		if err != nil {
			return nil, err
		}
		path = "/orders/" + providers.JSEncode(number)
	case "shipday.create_order":
		method = http.MethodPost
		path = "/orders"
		body = input
	case "shipday.edit_order", "shipday.delete_order":
		orderID, ok := providers.ProviderInteger(input["orderId"])
		if !ok {
			return nil, contract.Errorf(contract.ErrInvalidInput, "orderId must be an integer.")
		}
		if req.ActionID == "shipday.edit_order" {
			method = http.MethodPut
			path = "/order/edit/" + strconv.Itoa(orderID)
			body = input
		} else {
			method = http.MethodDelete
			path = "/orders/" + strconv.Itoa(orderID)
		}
	case "shipday.get_order_progress":
		trackingID, err := providers.ProviderInputString(input, "trackingId")
		if err != nil {
			return nil, err
		}
		path = "/order/progress/" + providers.JSEncode(trackingID)
		if value, ok, err := providers.ProviderOptionalBool(input, "isStaticDataRequired"); err != nil {
			return nil, err
		} else if ok {
			query.Set("isStaticDataRequired", strconv.FormatBool(value))
		}
	default:
		return nil, contract.Errorf(contract.ErrActionNotFound, "Action %s is not supported.", req.ActionID)
	}
	target := strings.TrimRight(e.baseURL, "/") + path
	if len(query) > 0 {
		target += "?" + query.Encode()
	}
	headers := map[string]string{"Authorization": auth.HeaderValue, "Accept": "application/json"}
	if body != nil {
		headers["Content-Type"] = "application/json"
	}
	raw, status, err := providers.DoProviderCall(ctx, e.client, providers.ProviderCall{
		Method: method, URL: target, Headers: headers, Body: body,
	})
	if err != nil {
		return nil, providers.ProviderRedactError(err, secret)
	}
	payload, _ := providers.ProviderJSONValue(raw)
	if status < 200 || status >= 300 {
		return nil, providers.ProviderRedactError(shipdayStatusError(status, payload), secret)
	}
	out, err := shipdayResult(req.ActionID, payload, input)
	if err != nil {
		return nil, providers.ProviderRedactError(err, secret)
	}
	return out, nil
}

func shipdayStatusError(status int, payload any) error {
	message := providers.ProviderErrorMessage(payload)
	if status == http.StatusBadRequest || status == http.StatusNotFound {
		return contract.Errorf(contract.ErrInvalidInput, "%s", message)
	}
	if status == http.StatusTooManyRequests {
		return &contract.RuntimeError{Code: "rate_limited", Status: http.StatusTooManyRequests, Message: message}
	}
	return providers.ProviderStatusError(status, message)
}

func shipdayResult(action string, payload any, input map[string]any) (any, error) {
	invalid := contract.Errorf(contract.ErrProviderRequest, "Shipday returned an invalid JSON payload.")
	switch action {
	case "shipday.list_active_orders", "shipday.list_carriers":
		list, ok := payload.([]any)
		if !ok {
			return nil, invalid
		}
		key := "orders"
		if action == "shipday.list_carriers" {
			key = "carriers"
		}
		return map[string]any{key: list}, nil
	case "shipday.get_order":
		record, ok := payload.(map[string]any)
		if !ok {
			return nil, invalid
		}
		return map[string]any{"order": record}, nil
	case "shipday.get_order_progress":
		record, ok := payload.(map[string]any)
		if !ok {
			return nil, invalid
		}
		return map[string]any{"progress": record}, nil
	case "shipday.create_order":
		record, ok := payload.(map[string]any)
		if !ok {
			return nil, invalid
		}
		orderID, ok := providers.ProviderInteger(record["orderId"])
		if !ok {
			return nil, invalid
		}
		text, _ := record["response"].(string)
		return map[string]any{
			"success": record["success"] == true, "response": text, "orderId": orderID, "raw": payload,
		}, nil
	}
	orderID, _ := providers.ProviderInteger(input["orderId"])
	return map[string]any{"success": true, "orderId": orderID, "raw": payload}, nil
}
