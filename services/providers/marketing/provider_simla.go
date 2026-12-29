package marketing

import (
	"context"
	"encoding/json"
	"net/http"
	"net/url"
	"strings"

	"app/services/contract"
	"app/services/providers"
)

const simlaValidationPath = "/api/credentials"

type simlaExecutor struct {
	client  *http.Client
	baseURL string
}

func NewSimlaExecutor() *simlaExecutor {
	return &simlaExecutor{client: http.DefaultClient}
}

type simlaCredential struct {
	apiKey  string
	baseURL string
}

func simlaResolveCredential(credentials string) (simlaCredential, string, error) {
	apiKey, err := providers.ParseAPIKeyCredential(credentials, "Simla.com")
	if err != nil {
		return simlaCredential{}, "", err
	}
	var extra struct {
		APIBaseURL string `json:"apiBaseUrl"`
	}
	if err := json.Unmarshal([]byte(credentials), &extra); err != nil {
		return simlaCredential{}, "", contract.Errorf(contract.ErrCredentialInvalid, "The Simla.com Connection credential must be JSON with an apiKey and apiBaseUrl.")
	}
	baseURL, err := simlaNormalizeBaseURL(extra.APIBaseURL)
	if err != nil {
		return simlaCredential{}, "", contract.Errorf(contract.ErrCredentialInvalid, "%s", err.Error())
	}
	return simlaCredential{apiKey: apiKey, baseURL: baseURL}, apiKey, nil
}

func simlaNormalizeBaseURL(raw string) (string, error) {
	raw = strings.TrimSpace(raw)
	if raw == "" {
		return "", contract.Errorf(contract.ErrInvalidInput, "apiBaseUrl is required.")
	}
	parsed, err := url.Parse(raw)
	if err != nil || parsed.Scheme != "https" || parsed.Host == "" {
		return "", contract.Errorf(contract.ErrInvalidInput, "apiBaseUrl must be an HTTPS URL.")
	}
	path := strings.TrimRight(parsed.Path, "/")
	for _, suffix := range []string{"/api/v5", "/api"} {
		if strings.HasSuffix(path, suffix) {
			path = strings.TrimRight(strings.TrimSuffix(path, suffix), "/")
			break
		}
	}
	if path == "/" {
		path = ""
	}
	return parsed.Scheme + "://" + parsed.Host + path, nil
}

