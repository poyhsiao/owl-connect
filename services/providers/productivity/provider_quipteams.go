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

const quipteamsAPIBaseURL = "https://api.quipteams.com"

type quipteamsExecutor struct {
	client  *http.Client
	baseURL string
}

func NewQuipteamsExecutor() *quipteamsExecutor {
	return &quipteamsExecutor{client: http.DefaultClient, baseURL: quipteamsAPIBaseURL}
}

type quipteamsRoute struct {
	path      string
	detailKey string
	listKey   string
	query     []string
}

var quipteamsRoutes = map[string]quipteamsRoute{
	"quipteams.list_quotes":         {path: "/api/v1/quotes", listKey: "quotes", query: []string{"status", "customer_id", "cursor", "limit"}},
	"quipteams.get_quote":           {path: "/api/v1/quotes/", detailKey: "quote"},
	"quipteams.list_assets":         {path: "/api/v1/assets", listKey: "assets", query: []string{"status", "serial_number", "cursor", "limit"}},
	"quipteams.list_device_actions": {path: "/api/v1/device-actions", listKey: "deviceActions", query: []string{"status", "asset_id", "cursor", "limit"}},
	"quipteams.get_device_action":   {path: "/api/v1/device-actions/", detailKey: "deviceAction", query: []string{"include_asset"}},
	"quipteams.list_products":       {path: "/api/v1/products", listKey: "products", query: []string{"include_inactive", "cursor", "limit"}},
	"quipteams.get_product":         {path: "/api/v1/products/", detailKey: "product"},
	"quipteams.list_kits":           {path: "/api/v1/kits", listKey: "kits", query: []string{"cursor", "limit"}},
	"quipteams.get_kit":             {path: "/api/v1/kits/", detailKey: "kit"},
	"quipteams.list_employees":      {path: "/api/v1/employees", listKey: "employees", query: []string{"status", "cursor", "limit"}},
	"quipteams.get_employee":        {path: "/api/v1/employees/", detailKey: "employee"},
}

func (e *quipteamsExecutor) Execute(ctx context.Context, req contract.ExecuteRequest) (any, error) {
	route, ok := quipteamsRoutes[req.ActionID]
	if !ok {
		return nil, contract.Errorf(contract.ErrActionNotFound, "Action %s is not supported.", req.ActionID)
	}
	auth, secret, err := providers.ResolveAPIKeySecret(req.Credentials, "Quipteams", providers.APIKeyHeader("Authorization", "Bearer "))
	if err != nil {
		return nil, err
	}
	input := req.Input
	if input == nil {
		input = map[string]any{}
	}
	path := route.path
	if route.detailKey != "" {
		id, err := providers.ProviderInputString(input, "id")
		if err != nil {
			return nil, err
		}
		if strings.ContainsAny(id, "/?#") {
			return nil, contract.Errorf(contract.ErrInvalidInput, "id must be a Quipteams path segment.")
		}
		path += providers.JSEncode(id)
	}
	query := url.Values{}
	if route.listKey != "" {
		for key, value := range input {
			if value == nil {
				continue
			}
			query.Set(key, quipteamsQueryValue(value))
		}
	} else {
		for _, key := range route.query {
			if value, ok := input[key]; ok && value != nil {
				query.Set(key, quipteamsQueryValue(value))
			}
		}
	}
	target := e.baseURL + path
	if len(query) > 0 {
		target += "?" + query.Encode()
	}
	raw, status, err := providers.DoProviderCall(ctx, e.client, providers.ProviderCall{
		Method:  http.MethodGet,
		URL:     target,
		Headers: map[string]string{"Authorization": auth.HeaderValue, "accept": "application/json"},
	})
	if err != nil {
		return nil, providers.ProviderRedactAll(err, secret)
	}
	payload, _ := providers.ProviderJSONValue(raw)
	if status < 200 || status >= 300 {
		return nil, providers.ProviderRedactError(quipteamsStatusError(status, payload), secret)
	}
	result := map[string]any{"raw": payload}
	if route.listKey != "" {
		items := quipteamsListItems(payload, route.listKey)
		result[route.listKey] = items
		if cursor := quipteamsNextCursor(payload); cursor != "" {
			result["nextCursor"] = cursor
		}
		return result, nil
	}
	object, ok := payload.(map[string]any)
	if !ok {
		return nil, contract.Errorf(contract.ErrProviderRequest, "Quipteams %s response must be a JSON object.", route.detailKey)
	}
	if data, ok := object["data"].(map[string]any); ok {
		object = data
	}
	result[route.detailKey] = object
	return result, nil
}

func quipteamsQueryValue(value any) string {
	if list, ok := value.([]any); ok {
		parts := make([]string, 0, len(list))
		for _, item := range list {
			if text, ok := item.(string); ok && text != "" {
				parts = append(parts, text)
			}
		}
		return strings.Join(parts, ",")
	}
	if n, ok := value.(int); ok {
		return strconv.Itoa(n)
	}
	return providers.ProviderStringValue(value)
}

func quipteamsListItems(payload any, key string) []any {
	if list, ok := payload.([]any); ok {
		return quipteamsObjects(list)
	}
	record, ok := payload.(map[string]any)
	if !ok {
		return []any{}
	}
	for _, candidate := range []any{record["data"], record["items"], record[key], record["results"]} {
		if list, ok := candidate.([]any); ok {
			return quipteamsObjects(list)
		}
	}
	return []any{}
}

func quipteamsObjects(items []any) []any {
	out := make([]any, 0, len(items))
	for _, item := range items {
		if object, ok := item.(map[string]any); ok {
			out = append(out, object)
		}
	}
	return out
}

func quipteamsNextCursor(payload any) string {
	record, ok := payload.(map[string]any)
	if !ok {
		return ""
	}
	for _, key := range []string{"next_cursor", "nextCursor"} {
		if text := providers.ProviderOptionalString(record, key); text != "" {
			return text
		}
	}
	for _, name := range []string{"meta", "pagination"} {
		if nested, ok := record[name].(map[string]any); ok {
			for _, key := range []string{"next_cursor", "nextCursor"} {
				if text := providers.ProviderOptionalString(nested, key); text != "" {
					return text
				}
			}
		}
	}
	return ""
}

func quipteamsStatusError(status int, payload any) error {
	message := ""
	if text, ok := payload.(string); ok {
		message = strings.TrimSpace(text)
	} else if record, ok := payload.(map[string]any); ok {
		message = providers.ProviderErrorMessage(record)
		if message == "" {
			message = providers.ProviderOptionalString(record, "code")
		}
		if nested, ok := record["error"].(map[string]any); ok && message == "" {
			message = providers.ProviderErrorMessage(nested)
		}
	}
	if status == http.StatusTooManyRequests {
		return providers.ProviderStatusError(http.StatusTooManyRequests, message)
	}
	if status == http.StatusBadRequest || status == http.StatusNotFound || status == http.StatusConflict || status == http.StatusUnprocessableEntity {
		return contract.Errorf(contract.ErrInvalidInput, "%s", message)
	}
	if status == http.StatusUnauthorized || status == http.StatusForbidden || status >= 500 {
		return providers.ProviderStatusError(http.StatusBadGateway, message)
	}
	return providers.ProviderStatusError(status, message)
}
