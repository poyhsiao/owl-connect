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

const giftUpBaseURL = "https://api.giftup.app"

type giftUpExecutor struct {
	client  *http.Client
	baseURL string
}

func NewGiftupExecutor() *giftUpExecutor {
	return &giftUpExecutor{client: http.DefaultClient, baseURL: giftUpBaseURL}
}

func (e *giftUpExecutor) Execute(ctx context.Context, req contract.ExecuteRequest) (any, error) {
	auth, err := providers.ResolveAPIKey(req.Credentials, "Gift Up", providers.APIKeyHeader("Authorization", "Bearer "))
	if err != nil {
		return nil, err
	}
	secret := auth.HeaderValue
	action := strings.TrimPrefix(req.ActionID, "gift_up.")
	method, path, body, query, err := giftUpRoute(action, req.Input)
	if err != nil {
		return nil, err
	}
	headers := map[string]string{"accept": "application/json", "authorization": secret}
	if body != nil {
		headers["content-type"] = "application/json"
	}
	requestURL := e.baseURL + path
	if len(query) > 0 {
		requestURL += "?" + query.Encode()
	}
	raw, status, err := providers.DoProviderCall(ctx, e.client, providers.ProviderCall{
		Method: method, URL: requestURL, Headers: headers, Body: body,
	})
	if err != nil {
		return nil, providers.ProviderRedactError(providers.ProviderRedactError(err, secret), strings.TrimPrefix(secret, "Bearer "))
	}
	payload, decodeErr := providers.ProviderJSONValue(raw)
	if decodeErr != nil {
		return nil, providers.ProviderRedactError(decodeErr, strings.TrimPrefix(secret, "Bearer "))
	}
	if status < 200 || status >= 300 {
		return nil, providers.ProviderRedactError(giftUpError(status, payload), strings.TrimPrefix(secret, "Bearer "))
	}
	object, ok := payload.(map[string]any)
	if !ok {
		if payload == nil {
			object = map[string]any{}
		} else {
			return nil, providers.ProviderStatusError(http.StatusBadGateway, "Gift Up returned an invalid payload")
		}
	}
	switch action {
	case "get_company":
		return map[string]any{"company": giftUpNormalize(object)}, nil
	case "get_gift_card":
		return map[string]any{"giftCard": giftUpNormalize(object)}, nil
	case "get_item":
		return map[string]any{"item": giftUpNormalize(object)}, nil
	case "get_order":
		return map[string]any{"order": giftUpNormalize(object)}, nil
	case "get_report_transaction":
		return map[string]any{"transaction": giftUpNormalize(object)}, nil
	case "list_gift_cards":
		return map[string]any{"giftCards": giftUpArrayField(object, "giftCards"), "raw": object}, nil
	case "list_items":
		return map[string]any{"items": giftUpArrayField(object, "items"), "raw": object}, nil
	case "list_orders":
		return map[string]any{"orders": giftUpArrayField(object, "orders"), "page": giftUpPage(object, req.Input), "raw": object}, nil
	case "list_locations":
		return map[string]any{"locations": giftUpArrayField(object, "locations"), "raw": object}, nil
	case "list_promotions":
		return map[string]any{"promotions": giftUpArrayField(object, "promotions"), "raw": object}, nil
	case "list_report_transactions":
		return map[string]any{"transactions": giftUpArrayField(object, "transactions"), "raw": object}, nil
	case "reactivate_gift_card", "void_gift_card":
		return map[string]any{"success": true, "raw": object}, nil
	default:
		return map[string]any{"success": object["success"] == true, "transactionId": object["transactionId"], "raw": object}, nil
	}
}

