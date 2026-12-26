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

const walletapAPIBaseURL = "https://api.walletap.io"

type WalletapRoute struct {
	Method        string
	Path          string
	PathKeys      []string
	PathMap       map[string]string
	Query         []string
	QueryMap      map[string]string
	FixedQuery    map[string]string
	Body          []string
	BodyMap       map[string]string
	FixedBody     map[string]any
	BodyObject    string
	ExtraRequired []string
	OutputKey     string
	QueryJSON     []string
	QueryCSV      []string
	BodyCSV       []string
}

var walletapRequiredFields = map[string][]string{
	"walletap.create_pass":    []string{"passes"},
	"walletap.get_pass":       nil,
	"walletap.get_template":   nil,
	"walletap.list_passes":    []string{"templateId"},
	"walletap.list_templates": nil,
	"walletap.notify_pass":    []string{"passId", "title", "content"},
	"walletap.search_passes":  nil,
	"walletap.update_pass":    nil,
}

var walletapRoutes = map[string]WalletapRoute{
	"walletap.create_pass": {
		Method: "POST",
		Path:   "/api/pass",
		Body:   []string{"passes", "sendToEmail", "sendToPhone", "locale"},
	},
	"walletap.get_pass": {
		Method: "GET",
		Path:   "/api/pass",
		Query:  []string{"id", "externalId", "templateId", "includeTemplate", "locale"},
	},
	"walletap.get_template": {
		Method:   "GET",
		Path:     "/api/templates/{templateId}",
		PathKeys: []string{"templateId"},
	},
	"walletap.list_passes": {
		Method: "GET",
		Path:   "/api/passes",
		Query:  []string{"templateId", "limit", "startAfter", "endBefore", "status"},
	},
	"walletap.list_templates": {
		Method: "GET",
		Path:   "/api/templates",
		Query:  []string{"limit"},
		QueryMap: map[string]string{
			"starting_after": "startingAfter",
		},
	},
	"walletap.notify_pass": {
		Method:   "POST",
		Path:     "/api/pass/{passId}/notify",
		PathKeys: []string{"passId"},
		Body:     []string{"title", "content", "validFrom", "validUntil"},
	},
	"walletap.search_passes": {
		Method: "GET",
		Path:   "/api/passes/search",
		Query:  []string{"templateId", "searchQuery"},
	},
	"walletap.update_pass": {
		Method: "PATCH",
		Path:   "/api/pass",
		Body:   []string{"id", "externalId", "templateId", "templateFields", "customFields", "isValid", "redemptionValue", "stampOperation", "balanceOperation"},
	},
}

type WalletapExecutor struct {
	client  *http.Client
	baseURL string
}

func NewWalletapExecutor() *WalletapExecutor {
	return &WalletapExecutor{client: http.DefaultClient, baseURL: walletapAPIBaseURL}
}

