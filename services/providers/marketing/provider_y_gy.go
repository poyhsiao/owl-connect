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

const ygyAPIBaseURL = "https://api.y.gy/api/v1"

type YGyRoute struct {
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

var ygyRequiredFields = map[string][]string{
	"y_gy.create_link": []string{"destination_url"},
	"y_gy.delete_link": []string{"id"},
	"y_gy.get_link":    []string{"id"},
	"y_gy.list_links":  nil,
	"y_gy.update_link": []string{"id"},
}

var ygyRoutes = map[string]YGyRoute{
	"y_gy.create_link": {
		Method: "POST",
		Path:   "/link",
		Body:   []string{"destination_url", "domain", "suffix", "password", "og_title", "og_description", "og_image", "expiration_date", "qr_code_foreground_hex", "qr_code_background_hex", "name", "tags", "android_link_destination", "ios_link_destination", "webhook_url", "webhook_auth_key"},
	},
	"y_gy.delete_link": {
		Method:   "DELETE",
		Path:     "/link/{id}",
		PathKeys: []string{"id"},
	},
	"y_gy.get_link": {
		Method:   "GET",
		Path:     "/link/{id}",
		PathKeys: []string{"id"},
	},
	"y_gy.list_links": {
		Method: "GET",
		Path:   "/link",
		Query:  []string{"limit", "offset"},
	},
	"y_gy.update_link": {
		Method:   "PATCH",
		Path:     "/link/{id}",
		PathKeys: []string{"id"},
		Body:     []string{"destination_url", "password", "og_title", "og_description", "og_image", "expiration_date", "qr_code_foreground_hex", "qr_code_background_hex", "name", "add_tags", "remove_tags", "android_link_destination", "ios_link_destination", "bot_protection", "captcha", "webhook_url", "webhook_auth_key"},
	},
}

type YGyExecutor struct {
	client  *http.Client
	baseURL string
}

func NewYGyExecutor() *YGyExecutor {
	return &YGyExecutor{client: http.DefaultClient, baseURL: ygyAPIBaseURL}
}

func (e *YGyExecutor) Execute(ctx context.Context, req contract.ExecuteRequest) (any, error) {
	route, ok := ygyRoutes[req.ActionID]
	if !ok {
		return nil, contract.Errorf(contract.ErrActionNotFound, "Action %s is not supported.", req.ActionID)
	}
	secret, err := providers.ProviderAPIKey(req.Credentials, "y_gy", true)
	if err != nil {
		return nil, err
	}

	input := req.Input
	if input == nil {
		input = map[string]any{}
	}
	for _, field := range ygyRequiredFields[req.ActionID] {
		if err := ygyRequireField(input, field); err != nil {
			return nil, err
		}
	}
	for _, field := range route.ExtraRequired {
		if err := ygyRequireField(input, field); err != nil {
			return nil, err
		}
	}

	if req.ActionID == "y_gy.update_link" {
		fields := []string{"destination_url", "password", "og_title", "og_description", "og_image", "expiration_date", "qr_code_foreground_hex", "qr_code_background_hex", "name", "add_tags", "remove_tags", "android_link_destination", "ios_link_destination", "bot_protection", "captcha", "webhook_url", "webhook_auth_key"}
		present := false
		for _, field := range fields {
			if value, ok := input[field]; ok && value != nil {
				present = true
				break
			}
		}
		if !present {
			return nil, contract.Errorf(contract.ErrInvalidInput, "At least one link field must be provided for update.")
		}
	}

	path := route.Path

	for _, key := range route.PathKeys {
		value, err := ygyPathValue(input, key)
		if err != nil {
			return nil, err
		}
		path = strings.ReplaceAll(path, "{"+key+"}", value)
	}
	for segment, key := range route.PathMap {
		value, err := ygyPathValue(input, key)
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

	if req.ActionID == "y_gy.create_link" {
		if value, ok := input["disable_png"]; ok && value == true {
			query.Set("disable_png", "true")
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
	headers := map[string]string{"accept": "application/json", "api-key": "" + secret}

	body, err := ygyBuildBody(input, route, secret)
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
		return nil, providers.ProviderRedactError(providers.ProviderStatusError(status, providers.ProviderJSONErrorMessage(raw, "error_string", "message", "error")), secret)
	}
	if parseErr != nil {
		if len(strings.TrimSpace(string(raw))) == 0 {
			return map[string]any{}, nil
		}
		return nil, providers.ProviderRedactError(contract.Errorf(contract.ErrProviderRequest, "y_gy"+" returned invalid JSON."), secret)
	}
	if route.OutputKey != "" {
		record, ok := payload.(map[string]any)
		if !ok {
			return nil, providers.ProviderRedactError(providers.ProviderStatusError(http.StatusBadGateway, "y_gy"+" returned invalid JSON."), secret)
		}
		payload = record[route.OutputKey]
	}

	if req.ActionID == "y_gy.delete_link" {
		return map[string]any{"id": providers.ProviderStringValue(input["id"]), "deleted": true}, nil
	}

	return payload, nil
}

func ygyBuildBody(input map[string]any, route YGyRoute, secret string) (any, error) {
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

func ygyRequireField(input map[string]any, name string) error {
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

func ygyPathValue(input map[string]any, name string) (string, error) {
	if err := ygyRequireField(input, name); err != nil {
		return "", err
	}
	return strings.ReplaceAll(url.QueryEscape(providers.ProviderStringValue(input[name])), "+", "%20"), nil
}

func ygyStatusError(status int, message string) error {
	if status == http.StatusTooManyRequests {
		return &contract.RuntimeError{Code: "rate_limited", Status: status, Message: message}
	}
	if status == http.StatusBadRequest || status == http.StatusNotFound || status == http.StatusConflict || status == http.StatusUnprocessableEntity {
		return contract.Errorf(contract.ErrInvalidInput, "%s", message)
	}
	return providers.ProviderStatusError(status, message)
}