func giftUpRoute(action string, input map[string]any) (string, string, any, url.Values, error) {
	query := url.Values{}
	switch action {
	case "get_company":
		return http.MethodGet, "/company", nil, query, nil
	case "list_gift_cards":
		giftUpSetQuery(query, input, "status", "createdOnOrAfter", "updatedOnOrAfter", "orderId", "sku", "recipientEmail", "purchaserEmail")
		return http.MethodGet, "/gift-cards", nil, query, nil
	case "get_gift_card", "reactivate_gift_card", "void_gift_card", "top_up_gift_card", "redeem_gift_card", "redeem_gift_card_in_full", "undo_gift_card_redemption":
		code, err := providers.ProviderInputString(input, "code")
		if err != nil {
			return "", "", nil, nil, err
		}
		segment := "gift-cards/" + providers.JSEncode(code)
		switch action {
		case "get_gift_card":
			return http.MethodGet, "/" + segment, nil, query, nil
		case "reactivate_gift_card", "void_gift_card":
			suffix := "reactivate"
			if action == "gift_up.void_gift_card" || strings.HasSuffix(action, "void_gift_card") {
				suffix = "void"
			}
			return http.MethodPost, "/" + segment + "/" + suffix, giftUpOptionalBody(input), query, nil
		case "undo_gift_card_redemption":
			txID, err := providers.ProviderInputString(input, "transactionId")
			if err != nil {
				return "", "", nil, nil, err
			}
			return http.MethodPost, "/" + segment + "/undo-redemption", map[string]any{"transactionId": txID}, query, nil
		default:
			suffix := "top-up"
			if strings.HasSuffix(action, "redeem_gift_card_in_full") {
				suffix = "redeem-in-full"
			} else if strings.HasSuffix(action, "redeem_gift_card") {
				suffix = "redeem"
			}
			body := giftUpCompact(map[string]any{
				"amount": input["amount"], "currency": input["currency"], "reference": input["reference"],
				"note": input["note"], "redeemedOn": input["redeemedOn"], "sendEmail": input["sendEmail"],
			})
			return http.MethodPost, "/" + segment + "/" + suffix, giftUpOptionalMap(body), query, nil
		}
	case "list_items":
		giftUpSetQuery(query, input, "groupId")
		return http.MethodGet, "/items", nil, query, nil
	case "get_item":
		id, err := providers.ProviderInputString(input, "id")
		if err != nil {
			return "", "", nil, nil, err
		}
		return http.MethodGet, "/items/" + providers.JSEncode(id), nil, query, nil
	case "list_orders":
		giftUpSetQuery(query, input, "createdOnOrAfter", "purchaserEmail", "source", "limit", "offset")
		return http.MethodGet, "/orders", nil, query, nil
	case "get_order":
		id, err := providers.ProviderInputString(input, "id")
		if err != nil {
			return "", "", nil, nil, err
		}
		return http.MethodGet, "/orders/" + providers.JSEncode(id), nil, query, nil
	case "list_locations":
		return http.MethodGet, "/locations", nil, query, nil
	case "list_promotions":
		return http.MethodGet, "/promotions", nil, query, nil
	case "list_report_transactions":
		giftUpSetQuery(query, input, "eventOccurredOnOrAfter", "eventOccurredOnOrBefore")
		giftUpSetArrayQuery(query, input, "events", "users", "locations")
		return http.MethodGet, "/reports/transactions", nil, query, nil
	case "get_report_transaction":
		id, err := providers.ProviderInputString(input, "id")
		if err != nil {
			return "", "", nil, nil, err
		}
		return http.MethodGet, "/reports/transactions/" + providers.JSEncode(id), nil, query, nil
	default:
		return "", "", nil, nil, contract.Errorf(contract.ErrActionNotFound, "Action %q is not supported by gift_up.", "gift_up."+action)
	}
}

func giftUpSetQuery(query url.Values, input map[string]any, keys ...string) {
	for _, key := range keys {
		if value := giftUpValue(input[key]); value != "" {
			query.Set(key, value)
		}
	}
}

func giftUpSetArrayQuery(query url.Values, input map[string]any, keys ...string) {
	for _, key := range keys {
		if items, ok := input[key].([]any); ok {
			for _, item := range items {
				if value := giftUpValue(item); value != "" {
					query.Add(key, value)
				}
			}
		}
	}
}

func giftUpValue(value any) string {
	switch typed := value.(type) {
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

func giftUpOptionalBody(input map[string]any) any {
	body := giftUpCompact(map[string]any{"note": input["note"], "sendEmail": input["sendEmail"]})
	return giftUpOptionalMap(body)
}

func giftUpOptionalMap(body map[string]any) any {
	if len(body) == 0 {
		return nil
	}
	return body
}

func giftUpCompact(fields map[string]any) map[string]any {
	out := make(map[string]any, len(fields))
	for key, value := range fields {
		if value == nil || value == "" {
			continue
		}
		out[key] = value
	}
	return out
}

func giftUpNormalize(object map[string]any) map[string]any {
	out := make(map[string]any, len(object))
	for key, value := range object {
		if key == "raw" {
			continue
		}
		out[key] = value
	}
	return out
}

func giftUpArrayField(object map[string]any, key string) []any {
	items, _ := object[key].([]any)
	if items == nil {
		return []any{}
	}
	out := make([]any, 0, len(items))
	for _, item := range items {
		out = append(out, giftUpNormalize(giftUpObject(item)))
	}
	return out
}

func giftUpPage(object map[string]any, input map[string]any) map[string]any {
	page := map[string]any{"limit": input["limit"], "offset": input["offset"]}
	for key, value := range object {
		if key == "page" || key == "limit" || key == "offset" || key == "total" || key == "hasMore" {
			page[key] = value
		}
	}
	return page
}

func giftUpObject(value any) map[string]any {
	object, _ := value.(map[string]any)
	return object
}

func giftUpError(status int, payload any) error {
	message := "Gift Up request failed"
	if object, ok := payload.(map[string]any); ok {
		for _, key := range []string{"message", "error", "errorMessage"} {
			if text, ok := object[key].(string); ok && strings.TrimSpace(text) != "" {
				message = strings.TrimSpace(text)
			}
		}
	}
	if status == http.StatusTooManyRequests {
		return &contract.RuntimeError{Code: "rate_limited", Status: http.StatusTooManyRequests, Message: message}
	}
	return providers.ProviderStatusError(status, message)
}