func (e *simlaExecutor) Execute(ctx context.Context, req contract.ExecuteRequest) (any, error) {
	credential, secret, err := simlaResolveCredential(req.Credentials)
	if err != nil {
		return nil, err
	}
	input := req.Input
	if input == nil {
		input = map[string]any{}
	}
	headers := map[string]string{
		"accept":     "application/json",
		"user-agent": providers.ProviderUserAgent,
		"X-API-KEY":  credential.apiKey,
	}

	var method, path string
	var query url.Values
	var form url.Values
	var transform func(map[string]any) (any, error)

	switch req.ActionID {
	case "simla.list_orders", "simla.list_customers":
		method, path = http.MethodGet, "/api/v5/orders"
		itemsKey := "orders"
		if req.ActionID == "simla.list_customers" {
			path = "/api/v5/customers"
			itemsKey = "customers"
		}
		query = url.Values{}
		simlaAppendQuery(query, "limit", input["limit"])
		simlaAppendQuery(query, "page", input["page"])
		simlaAppendQuery(query, "filter", input["filter"])
		transform = func(payload map[string]any) (any, error) {
			items, err := simlaObjectArray(payload, itemsKey)
			if err != nil {
				return nil, err
			}
			var pagination any
			if payload["pagination"] != nil {
				pagination, err = simlaLooseObject(payload["pagination"])
				if err != nil {
					return nil, err
				}
			}
			return map[string]any{"success": simlaSuccess(payload), itemsKey: items, "pagination": pagination, "raw": payload}, nil
		}
	case "simla.get_order", "simla.get_customer":
		id, err := providers.ProviderInputString(input, "id")
		if err != nil {
			return nil, err
		}
		method, path = http.MethodGet, "/api/v5/orders/"+providers.JSEncode(id)
		itemKey := "order"
		if req.ActionID == "simla.get_customer" {
			path = "/api/v5/customers/" + providers.JSEncode(id)
			itemKey = "customer"
		}
		query = url.Values{}
		if by := providers.ProviderOptionalString(input, "by"); by != "" {
			query.Set("by", by)
		}
		if site := providers.ProviderOptionalString(input, "site"); site != "" {
			query.Set("site", site)
		}
		transform = func(payload map[string]any) (any, error) {
			item, err := simlaLooseObject(payload[itemKey])
			if err != nil {
				return nil, err
			}
			return map[string]any{"success": simlaSuccess(payload), itemKey: item, "raw": payload}, nil
		}
	case "simla.create_order", "simla.create_customer":
		method, path = http.MethodPost, "/api/v5/orders/create"
		entityKey := "order"
		if req.ActionID == "simla.create_customer" {
			path = "/api/v5/customers/create"
			entityKey = "customer"
		}
		entity, err := simlaLooseObject(input[entityKey])
		if err != nil {
			return nil, err
		}
		encoded, err := json.Marshal(entity)
		if err != nil {
			return nil, contract.Errorf(contract.ErrInvalidInput, "%s is not JSON serializable.", entityKey)
		}
		form = url.Values{entityKey: {string(encoded)}}
		if site := providers.ProviderOptionalString(input, "site"); site != "" {
			form.Set("site", site)
		}
		transform = func(payload map[string]any) (any, error) {
			id, err := simlaPositiveInt(payload["id"])
			if err != nil {
				return nil, err
			}
			return map[string]any{"success": simlaSuccess(payload), "id": id, "raw": payload}, nil
		}
	case "simla.edit_order", "simla.edit_customer":
		id, err := providers.ProviderInputString(input, "id")
		if err != nil {
			return nil, err
		}
		method, path = http.MethodPost, "/api/v5/orders/"+providers.JSEncode(id)+"/edit"
		entityKey := "order"
		if req.ActionID == "simla.edit_customer" {
			path = "/api/v5/customers/" + providers.JSEncode(id) + "/edit"
			entityKey = "customer"
		}
		entity, err := simlaLooseObject(input[entityKey])
		if err != nil {
			return nil, err
		}
		encoded, err := json.Marshal(entity)
		if err != nil {
			return nil, contract.Errorf(contract.ErrInvalidInput, "%s is not JSON serializable.", entityKey)
		}
		form = url.Values{entityKey: {string(encoded)}}
		if by := providers.ProviderOptionalString(input, "by"); by != "" {
			form.Set("by", by)
		}
		if site := providers.ProviderOptionalString(input, "site"); site != "" {
			form.Set("site", site)
		}
		transform = func(payload map[string]any) (any, error) {
			var idValue any
			if payload["id"] != nil {
				value, err := simlaPositiveInt(payload["id"])
				if err != nil {
					return nil, err
				}
				idValue = value
			}
			return map[string]any{"success": simlaSuccess(payload), "id": idValue, "raw": payload}, nil
		}
	case "simla.get_order_statuses":
		_, idsOK, err := providers.ProviderStringList(input, "ids")
		if err != nil {
			return nil, err
		}
		_, extOK, err := providers.ProviderStringList(input, "externalIds")
		if err != nil {
			return nil, err
		}
		if !idsOK && !extOK {
			return nil, contract.Errorf(contract.ErrInvalidInput, "ids or externalIds is required.")
		}
		method, path = http.MethodGet, "/api/v5/orders/statuses"
		query = url.Values{}
		simlaAppendQuery(query, "ids", input["ids"])
		simlaAppendQuery(query, "externalIds", input["externalIds"])
		transform = func(payload map[string]any) (any, error) {
			items, err := simlaObjectArray(payload, "orders")
			if err != nil {
				return nil, err
			}
			return map[string]any{"success": simlaSuccess(payload), "orders": items, "raw": payload}, nil
		}
	default:
		return nil, contract.Errorf(contract.ErrActionNotFound, "Action %s is not supported.", req.ActionID)
	}

	baseURL := credential.baseURL
	if e.baseURL != "" {
		baseURL = e.baseURL
	}
	target := strings.TrimRight(baseURL, "/") + path
	if len(query) > 0 {
		target += "?" + query.Encode()
	}
	call := providers.ProviderCall{Method: method, URL: target, Headers: headers}
	if form != nil {
		headers["content-type"] = "application/x-www-form-urlencoded;charset=UTF-8"
		call.Form = form
	}
	raw, status, err := providers.DoProviderCall(ctx, e.client, call)
	if err != nil {
		return nil, providers.ProviderRedactError(err, secret)
	}
	payload, parseErr := providers.ProviderJSONObject(raw, "Simla.com")
	if status >= 400 {
		if parseErr == nil {
			return nil, simlaUpstreamError(payload, status, secret)
		}
		return nil, providers.ProviderUpstreamError(raw, status, secret, "Simla.com")
	}
	if parseErr != nil {
		return nil, providers.ProviderRedactError(parseErr, secret)
	}
	out, err := transform(payload)
	if err != nil {
		return nil, providers.ProviderRedactError(err, secret)
	}
	return out, nil
}

