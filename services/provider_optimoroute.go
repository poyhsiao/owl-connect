package services

import (
	"context"
	"net/http"
	"net/url"
)

const optimorouteBaseURL = "https://api.optimoroute.com/v1"

// optimorouteExecutor implements the OptimoRoute bulk order actions.
type optimorouteExecutor struct {
	client  *http.Client
	baseURL string
}

func newOptimorouteExecutor() *optimorouteExecutor {
	return &optimorouteExecutor{client: http.DefaultClient, baseURL: optimorouteBaseURL}
}

func (e *optimorouteExecutor) Execute(ctx context.Context, req ExecuteRequest) (any, error) {
	auth, err := resolveAPIKey(req.Credentials, "OptimoRoute", apiKeyQuery("key"))
	if err != nil {
		return nil, err
	}

	path := ""
	body := map[string]any{}
	switch req.ActionID {
	case "optimoroute.create_or_update_orders":
		orders, err := optimorouteObjectArray(req.Input["orders"], "orders")
		if err != nil {
			return nil, err
		}
		path = "/create_or_update_orders"
		body["orders"] = orders
	case "optimoroute.get_orders":
		orders, err := optimorouteOrderReferences(req.Input["orders"])
		if err != nil {
			return nil, err
		}
		path = "/get_orders"
		body["orders"] = orders
	case "optimoroute.delete_orders":
		orders, err := optimorouteOrderReferences(req.Input["orders"])
		if err != nil {
			return nil, err
		}
		path = "/delete_orders"
		body["orders"] = orders
		for _, name := range []string{"deleteMultiple", "forceDelete"} {
			if value, present := req.Input[name]; present && value != nil {
				boolean, ok := value.(bool)
				if !ok {
					return nil, runtimeErr(ErrInvalidInput, "%s must be a boolean.", name)
				}
				body[name] = boolean
			}
		}
	default:
		return nil, runtimeErr(ErrActionNotFound, "Action %s is not supported.", req.ActionID)
	}

	params := url.Values{}
	params.Set(auth.QueryName, auth.QueryValue)
	raw, status, err := doProviderCall(ctx, e.client, providerCall{
		Method: http.MethodPost,
		URL:    e.baseURL + path + "?" + params.Encode(),
		Body:   body,
	})
	if err != nil {
		return nil, providerRedactError(err, auth.QueryValue)
	}
	payload, decodeErr := providerJSONValue(raw)
	object, _ := payload.(map[string]any)
	if status < 200 || status >= 300 {
		return nil, optimorouteResponseError(object, status)
	}
	if decodeErr != nil {
		return nil, decodeErr
	}
	if object == nil {
		return nil, runtimeErr(ErrProviderRequest, "OptimoRoute returned an invalid response.")
	}
	if code := stringOrEmpty(object["code"]); code != "" {
		return nil, optimorouteResponseError(object, optimorouteErrorStatus(code))
	}
	success, ok := object["success"].(bool)
	if !ok {
		return nil, runtimeErr(ErrProviderRequest, "OptimoRoute returned an invalid success field.")
	}
	results, err := optimorouteResultArray(object["orders"])
	if err != nil {
		return nil, err
	}

	return map[string]any{"success": success, "orders": results}, nil
}

func optimorouteResponseError(object map[string]any, status int) error {
	message := stringOrEmpty(object["message"])
	if message == "" {
		message = stringOrEmpty(object["error"])
	}
	if message == "" {
		message = stringOrEmpty(object["description"])
	}
	if message == "" {
		message = stringOrEmpty(object["code"])
	}

	return providerStatusError(status, message)
}

func optimorouteErrorStatus(code string) int {
	switch {
	case code == "ERR_TOO_MANY_CONNECTIONS":
		return http.StatusTooManyRequests
	case code == "AUTH_KEY_UNKNOWN":
		return http.StatusForbidden
	default:
		return http.StatusBadRequest
	}
}

func optimorouteObjectArray(value any, field string) ([]map[string]any, error) {
	items, ok := value.([]any)
	if !ok || len(items) == 0 {
		return nil, runtimeErr(ErrInvalidInput, "%s must be a non-empty array of objects.", field)
	}
	objects := make([]map[string]any, 0, len(items))
	for index, item := range items {
		object, ok := item.(map[string]any)
		if !ok {
			return nil, runtimeErr(ErrInvalidInput, "%s[%d] must be an object.", field, index)
		}
		objects = append(objects, object)
	}

	return objects, nil
}

func optimorouteOrderReferences(value any) ([]map[string]any, error) {
	orders, err := optimorouteObjectArray(value, "orders")
	if err != nil {
		return nil, err
	}
	for index, order := range orders {
		if stringOrEmpty(order["orderNo"]) == "" && stringOrEmpty(order["id"]) == "" {
			return nil, runtimeErr(ErrInvalidInput, "orders[%d] must include orderNo or id.", index)
		}
	}

	return orders, nil
}

func optimorouteResultArray(value any) ([]any, error) {
	items, ok := value.([]any)
	if !ok {
		return nil, runtimeErr(ErrProviderRequest, "OptimoRoute returned an invalid orders field.")
	}
	results := make([]any, 0, len(items))
	for _, item := range items {
		object, ok := item.(map[string]any)
		if !ok {
			return nil, runtimeErr(ErrProviderRequest, "OptimoRoute returned an invalid order result.")
		}
		success, ok := object["success"].(bool)
		if !ok {
			return nil, runtimeErr(ErrProviderRequest, "OptimoRoute returned an invalid success field.")
		}
		result := map[string]any{
			"success": success,
			"id":      nullableString(object["id"]),
			"orderNo": nullableString(object["orderNo"]),
			"code":    nullableString(object["code"]),
			"message": nullableString(object["message"]),
			"raw":     object,
		}
		if _, present := object["locationNo"]; present {
			result["locationNo"] = nullableString(object["locationNo"])
		}
		if _, present := object["data"]; present {
			result["data"] = nullableObject(object["data"])
		}
		results = append(results, result)
	}

	return results, nil
}
