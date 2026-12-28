package comms

import (
	"context"
	"encoding/json"
	"math"
	"net/http"
	"net/url"
	"strconv"
	"strings"

	"app/services/contract"
	"app/services/providers"
)

const wbiztoolAPIBaseURL = "https://wbiztool.com/api/v1"

type WbiztoolRoute struct {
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

var wbiztoolRequiredFields = map[string][]string{
	"wbiztool.cancel_message":     []string{"msg_id"},
	"wbiztool.get_message_status": []string{"msg_id"},
	"wbiztool.schedule_message":   []string{"whatsapp_client", "date", "time"},
	"wbiztool.send_message":       nil,
}

var wbiztoolRoutes = map[string]WbiztoolRoute{
	"wbiztool.cancel_message": {
		Method: "POST",
		Path:   "/cancel_msg/",
		Body:   []string{"msg_id"},
	},
	"wbiztool.get_message_status": {
		Method:   "POST",
		Path:     "/message/status/{msg_id}/",
		PathKeys: []string{"msg_id"},
	},
	"wbiztool.schedule_message": {
		Method:    "POST",
		Path:      "/schedule_msg/",
		Body:      []string{"whatsapp_client", "phone", "group_name", "country_code", "msg_type", "msg", "img_url", "file_url", "file_name", "webhook", "date", "time", "timezone"},
		FixedBody: map[string]any{"msg_type": 0},
	},
	"wbiztool.send_message": {
		Method:    "POST",
		Path:      "/send_msg/",
		Body:      []string{"whatsapp_client", "phone", "group_name", "country_code", "msg_type", "msg", "img_url", "file_url", "file_name", "webhook", "expire_after_seconds"},
		FixedBody: map[string]any{"msg_type": 0},
	},
}

type WbiztoolExecutor struct {
	client  *http.Client
	baseURL string
}

func NewWbiztoolExecutor() *WbiztoolExecutor {
	return &WbiztoolExecutor{client: http.DefaultClient, baseURL: wbiztoolAPIBaseURL}
}

func (e *WbiztoolExecutor) Execute(ctx context.Context, req contract.ExecuteRequest) (any, error) {
	route, ok := wbiztoolRoutes[req.ActionID]
	if !ok {
		return nil, contract.Errorf(contract.ErrActionNotFound, "Action %s is not supported.", req.ActionID)
	}
	secret, err := providers.ProviderAPIKey(req.Credentials, "wbiztool", true)
	if err != nil {
		return nil, err
	}

	var credential struct {
		ClientID string `json:"clientId"`
		Values   struct {
			ClientID string `json:"clientId"`
		} `json:"values"`
	}
	if err := json.Unmarshal([]byte(req.Credentials), &credential); err != nil {
		return nil, contract.Errorf(contract.ErrCredentialInvalid, "The Wbiztool Connection credential must be JSON.")
	}
	clientIDString := credential.ClientID
	if clientIDString == "" {
		clientIDString = credential.Values.ClientID
	}
	clientID, err := wbiztoolClientID(clientIDString)
	if err != nil {
		return nil, providers.ProviderRedactError(contract.Errorf(contract.ErrCredentialInvalid, "The Wbiztool Connection credential needs a numeric clientId."), secret)
	}

	input := req.Input
	if input == nil {
		input = map[string]any{}
	}
	for _, field := range wbiztoolRequiredFields[req.ActionID] {
		if err := wbiztoolRequireField(input, field); err != nil {
			return nil, err
		}
	}
	for _, field := range route.ExtraRequired {
		if err := wbiztoolRequireField(input, field); err != nil {
			return nil, err
		}
	}

	path := route.Path

	for _, key := range route.PathKeys {
		value, err := wbiztoolPathValue(input, key)
		if err != nil {
			return nil, err
		}
		path = strings.ReplaceAll(path, "{"+key+"}", value)
	}
	for segment, key := range route.PathMap {
		value, err := wbiztoolPathValue(input, key)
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
	headers := map[string]string{"accept": "application/json"}

	body, err := wbiztoolBuildBody(input, route, secret)
	if err != nil {
		return nil, providers.ProviderRedactError(err, secret)
	}
	if record, ok := body.(map[string]any); ok {
		record["client_id"] = clientID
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
		return nil, providers.ProviderRedactError(providers.ProviderStatusError(status, providers.ProviderJSONErrorMessage(raw, "message")), secret)
	}
	if parseErr != nil {
		if len(strings.TrimSpace(string(raw))) == 0 {
			return map[string]any{}, nil
		}
		return nil, providers.ProviderRedactError(contract.Errorf(contract.ErrProviderRequest, "wbiztool"+" returned invalid JSON."), secret)
	}
	if route.OutputKey != "" {
		record, ok := payload.(map[string]any)
		if !ok {
			return nil, providers.ProviderRedactError(providers.ProviderStatusError(http.StatusBadGateway, "wbiztool"+" returned invalid JSON."), secret)
		}
		payload = record[route.OutputKey]
	}

	return payload, nil
}

func wbiztoolBuildBody(input map[string]any, route WbiztoolRoute, secret string) (any, error) {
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
	payload["api_key"] = secret

	if len(payload) == 0 {
		return nil, nil
	}
	return payload, nil
}

func wbiztoolRequireField(input map[string]any, name string) error {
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

func wbiztoolPathValue(input map[string]any, name string) (string, error) {
	if err := wbiztoolRequireField(input, name); err != nil {
		return "", err
	}
	return strings.ReplaceAll(url.QueryEscape(providers.ProviderStringValue(input[name])), "+", "%20"), nil
}

func wbiztoolStatusError(status int, message string) error {
	if status == http.StatusTooManyRequests {
		return &contract.RuntimeError{Code: "rate_limited", Status: status, Message: message}
	}
	if status == http.StatusBadRequest || status == http.StatusNotFound || status == http.StatusConflict || status == http.StatusUnprocessableEntity {
		return contract.Errorf(contract.ErrInvalidInput, "%s", message)
	}
	return providers.ProviderStatusError(status, message)
}

func wbiztoolClientID(value string) (int, error) {
	n, err := strconv.ParseInt(strings.TrimSpace(value), 10, 64)
	if err != nil || n <= 0 || n > math.MaxInt32 {
		return 0, contract.Errorf(contract.ErrCredentialInvalid, "The Wbiztool Connection credential needs a numeric clientId.")
	}
	return int(n), nil
}