func simlaAppendQuery(query url.Values, key string, value any) {
	if value == nil {
		return
	}
	switch typed := value.(type) {
	case []any:
		for _, item := range typed {
			simlaAppendQuery(query, key+"[]", item)
		}
	case map[string]any:
		for childKey, childValue := range typed {
			simlaAppendQuery(query, key+"["+childKey+"]", childValue)
		}
	case string:
		if typed != "" {
			query.Add(key, typed)
		}
	default:
		query.Add(key, providers.ProviderStringValue(typed))
	}
}

func simlaSuccess(payload map[string]any) bool {
	value, _ := payload["success"].(bool)
	return value
}

func simlaLooseObject(value any) (map[string]any, error) {
	object, ok := value.(map[string]any)
	if !ok {
		return nil, contract.Errorf(contract.ErrProviderRequest, "Simla.com returned an invalid object field.")
	}
	return object, nil
}

func simlaObjectArray(payload map[string]any, key string) ([]any, error) {
	items, ok := payload[key].([]any)
	if !ok {
		return nil, contract.Errorf(contract.ErrProviderRequest, "Simla.com returned an invalid %s field.", key)
	}
	for _, item := range items {
		if _, ok := item.(map[string]any); !ok {
			return nil, contract.Errorf(contract.ErrProviderRequest, "Simla.com returned an invalid %s item.", key)
		}
	}
	return items, nil
}

func simlaPositiveInt(value any) (float64, error) {
	number, ok := value.(float64)
	if !ok || number != float64(int(number)) || number <= 0 {
		return 0, contract.Errorf(contract.ErrProviderRequest, "Simla.com returned an invalid id field.")
	}
	return number, nil
}

func simlaUpstreamError(payload map[string]any, status int, secret string) error {
	message := ""
	for _, key := range []string{"errorMsg", "error", "message"} {
		if value, ok := payload[key].(string); ok && strings.TrimSpace(value) != "" {
			message = value
			break
		}
	}
	if message == "" {
		if items, ok := payload["errors"].([]any); ok && len(items) > 0 {
			if text, ok := items[0].(string); ok {
				message = text
			} else if object, ok := items[0].(map[string]any); ok {
				message, _ = object["message"].(string)
			}
		}
	}
	if message == "" {
		message = "Simla.com request failed with HTTP " + http.StatusText(status)
	}
	if status == http.StatusTooManyRequests || status == http.StatusServiceUnavailable {
		return providers.ProviderRedactError(&contract.RuntimeError{Code: "rate_limited", Status: http.StatusTooManyRequests, Message: message}, secret)
	}
	return providers.ProviderRedactError(providers.ProviderStatusError(status, message), secret)
}
