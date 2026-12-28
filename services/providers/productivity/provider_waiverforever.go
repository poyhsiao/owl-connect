package productivity

import (
	"context"
	"encoding/json"
	"net/http"
	"net/url"
	"strings"

	"app/services/contract"
	"app/services/providers"
)

const waiverforeverAPIBaseURL = "https://api.waiverforever.com"

type WaiverforeverRoute struct {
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

var waiverforeverRequiredFields = map[string][]string{
	"waiverforever.create_template_signing_link": []string{"template_id"},
	"waiverforever.create_waiver_request":        []string{"name", "size", "template_id"},
	"waiverforever.get_user_info":                nil,
	"waiverforever.get_waiver":                   []string{"waiver_id"},
	"waiverforever.get_waiver_request":           []string{"waiver_request_id"},
	"waiverforever.list_templates":               nil,
	"waiverforever.list_waiver_requests":         []string{"template_id"},
	"waiverforever.search_waivers":               nil,
}

var waiverforeverRoutes = map[string]WaiverforeverRoute{
	"waiverforever.create_template_signing_link": {
		Method:   "GET",
		Path:     "/openapi/v1/template/{template_id}/requestWaiver",
		PathKeys: []string{"template_id"},
		Query:    []string{"ttl", "pending_enabled"},
	},
	"waiverforever.create_waiver_request": {
		Method: "POST",
		Path:   "/openapi/v2/waiverRequest",
		Body:   []string{"name", "size", "template_id", "note", "type", "contact_info", "group_prefill_data"},
	},
	"waiverforever.get_user_info": {
		Method: "GET",
		Path:   "/openapi/v1/auth/userInfo",
	},
	"waiverforever.get_waiver": {
		Method:   "GET",
		Path:     "/openapi/v1/waiver/{waiver_id}",
		PathKeys: []string{"waiver_id"},
	},
	"waiverforever.get_waiver_request": {
		Method:   "GET",
		Path:     "/openapi/v2/waiverRequest/{waiver_request_id}",
		PathKeys: []string{"waiver_request_id"},
		Query:    []string{"include_waivers"},
	},
	"waiverforever.list_templates": {
		Method: "GET",
		Path:   "/openapi/v1/templates",
	},
	"waiverforever.list_waiver_requests": {
		Method: "GET",
		Path:   "/openapi/v2/waiverRequests",
		Query:  []string{"template_id", "name", "status", "start_timestamp", "end_timestamp", "page", "per_page", "include_waivers"},
	},
	"waiverforever.search_waivers": {
		Method: "POST",
		Path:   "/openapi/v1/waiver/search",
		Body:   []string{"search_term", "start_timestamp", "end_timestamp", "page", "per_page", "template_ids", "note", "tags", "device_ids", "request_id", "request_ids", "status"},
	},
}

type WaiverforeverExecutor struct {
	client  *http.Client
	baseURL string
}

func NewWaiverforeverExecutor() *WaiverforeverExecutor {
	return &WaiverforeverExecutor{client: http.DefaultClient, baseURL: waiverforeverAPIBaseURL}
}

func (e *WaiverforeverExecutor) Execute(ctx context.Context, req contract.ExecuteRequest) (any, error) {
	route, ok := waiverforeverRoutes[req.ActionID]
	if !ok {
		return nil, contract.Errorf(contract.ErrActionNotFound, "Action %s is not supported.", req.ActionID)
	}
	secret, err := providers.ProviderAPIKey(req.Credentials, "waiverforever", true)
	if err != nil {
		return nil, err
	}

	input := req.Input
	if input == nil {
		input = map[string]any{}
	}
	for _, field := range waiverforeverRequiredFields[req.ActionID] {
		if err := waiverforeverRequireField(input, field); err != nil {
			return nil, err
		}
	}
	for _, field := range route.ExtraRequired {
		if err := waiverforeverRequireField(input, field); err != nil {
			return nil, err
		}
	}

	path := route.Path

	for _, key := range route.PathKeys {
		value, err := waiverforeverPathValue(input, key)
		if err != nil {
			return nil, err
		}
		path = strings.ReplaceAll(path, "{"+key+"}", value)
	}
	for segment, key := range route.PathMap {
		value, err := waiverforeverPathValue(input, key)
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
	if ids, ok := input["request_ids"]; ok && ids != nil {
		values, err := providers.ProviderStringSlice(ids, "request_ids")
		if err != nil {
			return nil, err
		}
		for _, item := range values {
			query.Add("request_ids[]", item)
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
	headers := map[string]string{"accept": "application/json", "X-API-Key": "" + secret}

	body, err := waiverforeverBuildBody(input, route, secret)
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
		return nil, providers.ProviderRedactError(providers.ProviderStatusError(status, providers.ProviderJSONErrorMessage(raw, "msg", "message", "error", "detail")), secret)
	}
	if parseErr != nil {
		if len(strings.TrimSpace(string(raw))) == 0 {
			return map[string]any{}, nil
		}
		return nil, providers.ProviderRedactError(contract.Errorf(contract.ErrProviderRequest, "waiverforever"+" returned invalid JSON."), secret)
	}
	if route.OutputKey != "" {
		record, ok := payload.(map[string]any)
		if !ok {
			return nil, providers.ProviderRedactError(providers.ProviderStatusError(http.StatusBadGateway, "waiverforever"+" returned invalid JSON."), secret)
		}
		payload = record[route.OutputKey]
	}

	return payload, nil
}

func waiverforeverBuildBody(input map[string]any, route WaiverforeverRoute, secret string) (any, error) {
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

func waiverforeverRequireField(input map[string]any, name string) error {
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

func waiverforeverPathValue(input map[string]any, name string) (string, error) {
	if err := waiverforeverRequireField(input, name); err != nil {
		return "", err
	}
	return strings.ReplaceAll(url.QueryEscape(providers.ProviderStringValue(input[name])), "+", "%20"), nil
}

func waiverforeverStatusError(status int, message string) error {
	if status == http.StatusTooManyRequests {
		return &contract.RuntimeError{Code: "rate_limited", Status: status, Message: message}
	}
	if status == http.StatusBadRequest || status == http.StatusNotFound || status == http.StatusConflict || status == http.StatusUnprocessableEntity {
		return contract.Errorf(contract.ErrInvalidInput, "%s", message)
	}
	return providers.ProviderStatusError(status, message)
}
