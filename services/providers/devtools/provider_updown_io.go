package devtools

import (
	"context"
	"encoding/json"
	"net/http"
	"net/url"
	"strconv"
	"strings"

	"app/services/contract"
	"app/services/providers"
)

const updownioAPIBaseURL = "https://updown.io"

type UpdownIoRoute struct {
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

var updownioRequiredFields = map[string][]string{
	"updown_io.create_check":   nil,
	"updown_io.delete_check":   nil,
	"updown_io.get_check":      nil,
	"updown_io.list_checks":    nil,
	"updown_io.list_node_ips":  nil,
	"updown_io.list_node_ipv4": nil,
	"updown_io.list_node_ipv6": nil,
	"updown_io.list_nodes":     nil,
	"updown_io.update_check":   []string{"token"},
}

var updownioRoutes = map[string]UpdownIoRoute{
	"updown_io.create_check": {
		Method: "POST",
		Path:   "/api/checks",
	},
	"updown_io.delete_check": {
		Method:   "DELETE",
		Path:     "/api/checks/{token}",
		PathKeys: []string{"token"},
	},
	"updown_io.get_check": {
		Method:   "GET",
		Path:     "/api/checks/{token}",
		PathKeys: []string{"token"},
	},
	"updown_io.list_checks": {
		Method: "GET",
		Path:   "/api/checks",
	},
	"updown_io.list_node_ips": {
		Method: "GET",
		Path:   "/api/nodes/ips",
	},
	"updown_io.list_node_ipv4": {
		Method: "GET",
		Path:   "/api/nodes/ipv4",
	},
	"updown_io.list_node_ipv6": {
		Method: "GET",
		Path:   "/api/nodes/ipv6",
	},
	"updown_io.list_nodes": {
		Method: "GET",
		Path:   "/api/nodes",
	},
	"updown_io.update_check": {
		Method:   "PUT",
		Path:     "/api/checks/{token}",
		PathKeys: []string{"token"},
	},
}

type UpdownIoExecutor struct {
	client  *http.Client
	baseURL string
}

func NewUpdownioExecutor() *UpdownIoExecutor {
	return &UpdownIoExecutor{client: http.DefaultClient, baseURL: updownioAPIBaseURL}
}

func (e *UpdownIoExecutor) Execute(ctx context.Context, req contract.ExecuteRequest) (any, error) {
	route, ok := updownioRoutes[req.ActionID]
	if !ok {
		return nil, contract.Errorf(contract.ErrActionNotFound, "Action %s is not supported.", req.ActionID)
	}
	secret, err := providers.ProviderAPIKey(req.Credentials, "updown_io", true)
	if err != nil {
		return nil, err
	}

	input := req.Input
	if input == nil {
		input = map[string]any{}
	}
	for _, field := range updownioRequiredFields[req.ActionID] {
		if err := updownioRequireField(input, field); err != nil {
			return nil, err
		}
	}
	for _, field := range route.ExtraRequired {
		if err := updownioRequireField(input, field); err != nil {
			return nil, err
		}
	}

	path := route.Path

	for _, key := range route.PathKeys {
		value, err := updownioPathValue(input, key)
		if err != nil {
			return nil, err
		}
		path = strings.ReplaceAll(path, "{"+key+"}", value)
	}
	for segment, key := range route.PathMap {
		value, err := updownioPathValue(input, key)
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
	headers := map[string]string{"accept": "application/json", "X-API-KEY": "" + secret}

	var form url.Values
	if req.ActionID == "updown_io.create_check" || req.ActionID == "updown_io.update_check" {
		form = url.Values{}
		includeToken := req.ActionID == "updown_io.create_check"
		for _, key := range []string{"token", "url", "type", "alias", "string_match", "mute_until", "http_verb", "http_body"} {
			if !includeToken && key == "token" {
				continue
			}
			if value := providers.ProviderOptionalString(input, key); value != "" {
				form.Set(key, value)
			}
		}
		for _, key := range []string{"period", "apdex_t"} {
			if value, ok, err := providers.ProviderOptionalNumber(input, key); err == nil && ok {
				form.Set(key, strconv.FormatFloat(value, 'f', -1, 64))
			}
		}
		for _, key := range []string{"enabled", "published"} {
			if value, ok := input[key].(bool); ok {
				form.Set(key, strconv.FormatBool(value))
			}
		}
		for _, key := range []string{"disabled_locations", "recipients"} {
			if items, ok := input[key].([]any); ok {
				for _, item := range items {
					form.Add(key+"[]", providers.ProviderStringValue(item))
				}
			}
		}
		if customHeaders, ok := input["custom_headers"].(map[string]any); ok {
			for key, value := range customHeaders {
				if text := providers.ProviderStringValue(value); text != "" {
					form.Set("custom_headers["+key+"]", text)
				}
			}
		}
	}

	if form != nil {
		headers["content-type"] = "application/x-www-form-urlencoded"
	}
	raw, status, err := providers.DoProviderCall(ctx, e.client, providers.ProviderCall{
		Method: method, URL: target, Headers: headers, Form: form,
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
		return nil, providers.ProviderRedactError(contract.Errorf(contract.ErrProviderRequest, "updown_io"+" returned invalid JSON."), secret)
	}
	if route.OutputKey != "" {
		record, ok := payload.(map[string]any)
		if !ok {
			return nil, providers.ProviderRedactError(providers.ProviderStatusError(http.StatusBadGateway, "updown_io"+" returned invalid JSON."), secret)
		}
		payload = record[route.OutputKey]
	}

	return payload, nil
}

func updownioBuildBody(input map[string]any, route UpdownIoRoute, secret string) (any, error) {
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

func updownioRequireField(input map[string]any, name string) error {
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

func updownioPathValue(input map[string]any, name string) (string, error) {
	if err := updownioRequireField(input, name); err != nil {
		return "", err
	}
	return strings.ReplaceAll(url.QueryEscape(providers.ProviderStringValue(input[name])), "+", "%20"), nil
}

func updownioStatusError(status int, message string) error {
	if status == http.StatusTooManyRequests {
		return &contract.RuntimeError{Code: "rate_limited", Status: status, Message: message}
	}
	if status == http.StatusBadRequest || status == http.StatusNotFound || status == http.StatusConflict || status == http.StatusUnprocessableEntity {
		return contract.Errorf(contract.ErrInvalidInput, "%s", message)
	}
	return providers.ProviderStatusError(status, message)
}