func (e *WalletapExecutor) Execute(ctx context.Context, req contract.ExecuteRequest) (any, error) {
	route, ok := walletapRoutes[req.ActionID]
	if !ok {
		return nil, contract.Errorf(contract.ErrActionNotFound, "Action %s is not supported.", req.ActionID)
	}
	secret, err := providers.ProviderAPIKey(req.Credentials, "walletap", true)
	if err != nil {
		return nil, err
	}

	input := req.Input
	if input == nil {
		input = map[string]any{}
	}
	for _, field := range walletapRequiredFields[req.ActionID] {
		if err := walletapRequireField(input, field); err != nil {
			return nil, err
		}
	}
	for _, field := range route.ExtraRequired {
		if err := walletapRequireField(input, field); err != nil {
			return nil, err
		}
	}

	if req.ActionID == "walletap.get_pass" || req.ActionID == "walletap.update_pass" {
		id := providers.ProviderStringOrEmpty(input["id"])
		if id == "" && !(providers.ProviderStringOrEmpty(input["externalId"]) != "" && providers.ProviderStringOrEmpty(input["templateId"]) != "") {
			return nil, contract.Errorf(contract.ErrInvalidInput, "id or externalId together with templateId is required.")
		}
	}

	path := route.Path

	for _, key := range route.PathKeys {
		value, err := walletapPathValue(input, key)
		if err != nil {
			return nil, err
		}
		path = strings.ReplaceAll(path, "{"+key+"}", value)
	}
	for segment, key := range route.PathMap {
		value, err := walletapPathValue(input, key)
		if err != nil {
			return nil, err
		}
		path = strings.ReplaceAll(path, "{"+segment+"}", value)
	}
	query := url.Values{}
	for key, value := range route.FixedQuery {
		query.Set(key, value)
	}
	for _, key := range route.Query {
		if value, ok := input[key]; ok && value != nil {
			query.Set(key, providers.ProviderStringValue(value))
		}
	}
	for key, field := range route.QueryMap {
		if value, ok := input[field]; ok && value != nil {
			query.Set(key, providers.ProviderStringValue(value))
		}
	}
	for _, key := range route.QueryJSON {
		if value, ok := input[key]; ok && value != nil {
			encoded, err := json.Marshal(value)
			if err != nil {
				return nil, contract.Errorf(contract.ErrInvalidInput, "%s must be JSON-serializable.", key)
			}
			query.Set(key, string(encoded))
		}
	}

	for _, key := range route.QueryCSV {
		if value, ok := input[key]; ok && value != nil {
			if items, ok := value.([]any); ok {
				parts := make([]string, 0, len(items))
				for _, item := range items {
					parts = append(parts, providers.ProviderStringValue(item))
				}
				query.Set(key, strings.Join(parts, ","))
			} else {
				query.Set(key, providers.ProviderStringValue(value))
			}
		}
	}

	target := strings.TrimRight(e.baseURL, "/") + path
	if len(query) > 0 {
		target += "?" + query.Encode()
	}
	method := route.Method
	if method == "" {
		method = http.MethodGet
	}
	headers := map[string]string{"accept": "application/json", "x-api-key": "" + secret}

	body, err := walletapBuildBody(input, route, secret)
	if err != nil {
		return nil, providers.ProviderRedactError(err, secret)
	}

	if body != nil {
		headers["content-type"] = "application/json"
	}
	raw, status, err := providers.DoProviderCall(ctx, e.client, providers.ProviderCall{
		Method: method, URL: target, Headers: headers, Body: body,
	})
	if err != nil {
		return nil, providers.ProviderRedactError(err, secret)
	}
	payload, parseErr := providers.ProviderJSONValue(raw)
	if status < 200 || status >= 300 {
		return nil, providers.ProviderRedactError(providers.ProviderStatusError(status, providers.ProviderJSONErrorMessage(raw, "error", "message")), secret)
	}
	if parseErr != nil {
		if len(strings.TrimSpace(string(raw))) == 0 {
			return map[string]any{}, nil
		}
		return nil, providers.ProviderRedactError(contract.Errorf(contract.ErrProviderRequest, "walletap"+" returned invalid JSON."), secret)
	}
	if route.OutputKey != "" {
		record, ok := payload.(map[string]any)
		if !ok {
			return nil, providers.ProviderRedactError(providers.ProviderStatusError(http.StatusBadGateway, "walletap"+" returned invalid JSON."), secret)
		}
		payload = record[route.OutputKey]
	}

	return payload, nil
}

func walletapBuildBody(input map[string]any, route WalletapRoute, secret string) (any, error) {
	var payload map[string]any
	if route.BodyObject != "" {
		value, ok := input[route.BodyObject].(map[string]any)
		if !ok {
			return nil, contract.Errorf(contract.ErrInvalidInput, "%s must be an object.", route.BodyObject)
		}
		payload = map[string]any{}
		for k, v := range value {
			payload[k] = v
		}
	} else {
		payload = map[string]any{}
	}
	for key, value := range route.FixedBody {
		payload[key] = value
	}
	for _, key := range route.Body {
		if value, ok := input[key]; ok && value != nil {
			payload[key] = value
		}
	}
	for key, field := range route.BodyMap {
		if value, ok := input[field]; ok && value != nil {
			payload[key] = value
		}
	}
	for _, key := range route.BodyCSV {
		if value, ok := payload[key].([]any); ok {
			parts := make([]string, 0, len(value))
			for _, item := range value {
				parts = append(parts, providers.ProviderStringValue(item))
			}
			payload[key] = strings.Join(parts, ",")
		}
	}

	if len(payload) == 0 {
		return nil, nil
	}
	return payload, nil
}

func walletapRequireField(input map[string]any, name string) error {
	value, ok := input[name]
	if !ok || value == nil {
		return contract.Errorf(contract.ErrInvalidInput, "%s is required.", name)
	}
	switch typed := value.(type) {
	case string:
		if strings.TrimSpace(typed) == "" {
			return contract.Errorf(contract.ErrInvalidInput, "%s is required.", name)
		}
	case []any:
		if len(typed) == 0 {
			return contract.Errorf(contract.ErrInvalidInput, "%s must not be empty.", name)
		}
	case map[string]any:
		if len(typed) == 0 {
			return contract.Errorf(contract.ErrInvalidInput, "%s must not be empty.", name)
		}
	}
	return nil
}

func walletapPathValue(input map[string]any, name string) (string, error) {
	if err := walletapRequireField(input, name); err != nil {
		return "", err
	}
	return strings.ReplaceAll(url.QueryEscape(providers.ProviderStringValue(input[name])), "+", "%20"), nil
}

func walletapStatusError(status int, message string) error {
	if status == http.StatusTooManyRequests {
		return &contract.RuntimeError{Code: "rate_limited", Status: status, Message: message}
	}
	if status == http.StatusBadRequest || status == http.StatusNotFound || status == http.StatusConflict || status == http.StatusUnprocessableEntity {
		return contract.Errorf(contract.ErrInvalidInput, "%s", message)
	}
	return providers.ProviderStatusError(status, message)
}
